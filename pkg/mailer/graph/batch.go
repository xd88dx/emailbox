package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"emailbox/pkg/mailer"
)

// batchLimit 是 Graph 的 $batch 单次请求上限。超过会整批 400。
const batchLimit = 20

// batchRequest 是 $batch 请求里的一条子请求。
type batchRequest struct {
	ID      string            `json:"id"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty"`
}

type batchResponse struct {
	Responses []struct {
		ID     string          `json:"id"`
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
	} `json:"responses"`
}

// MarkRead 实现 mailer.Client。
func (c *Client) MarkRead(
	ctx context.Context, cred mailer.Credential, items []mailer.MessageRef,
) (mailer.BatchResult, error) {
	return c.batchOp(ctx, cred, items, batchAction{method: "PATCH", body: map[string]any{"isRead": true}})
}

// Delete 实现 mailer.Client。
//
// 注意 Graph 的 DELETE 不是「移入已删除」：它跳过 Deleted Items 直接进
// Recoverable Items（可恢复项目），在 Outlook 和本应用的已删除里都看不见，
// 用户会以为信被永久清除了。所以两种模式都不能用 DELETE：
//   - move：先批量标已读，再 POST /move 到 deleteditems，信能在已删除里找回；
//     本来就在已删除里的信再删一次是清空语义，走 permanentDelete。
//   - purge：POST /permanentDelete 真删，不经过已删除。
//
// 标已读失败不拦移动：主操作是挪走，个别没标成的可由后续检查纠正；
// 若失败源于令牌/账号，随后的 move 会撞上同一个错误并把它抛给回退链。
func (c *Client) Delete(
	ctx context.Context, cred mailer.Credential, items []mailer.MessageRef, mode mailer.DeleteMode,
) (mailer.BatchResult, error) {
	if mode == mailer.DeleteModePurge {
		return c.batchOp(ctx, cred, items, permanentDeleteAction)
	}
	var move, clear []mailer.MessageRef
	var refused mailer.BatchResult
	for _, item := range items {
		switch {
		case item.Folder == mailer.FolderDeleted && mode == mailer.DeleteModeMoveOnly:
			// 只许移入已删除的调用方删已删除夹里的信 = 要真删，拒绝该封。
			refused.Failed++
			refused.Items = append(refused.Items, mailer.ItemResult{
				Ref: item, Error: "邮件已在已删除文件夹，API 删除不能真删",
			})
		case item.Folder == mailer.FolderDeleted:
			clear = append(clear, item)
		default:
			move = append(move, item)
		}
	}
	if len(move) > 0 {
		_, _ = c.MarkRead(ctx, cred, move)
	}
	moved, err := c.batchOp(ctx, cred, move, batchAction{
		method: "POST",
		suffix: "/move",
		body:   map[string]any{"destinationId": "deleteditems"},
	})
	if err != nil {
		return moved, err
	}
	cleared, err := c.batchOp(ctx, cred, clear, permanentDeleteAction)
	if err != nil {
		return moved, err
	}
	return mergeBatchResults(items, moved, cleared, refused), nil
}

// permanentDeleteAction 是 Graph 的真删动作：不进已删除、不可从 Outlook 恢复。
var permanentDeleteAction = batchAction{method: "POST", suffix: "/permanentDelete"}

// mergeBatchResults 把分组执行的结果按原 items 顺序合回一份。
func mergeBatchResults(
	items []mailer.MessageRef, groups ...mailer.BatchResult,
) mailer.BatchResult {
	byID := make(map[string]mailer.ItemResult, len(items))
	out := mailer.BatchResult{Items: make([]mailer.ItemResult, 0, len(items))}
	for _, g := range groups {
		out.Succeeded += g.Succeeded
		out.Failed += g.Failed
		for _, r := range g.Items {
			byID[r.Ref.ID] = r
		}
	}
	for _, item := range items {
		if r, ok := byID[item.ID]; ok {
			out.Items = append(out.Items, r)
		}
	}
	return out
}

// batchAction 是对每封邮件执行的同一个 Graph 操作：method + 消息路径后缀 + 请求体。
type batchAction struct {
	method string
	suffix string
	body   any
}

// batchOp 用 $batch 对一批邮件执行同一个操作。
//
// Graph 没有原生的批量标已读/删除接口，outlookEmail 是逐条循环。改走 $batch 后
// 每 20 条一个往返——批量场景下这是 20 倍的往返差距，也是本方案对它的一处明确优化。
// $batch 本身失败时回退逐条，避免因为这个优化反而比原来更不可用。
func (c *Client) batchOp(
	ctx context.Context, cred mailer.Credential, items []mailer.MessageRef, action batchAction,
) (mailer.BatchResult, error) {
	if len(items) == 0 {
		return mailer.BatchResult{}, nil
	}
	return withSession(ctx, c, cred, func(ctx context.Context, s *session) (mailer.BatchResult, error) {
		return c.batchOpSession(ctx, s, items, action)
	})
}

