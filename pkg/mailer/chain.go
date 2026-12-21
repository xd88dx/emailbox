package mailer

import (
	"context"
	"errors"
	"log/slog"
	"strings"
)

// ChannelOrder 返回该账号要依次尝试的通道名。
//
// 密码鉴权的普通 IMAP 账号只有一条通道；Outlook OAuth 账号有三条：
// Graph → 新版 IMAP → 旧版 IMAP；Gmail OAuth 账号使用 Gmail IMAP 通道。若账号上记着 auth_channel（上次成功的通道），
// 把它提到最前面，减少账号每次从首个端点开始重试的开销。
func ChannelOrder(cred Credential) []string {
	if strings.EqualFold(strings.TrimSpace(cred.Provider), "gmail") && strings.TrimSpace(cred.RefreshToken) != "" {
		return []string{ChannelIMAPGmail}
	}
	if cred.AccountType != AccountTypeOutlook {
		return []string{ChannelIMAP}
	}
	order := []string{ChannelGraph, ChannelIMAPNew, ChannelIMAPOld}
	last := strings.TrimSpace(cred.AuthChannel)
	if last == "" {
		return order
	}
	out := make([]string, 0, len(order))
	for _, c := range order {
		if c == last {
			out = append([]string{c}, out...)
			continue
		}
		out = append(out, c)
	}
	// 上次成功的通道若不在候选表里（比如账号类型被改过），忽略它按默认顺序走。
	if out[0] != last {
		return order
	}
	return out
}

// ChannelSuccess 是回退链成功时的回执，供 service 层把结果写回账号。
type ChannelSuccess struct {
	// Channel 是本次成功的通道；与账号上记的不同时应写回。
	Channel string
	// Attempts 是成功之前的失败记录，全部已脱敏。即使最终成功也值得留下：
	// 主代理持续故障时这里能看出来。
	Attempts []Attempt
}

// Chain 按通道顺序依次尝试，直到某条成功。
type Chain struct {
	// clients 按通道名索引可用的实现。
	clients map[string]Client
	// OnSuccess 在某条通道成功后调用，供上层写回 auth_channel。
	// 允许为 nil（例如 cmd/mailprobe 这类不落库的调用方）。
	OnSuccess func(cred Credential, result ChannelSuccess)
}

// NewChain 组装回退链。
func NewChain(clients map[string]Client) *Chain {
	return &Chain{clients: clients}
}

// Channel 让 Chain 自身也满足 Client 接口。它没有固定通道，返回空串。
func (c *Chain) Channel() string { return "" }

// run 是回退链的核心：按顺序试通道，遇到不可回退的错误立即停手。
//
// 泛型化是为了让五个接口方法共享同一套回退与记账逻辑——
// 早期把逻辑复制五份的话，「哪些错误不该回退」这种判断迟早会在某一份里改漏。
func runChain[T any](
	ctx context.Context, c *Chain, cred Credential,
	call func(client Client) (T, error),
) (T, error) {
	return runChainOn(ctx, c, cred, nil, call)
}

// runChainOn 只在 allowed 通道内回退（nil 表示全部）。
// 带邮件 ID 的操作必须按 ID 体系限定通道：Graph 的不透明 ID 喂给 IMAP
// 会被当 UID 解析，纯数字形态时删掉的是另一封信；反向同样无意义。
func runChainOn[T any](
	ctx context.Context, c *Chain, cred Credential, allowed map[string]bool,
	call func(client Client) (T, error),
) (T, error) {
	var zero T
	order := ChannelOrder(cred)
	if allowed != nil {
		filtered := order[:0]
		for _, ch := range order {
			if allowed[ch] {
				filtered = append(filtered, ch)
			}
		}
		order = filtered
	}
	attempts := make([]Attempt, 0, len(order))
	var lastErr error

	for _, channel := range order {
		client, ok := c.clients[channel]
		if !ok {
			continue
		}
		// 调用方取消或整体超时后不该再试下一条通道。
		if err := ctx.Err(); err != nil {
			return zero, newError(ErrKindCanceled, channel, "请求已取消", err)
		}

		result, err := call(client)
		if err == nil {
			if c.OnSuccess != nil {
				c.OnSuccess(cred, ChannelSuccess{Channel: channel, Attempts: attempts})
			}
			return result, nil
		}

		lastErr = err
		attempts = append(attempts, Attempt{
			Channel: channel,
			Kind:    KindOf(err),
			Message: err.Error(),
		})

		if !RetriableFrom(channel, err) {
			// 账号被封这类错误换通道也是同样的结果，
			// 继续试只会浪费三倍时间并加重上游风控。
			slog.Debug("通道失败且不可回退，停止尝试",
				"channel", channel, "kind", KindOf(err), "email", MaskEmail(cred.Email))
			return zero, withAttempts(err, attempts)
		}
		slog.Debug("通道失败，尝试下一条",
			"channel", channel, "kind", KindOf(err), "email", MaskEmail(cred.Email))
	}

	if lastErr == nil {
		return zero, newError(ErrKindProviderError, "", "没有可用的通道", nil)
	}
	return zero, withAttempts(lastErr, attempts)
}

