package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"emailbox/pkg/mailer"
)

// $select 列表。显式列字段而不是取全量：一封信的完整 JSON 有几十 KB，
// 列表页取 50 条就是几 MB，绝大部分字段前端根本用不到。
const (
	listSelect   = "id,subject,from,toRecipients,receivedDateTime,isRead,hasAttachments,bodyPreview,inferenceClassification,internetMessageHeaders"
	detailSelect = listSelect + ",ccRecipients,body"
)

// folderPath 把领域层的邮件夹映射到 Graph 的 well-known folder name。
func folderPath(f mailer.Folder) (string, error) {
	switch f {
	case mailer.FolderInbox:
		return "inbox", nil
	case mailer.FolderJunk:
		return "junkemail", nil
	case mailer.FolderDeleted:
		return "deleteditems", nil
	case mailer.FolderAll:
		// FolderAll 不对应任何真实邮件夹，必须由上层拆成多次调用后归并。
		// 走到这里说明调用方漏了这步，明确报错好过悄悄只返回收件箱。
		return "", newError(mailer.ErrKindProviderError,
			"folder=all 需要由上层拆分后再调用协议层", 0, nil)
	default:
		return "", newError(mailer.ErrKindFolderUnavailable,
			fmt.Sprintf("不支持的邮件夹 %q", f), 0, nil)
	}
}

type graphRecipient struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

func (r graphRecipient) String() string {
	addr := strings.TrimSpace(r.EmailAddress.Address)
	name := strings.TrimSpace(r.EmailAddress.Name)
	switch {
	case addr == "":
		return name
	case name == "" || name == addr:
		return addr
	default:
		return name + " <" + addr + ">"
	}
}