// batchOpSession 在已登录会话上执行批量操作。
//
// 单独抽出来是为了让「标全部已读」在同一个会话里连续处理多个文件夹:
// 每个文件夹重新登录一次既慢,也会把上游请求量放大数倍。
func (c *Client) batchOpSession(
	ctx context.Context, s *session, items []mailer.MessageRef, action batchAction,
) (mailer.BatchResult, error) {
	result := mailer.BatchResult{Items: make([]mailer.ItemResult, 0, len(items))}
	for start := 0; start < len(items); start += batchLimit {
		end := min(start+batchLimit, len(items))
		chunk := items[start:end]

		chunkResults, err := c.runBatch(ctx, s, chunk, action)
		if err != nil {
			// 整批失败分两种：一种是这批请求本身不被接受（回退逐条还有机会），
			// 一种是令牌/账号问题（逐条也是一样的结果，直接把错误抛上去，
			// 让回退链决定要不要换通道）。
			if !batchWorthFallback(err) {
				return mailer.BatchResult{}, err
			}
			chunkResults = c.runOneByOne(ctx, s, chunk, action)
		}
		for _, r := range chunkResults {
			if r.OK {
				result.Succeeded++
			} else {
				result.Failed++
			}
			result.Items = append(result.Items, r)
		}
	}
	return result, nil
}

// batchWorthFallback 判断 $batch 整批失败后逐条重试是否还有意义。
func batchWorthFallback(err error) bool {
	switch mailer.KindOf(err) {
	case mailer.ErrKindAuthFailed, mailer.ErrKindBanned, mailer.ErrKindConsentRequired,
		mailer.ErrKindCanceled, mailer.ErrKindRateLimited:
		return false
	default:
		return true
	}
}

func (c *Client) runBatch(
	ctx context.Context, s *session, chunk []mailer.MessageRef, action batchAction,
) ([]mailer.ItemResult, error) {
	requests := make([]batchRequest, 0, len(chunk))
	for i, item := range chunk {
		req := batchRequest{
			ID:     fmt.Sprint(i),
			Method: action.method,
			URL:    "/me/messages/" + url.PathEscape(item.ID) + action.suffix,
		}
		if action.body != nil {
			req.Body = action.body
			req.Headers = map[string]string{"Content-Type": "application/json"}
		}
		requests = append(requests, req)
	}

	var payload batchResponse
	if err := c.doJSON(ctx, s, "POST", "/$batch",
		map[string]any{"requests": requests}, &payload); err != nil {
		return nil, err
	}

	// 按 id 索引：Graph 不保证 responses 的顺序与 requests 一致。
	byID := make(map[string]int, len(payload.Responses))
	for i, r := range payload.Responses {
		byID[r.ID] = i
	}
	out := make([]mailer.ItemResult, 0, len(chunk))
	for i, item := range chunk {
		idx, ok := byID[fmt.Sprint(i)]
		if !ok {
			out = append(out, mailer.ItemResult{Ref: item, Error: "Graph 未返回该条的结果"})
			continue
		}
		resp := payload.Responses[idx]
		if resp.Status >= 200 && resp.Status < 300 {
			out = append(out, mailer.ItemResult{Ref: item, OK: true})
			continue
		}
		out = append(out, mailer.ItemResult{
			Ref:   item,
			Error: classifyAPIError(resp.Status, resp.Body).Error(),
		})
	}
	return out, nil
}

// runOneByOne 是 $batch 不可用时的回退：逐条发请求。
func (c *Client) runOneByOne(
	ctx context.Context, s *session, chunk []mailer.MessageRef, action batchAction,
) []mailer.ItemResult {
	out := make([]mailer.ItemResult, 0, len(chunk))
	for _, item := range chunk {
		if err := ctx.Err(); err != nil {
			out = append(out, mailer.ItemResult{Ref: item, Error: "请求已取消"})
			continue
		}
		path := "/me/messages/" + url.PathEscape(item.ID) + action.suffix
		if err := c.doJSON(ctx, s, action.method, path, action.body, nil); err != nil {
			out = append(out, mailer.ItemResult{Ref: item, Error: err.Error()})
			continue
		}
		out = append(out, mailer.ItemResult{Ref: item, OK: true})
	}
	return out
}
