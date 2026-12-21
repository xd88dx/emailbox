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
	return c.batchOp(ctx, cred, items, "PATCH", map[string]any{"isRead": true})
}

// Delete 实现 mailer.Client。
//
// move：先批量标已读再 DELETE。Graph 的 DELETE 是「移入已删除邮件」，与产品语义
// 一致；挪进去的信不再挂未读。标已读失败不拦删除：主操作是挪走，个别没标成的
// 可由后续检查纠正；若失败源于令牌/账号，随后的 DELETE 会撞上同一个错误并把它
// 抛给回退链。
// purge：DELETE 两轮。Graph 对收件箱里的信 DELETE 是移入已删除邮件，对已在
// 已删除里的信 DELETE 才是真正清除；Message ID 跨文件夹移动保持不变，
// 所以第二轮直接复用第一轮成功的那些 ID。
func (c *Client) Delete(
	ctx context.Context, cred mailer.Credential, items []mailer.MessageRef, mode mailer.DeleteMode,
) (mailer.BatchResult, error) {
	if mode == mailer.DeleteModePurge {
		return c.purge(ctx, cred, items)
	}
	if len(items) > 0 {
		_, _ = c.MarkRead(ctx, cred, items)
	}
	return c.batchOp(ctx, cred, items, "DELETE", nil)
}

// purge 真删一批邮件。
//
// 本来就在已删除里的信一轮 DELETE 就清掉了；其余的信第一轮进已删除、
// 第二轮才清除。第二轮整批失败（令牌中途失效等）时信已经安全地躺在
// 已删除里，按第一轮结果返回，不再把整个请求报成失败。
func (c *Client) purge(
	ctx context.Context, cred mailer.Credential, items []mailer.MessageRef,
) (mailer.BatchResult, error) {
	first, err := c.batchOp(ctx, cred, items, "DELETE", nil)
	if err != nil {
		return first, err
	}
	// 已删除里的信一轮就完成；不在的才需要第二轮。
	var staged []mailer.MessageRef
	for _, item := range first.Items {
		if item.OK && item.Ref.Folder != mailer.FolderDeleted {
			staged = append(staged, item.Ref)
		}
	}
	if len(staged) == 0 {
		return first, nil
	}
	second, err := c.batchOp(ctx, cred, staged, "DELETE", nil)
	if err != nil {
		return first, nil
	}
	// 第二轮失败的条目回写为失败——信还在已删除里，不算删成。
	failed := make(map[string]string, len(second.Items))
	for _, item := range second.Items {
		if !item.OK {
			failed[item.Ref.ID] = item.Error
		}
	}
	if len(failed) == 0 {
		return first, nil
	}
	for i := range first.Items {
		if reason, ok := failed[first.Items[i].Ref.ID]; ok {
			first.Items[i].OK = false
			first.Items[i].Error = reason
			first.Succeeded--
			first.Failed++
		}
	}
	return first, nil
}

// batchOp 用 $batch 对一批邮件执行同一个操作。
//
// Graph 没有原生的批量标已读/删除接口，outlookEmail 是逐条循环。改走 $batch 后
// 每 20 条一个往返——批量场景下这是 20 倍的往返差距，也是本方案对它的一处明确优化。
// $batch 本身失败时回退逐条，避免因为这个优化反而比原来更不可用。
func (c *Client) batchOp(
	ctx context.Context, cred mailer.Credential, items []mailer.MessageRef, method string, body any,
) (mailer.BatchResult, error) {
	if len(items) == 0 {
		return mailer.BatchResult{}, nil
	}
	return withSession(ctx, c, cred, func(ctx context.Context, s *session) (mailer.BatchResult, error) {
		return c.batchOpSession(ctx, s, items, method, body)
	})
}

// batchOpSession 在已登录会话上执行批量操作。
//
// 单独抽出来是为了让「标全部已读」在同一个会话里连续处理多个文件夹:
// 每个文件夹重新登录一次既慢,也会把上游请求量放大数倍。
func (c *Client) batchOpSession(
	ctx context.Context, s *session, items []mailer.MessageRef, method string, body any,
) (mailer.BatchResult, error) {
	result := mailer.BatchResult{Items: make([]mailer.ItemResult, 0, len(items))}
	for start := 0; start < len(items); start += batchLimit {
		end := min(start+batchLimit, len(items))
		chunk := items[start:end]

		chunkResults, err := c.runBatch(ctx, s, chunk, method, body)
		if err != nil {
			// 整批失败分两种：一种是这批请求本身不被接受（回退逐条还有机会），
			// 一种是令牌/账号问题（逐条也是一样的结果，直接把错误抛上去，
			// 让回退链决定要不要换通道）。
			if !batchWorthFallback(err) {
				return mailer.BatchResult{}, err
			}
			chunkResults = c.runOneByOne(ctx, s, chunk, method, body)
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
	ctx context.Context, s *session, chunk []mailer.MessageRef, method string, body any,
) ([]mailer.ItemResult, error) {
	requests := make([]batchRequest, 0, len(chunk))
	for i, item := range chunk {
		req := batchRequest{
			ID:     fmt.Sprint(i),
			Method: method,
			URL:    "/me/messages/" + url.PathEscape(item.ID),
		}
		if body != nil {
			req.Body = body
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
	ctx context.Context, s *session, chunk []mailer.MessageRef, method string, body any,
) []mailer.ItemResult {
	out := make([]mailer.ItemResult, 0, len(chunk))
	for _, item := range chunk {
		if err := ctx.Err(); err != nil {
			out = append(out, mailer.ItemResult{Ref: item, Error: "请求已取消"})
			continue
		}
		path := "/me/messages/" + url.PathEscape(item.ID)
		if err := c.doJSON(ctx, s, method, path, body, nil); err != nil {
			out = append(out, mailer.ItemResult{Ref: item, Error: err.Error()})
			continue
		}
		out = append(out, mailer.ItemResult{Ref: item, OK: true})
	}
	return out
}