// withAttempts 把尝试记录附到错误上。非本包的错误先包一层，
// 否则整条回退路径会丢失，排障时只能看到最后一条通道的报错。
func withAttempts(err error, attempts []Attempt) error {
	var e *Error
	if errors.As(err, &e) {
		e.Attempts = attempts
		return e
	}
	wrapped := newError(KindOf(err), "", err.Error(), err)
	wrapped.Attempts = attempts
	return wrapped
}

func (c *Chain) List(ctx context.Context, cred Credential, opt ListOptions) ([]Message, error) {
	return runChain(ctx, c, cred, func(client Client) ([]Message, error) {
		return client.List(ctx, cred, opt)
	})
}

// ListWithUnread 按通道顺序拉列表；通道支持时顺带查收件箱未读数。
// 不支持该能力的通道（测试桩、以后新增的实现）退回普通 List，
// 未读数留空由上层决定是否沿用旧值。
func (c *Chain) ListWithUnread(ctx context.Context, cred Credential, opt ListOptions) (ListResult, error) {
	return runChain(ctx, c, cred, func(client Client) (ListResult, error) {
		lister, ok := client.(UnreadLister)
		if !ok {
			messages, err := client.List(ctx, cred, opt)
			return ListResult{Messages: messages}, err
		}
		return lister.ListWithUnread(ctx, cred, opt)
	})
}

// channelsForIDMode 返回能理解该 ID 体系的通道集合。
// IDModeNone 是 Graph 不透明 ID；uid/sequence 是 IMAP 编号。
func channelsForIDMode(cred Credential, idMode string) map[string]bool {
	if cred.AccountType != AccountTypeOutlook ||
		idMode == IDModeUID || idMode == IDModeSequence {
		return map[string]bool{ChannelIMAP: true, ChannelIMAPNew: true, ChannelIMAPOld: true, ChannelIMAPGmail: true}
	}
	return map[string]bool{ChannelGraph: true}
}

// channelsForItems 按批次的 ID 体系限定通道。混合体系的批次不存在
// （同一列表只来自一个通道），取第一项判定即可。
func channelsForItems(cred Credential, items []MessageRef) map[string]bool {
	if len(items) == 0 {
		return nil
	}
	return channelsForIDMode(cred, items[0].IDMode)
}

func (c *Chain) Detail(ctx context.Context, cred Credential, folder Folder, id, idMode string) (*Detail, error) {
	return runChainOn(ctx, c, cred, channelsForIDMode(cred, idMode), func(client Client) (*Detail, error) {
		return client.Detail(ctx, cred, folder, id, idMode)
	})
}

func (c *Chain) Attachment(ctx context.Context, cred Credential, folder Folder, msgID, idMode, attID string) (*Attachment, error) {
	return runChainOn(ctx, c, cred, channelsForIDMode(cred, idMode), func(client Client) (*Attachment, error) {
		return client.Attachment(ctx, cred, folder, msgID, idMode, attID)
	})
}

func (c *Chain) MarkRead(ctx context.Context, cred Credential, items []MessageRef) (BatchResult, error) {
	return runChainOn(ctx, c, cred, channelsForItems(cred, items), func(client Client) (BatchResult, error) {
		return client.MarkRead(ctx, cred, items)
	})
}

func (c *Chain) Delete(ctx context.Context, cred Credential, items []MessageRef, mode DeleteMode) (BatchResult, error) {
	return runChainOn(ctx, c, cred, channelsForItems(cred, items), func(client Client) (BatchResult, error) {
		return client.Delete(ctx, cred, items, mode)
	})
}

// RefreshToken 与收信共用通道顺序和成功回执，但只调用令牌端点。
// 用 List 代替会额外建立邮箱连接，让取信故障被误报成令牌刷新失败。
func (c *Chain) RefreshToken(ctx context.Context, cred Credential) error {
	_, err := runChain(ctx, c, cred, func(client Client) (struct{}, error) {
		refresher, ok := client.(TokenRefresher)
		if !ok {
			return struct{}{}, newError(ErrKindProviderError, client.Channel(), "当前通道不支持 OAuth 令牌刷新", nil)
		}
		return struct{}{}, refresher.RefreshToken(ctx, cred)
	})
	return err
}

// UnreadCount 按通道顺序查询收件箱与垃圾箱未读数。
func (c *Chain) UnreadCount(ctx context.Context, cred Credential) (UnreadCounts, error) {
	return runChain(ctx, c, cred, func(client Client) (UnreadCounts, error) {
		counter, ok := client.(UnreadCounter)
		if !ok {
			return UnreadCounts{}, newError(ErrKindProviderError, client.Channel(), "当前通道不支持未读检查", nil)
		}
		return counter.UnreadCount(ctx, cred)
	})
}

// MarkAllRead 按通道顺序把全部文件夹的邮件标为已读。
func (c *Chain) MarkAllRead(ctx context.Context, cred Credential) error {
	_, err := runChain(ctx, c, cred, func(client Client) (struct{}, error) {
		marker, ok := client.(AllReadMarker)
		if !ok {
			return struct{}{}, newError(ErrKindProviderError, client.Channel(), "当前通道不支持批量标已读", nil)
		}
		return struct{}{}, marker.MarkAllRead(ctx, cred)
	})
	return err
}

// MaskEmail 把邮箱打码后写日志：u***@outlook.com。
// 协议层的日志字段里绝不出现完整邮箱、令牌或代理口令。
func MaskEmail(email string) string {
	at := strings.Index(email, "@")
	if at <= 0 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}