func joinRecipients(list []graphRecipient) string {
	if len(list) == 0 {
		return ""
	}
	parts := make([]string, 0, len(list))
	for _, r := range list {
		if s := r.String(); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

type graphMessage struct {
	ID               string           `json:"id"`
	Subject          string           `json:"subject"`
	From             graphRecipient   `json:"from"`
	ToRecipients     []graphRecipient `json:"toRecipients"`
	CcRecipients     []graphRecipient `json:"ccRecipients"`
	ReceivedDateTime time.Time        `json:"receivedDateTime"`
	IsRead           bool             `json:"isRead"`
	HasAttachments   bool             `json:"hasAttachments"`
	BodyPreview      string           `json:"bodyPreview"`
	// 广告判定信号：官方重点/其他分类 + 原始邮件头（退订头等）。
	InferenceClassification string `json:"inferenceClassification"`
	InternetMessageHeaders  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"internetMessageHeaders"`
	Body             struct {
		ContentType string `json:"contentType"`
		Content     string `json:"content"`
	} `json:"body"`
}

func (m graphMessage) toMessage(folder mailer.Folder) mailer.Message {
	return mailer.Message{
		ID: m.ID,
		// Graph 的 message id 是全局唯一字符串，没有 UID/序列号之分。
		IDMode:         mailer.IDModeNone,
		Folder:         folder,
		Subject:        m.Subject,
		From:           m.From.String(),
		To:             joinRecipients(m.ToRecipients),
		Cc:             joinRecipients(m.CcRecipients),
		ReceivedAt:     m.ReceivedDateTime,
		IsRead:         m.IsRead,
		HasAttachments: m.HasAttachments,
		BodyPreview:    m.BodyPreview,
		IsAd:           mailer.IsAdMail(m.headerMap(), m.InferenceClassification),
	}
}

func (m graphMessage) headerMap() map[string]string {
	out := make(map[string]string, len(m.InternetMessageHeaders))
	for _, h := range m.InternetMessageHeaders {
		out[h.Name] = h.Value
	}
	return out
}

type graphAttachment struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ContentType  string `json:"contentType"`
	Size         int64  `json:"size"`
	IsInline     bool   `json:"isInline"`
	ContentBytes string `json:"contentBytes"`
}

func (a graphAttachment) toMeta() mailer.AttachmentMeta {
	return mailer.AttachmentMeta{
		ID:          a.ID,
		Name:        a.Name,
		ContentType: a.ContentType,
		Size:        a.Size,
		IsInline:    a.IsInline,
	}
}

// List 实现 mailer.Client。
func (c *Client) List(ctx context.Context, cred mailer.Credential, opt mailer.ListOptions) ([]mailer.Message, error) {
	result, err := c.list(ctx, cred, opt, false)
	return result.Messages, err
}

// ListWithUnread 实现 mailer.UnreadLister：在同一次会话里顺带取未读数。
//
// 未读是 Graph 维护的聚合值，消息列表里没有它，只能单独问
// mailFolders 的收件箱与垃圾箱；复用已有会话，不额外换令牌。
func (c *Client) ListWithUnread(
	ctx context.Context, cred mailer.Credential, opt mailer.ListOptions,
) (mailer.ListResult, error) {
	return c.list(ctx, cred, opt, true)
}

func (c *Client) list(
	ctx context.Context, cred mailer.Credential, opt mailer.ListOptions, withUnread bool,
) (mailer.ListResult, error) {
	folder, err := folderPath(opt.Folder)
	if err != nil {
		return mailer.ListResult{}, err
	}
	top := opt.Top
	if top <= 0 {
		top = 20
	}
	query := url.Values{
		"$top":     {fmt.Sprint(top)},
		"$orderby": {"receivedDateTime desc"},
		"$select":  {listSelect},
	}
	if opt.Skip > 0 {
		query.Set("$skip", fmt.Sprint(opt.Skip))
	}
	path := "/me/mailFolders/" + folder + "/messages?" + query.Encode()

	return withSession(ctx, c, cred, func(ctx context.Context, s *session) (mailer.ListResult, error) {
		var payload struct {
			Value []graphMessage `json:"value"`
		}
		if err := c.doJSON(ctx, s, "GET", path, nil, &payload); err != nil {
			return mailer.ListResult{}, err
		}
		out := make([]mailer.Message, 0, len(payload.Value))
		for _, m := range payload.Value {
			out = append(out, m.toMessage(opt.Folder))
		}
		result := mailer.ListResult{Messages: out}
		// 未读查询失败不影响列表：它只是一个缓存值，下一次检查仍会写回。
		// 不限定当前文件夹：返回的是收件箱+垃圾箱两个原始数，与正在看哪个
		// 文件夹无关，service 决定何时要它（手动刷新收件箱/已收信时）。
		if withUnread {
			if counts, err := c.unreadCounts(ctx, s); err == nil {
				result.Unread = &counts
			}
		}
		return result, nil
	})
}

// Detail 实现 mailer.Client。idMode 对 Graph 无意义，仅为满足接口。
func (c *Client) Detail(
	ctx context.Context, cred mailer.Credential, folder mailer.Folder, id, _ string,
) (*mailer.Detail, error) {
	if strings.TrimSpace(id) == "" {
		return nil, newError(mailer.ErrKindProviderError, "缺少邮件 id", 0, nil)
	}
	messagePath := "/me/messages/" + url.PathEscape(id) + "?$select=" + url.QueryEscape(detailSelect)
	attachmentPath := "/me/messages/" + url.PathEscape(id) +
		"/attachments?$select=" + url.QueryEscape("id,name,contentType,size,isInline")

	return withSession(ctx, c, cred, func(ctx context.Context, s *session) (*mailer.Detail, error) {
		// 正文与附件列表用一个 $batch 往返取回：串行两请求时打开带附件的信
		// 要付两遍网络延迟。$batch 不可用时回退串行，附件失败仍不拦正文。
		if detail, err, ok := c.detailBatch(ctx, s, folder, messagePath, attachmentPath); ok {
			return detail, err
		}
		return c.detailSequential(ctx, s, folder, messagePath, attachmentPath)
	})
}

// detailBatch 用 $batch 一次取正文 + 附件列表。ok=false 表示 $batch 本身
// 不可用、应回退串行；ok=true 时 err 是正文请求的最终结果。
func (c *Client) detailBatch(
	ctx context.Context, s *session, folder mailer.Folder, messagePath, attachmentPath string,
) (*mailer.Detail, error, bool) {
	var payload batchResponse
	err := c.doJSON(ctx, s, "POST", "/$batch", map[string]any{
		"requests": []batchRequest{
			{ID: "0", Method: "GET", URL: messagePath},
			{ID: "1", Method: "GET", URL: attachmentPath},
		},
	}, &payload)
	if err != nil {
		if batchWorthFallback(err) {
			return nil, nil, false
		}
		return nil, err, true
	}
	var raw graphMessage
	var attachments []mailer.AttachmentMeta
	seenMessage := false
	for _, resp := range payload.Responses {
		switch resp.ID {
		case "0":
			seenMessage = true
			if resp.Status < 200 || resp.Status >= 300 {
				return nil, classifyAPIError(resp.Status, resp.Body), true
			}
			if err := json.Unmarshal(resp.Body, &raw); err != nil {
				return nil, newError(mailer.ErrKindProviderError, "解析 Graph 响应失败", resp.Status, err), true
			}
		case "1":
			// 附件列表取不到不该让整封信打不开——正文才是用户要看的东西。
			if resp.Status >= 200 && resp.Status < 300 {
				var list struct {
					Value []graphAttachment `json:"value"`
				}
				if err := json.Unmarshal(resp.Body, &list); err == nil {
					for _, a := range list.Value {
						attachments = append(attachments, a.toMeta())
					}
				}
			}
		}
	}
	if !seenMessage {
		// 必需子响应缺失时不能返回空详情冒充成功，回退串行再取一次。
		return nil, nil, false
	}
	detail := buildGraphDetail(raw, folder)
	if raw.HasAttachments {
		detail.Attachments = attachments
	}
	return detail, nil, true
}

func (c *Client) detailSequential(
	ctx context.Context, s *session, folder mailer.Folder, messagePath, attachmentPath string,
) (*mailer.Detail, error) {
	var raw graphMessage
	if err := c.doJSON(ctx, s, "GET", messagePath, nil, &raw); err != nil {
		return nil, err
	}
	detail := buildGraphDetail(raw, folder)
	if !raw.HasAttachments {
		return detail, nil
	}
	var payload struct {
		Value []graphAttachment `json:"value"`
	}
	if err := c.doJSON(ctx, s, "GET", attachmentPath, nil, &payload); err != nil {
		return detail, nil
	}
	for _, a := range payload.Value {
		detail.Attachments = append(detail.Attachments, a.toMeta())
	}
	return detail, nil
}

func buildGraphDetail(raw graphMessage, folder mailer.Folder) *mailer.Detail {
	detail := &mailer.Detail{
		Message:  raw.toMessage(folder),
		Body:     raw.Body.Content,
		BodyType: strings.ToLower(raw.Body.ContentType),
	}
	if detail.BodyType == "" {
		detail.BodyType = "text"
	}
	return detail
}

// Attachment 实现 mailer.Client。idMode 对 Graph 无意义，仅为满足接口。
//
// 流式两步：先 $select 取元数据（不含 contentBytes），再 GET .../$value
// 拿原始字节流。旧实现取 contentBytes 的 base64 全量解码进内存，
// 大附件或多人并发下载会把进程内存打爆。
// 流一旦交到调用方，读失败不再重试/换代理——已经发出的字节无法回滚，
// withSession 的 failover 只覆盖建流之前的失败。
func (c *Client) Attachment(
	ctx context.Context, cred mailer.Credential, _ mailer.Folder, msgID, _, attID string,
) (*mailer.Attachment, error) {
	if strings.TrimSpace(msgID) == "" || strings.TrimSpace(attID) == "" {
		return nil, newError(mailer.ErrKindProviderError, "缺少邮件 id 或附件 id", 0, nil)
	}
	base := "/me/messages/" + url.PathEscape(msgID) + "/attachments/" + url.PathEscape(attID)

	return withSession(ctx, c, cred, func(ctx context.Context, s *session) (*mailer.Attachment, error) {
		var raw graphAttachment
		metaPath := base + "?$select=id,name,contentType,size,isInline"
		if err := c.doJSON(ctx, s, "GET", metaPath, nil, &raw); err != nil {
			return nil, err
		}
		body, length, err := c.doStream(ctx, s, base+"/$value")
		if err != nil {
			return nil, err
		}
		meta := raw.toMeta()
		if meta.Size == 0 && length > 0 {
			meta.Size = length
		}
		return &mailer.Attachment{AttachmentMeta: meta, Body: body}, nil
	})
}

// doStream 发 GET 并把 2xx 响应体原样交出（调用方负责 Close）。
// 非 2xx 时读一小段错误体走与 doJSON 相同的分类，避免把错误页当附件发出去。
func (c *Client) doStream(ctx context.Context, s *session, path string) (io.ReadCloser, int64, error) {
	req, err := c.newRequest(ctx, s, "GET", path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "*/*")
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, newError(mailer.ErrKindCanceled, "请求已取消", 0, err)
		}
		if mailer.IsProxyAuthenticationError(err) {
			return nil, 0, newError(mailer.ErrKindProxyFailed,
				"代理认证失败，请检查代理账号和密码", 0, err)
		}
		return nil, 0, newError(mailer.ErrKindNetwork, "请求 Graph 失败", 0, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		if resp.StatusCode == 401 {
			c.cfg.Cache.dropToken(s.token)
		}
		return nil, 0, classifyAPIError(resp.StatusCode, raw)
	}
	return resp.Body, resp.ContentLength, nil
}
