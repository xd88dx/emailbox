package mailer

import (
	"context"
	"io"
	"time"
)

// Folder 是邮件夹。IMAP 侧由 folder 解析表映射到各服务商的实际名称。
type Folder string

const (
	FolderInbox   Folder = "inbox"
	FolderJunk    Folder = "junkemail"
	FolderDeleted Folder = "deleteditems"
	// FolderAll 聚合收件箱与垃圾箱，按时间倒序。它不对应任何真实邮件夹，
	// 由上层分别拉取后归并。
	FolderAll Folder = "all"
)

// ValidFolder 判断取值是否为支持的邮件夹。
func ValidFolder(f Folder) bool {
	switch f {
	case FolderInbox, FolderJunk, FolderDeleted, FolderAll:
		return true
	}
	return false
}

// DeleteMode 是删除邮件的处置方式，由用户的「删除偏好」设置决定。
type DeleteMode string

const (
	// DeleteModeMove 先标为已读，再移入已删除邮件夹——点错还有地方找回。
	DeleteModeMove DeleteMode = "move"
	// DeleteModePurge 真删：IMAP 是 \Deleted+EXPUNGE，Graph 是 permanentDelete。
	DeleteModePurge DeleteMode = "purge"
	// DeleteModeMoveOnly 只许移入已删除，任何情况下都不真删：邮件已在
	// 已删除夹、或服务器找不到已删除夹时，该封直接失败而不是退回真删。
	// 这是给 API Key 的内部模式，用户输入经 NormalizeDeleteMode 永远
	// 产生不了它（只认 move/purge），只能由 handler 对 Key 调用时设定。
	DeleteModeMoveOnly DeleteMode = "move_only"
)

// NormalizeDeleteMode 把空值与非法值回落到默认（移入已删除）。
func NormalizeDeleteMode(mode string) DeleteMode {
	if mode == string(DeleteModePurge) {
		return DeleteModePurge
	}
	return DeleteModeMove
}

// ID 模式。IMAP 的 UID 与序列号是两套编号，混用会取到错误的邮件——
// outlookEmail 修过这个真实 bug，所以列表返回的 IDMode 必须如实标注，
// 详情与附件请求也必须带回同一个值。
const (
	IDModeUID      = "uid"
	IDModeSequence = "sequence"
	// IDModeNone 保留给不使用 IMAP 编号的外部协议。
	IDModeNone = ""
)

// 通道名。写回 mail_accounts.auth_channel，下次优先尝试。
const (
	ChannelGraph     = "graph"
	ChannelIMAPNew   = "imap_new"
	ChannelIMAPOld   = "imap_old"
	ChannelIMAPGmail = "imap_gmail"
	// ChannelIMAP 用于非 Outlook 的密码鉴权账号，它只有这一条通道。
	ChannelIMAP = "imap"
)

// Credential 是解密后的账号凭据，只在内存里流转。
// mailer 包不碰数据库：由 service 层取出账号、解密、组装成它再调用。
type Credential struct {
	Email        string
	Provider     string
	AccountType  AccountType
	ClientID     string
	ClientSecret string
	RefreshToken string
	Password     string
	IMAPHost     string
	IMAPPort     int
	IMAPPassword string
	// AuthChannel 是上次成功的通道，回退链会把它提到最前面先试。
	AuthChannel string
	Proxy       ProxyConfig
}

// Message 是邮件列表里的一条。
type Message struct {
	ID             string    `json:"id"`
	IDMode         string    `json:"id_mode"`
	Folder         Folder    `json:"folder"`
	Subject        string    `json:"subject"`
	From           string    `json:"from"`
	To             string    `json:"to"`
	Cc             string    `json:"cc"`
	ReceivedAt     time.Time `json:"received_at"`
	IsRead         bool      `json:"is_read"`
	HasAttachments bool      `json:"has_attachments"`
	// IsAd 是广告/批量邮件判定（见 IsAdMail），列表打 AD 徽章用。
	IsAd        bool   `json:"is_ad"`
	BodyPreview string `json:"body_preview"`
}

// AttachmentMeta 是附件的元信息，不含内容。
type AttachmentMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	IsInline    bool   `json:"is_inline"`
}

// Detail 是邮件详情。
type Detail struct {
	Message
	Body     string `json:"body"`
	BodyType string `json:"body_type"` // text | html
	// Attachments 只有元信息；内容通过 Attachment 单独取，避免详情响应体过大。
	Attachments []AttachmentMeta `json:"attachments"`
}

// Attachment 是附件内容。
type Attachment struct {
	AttachmentMeta
	// Content 与 Body 二选一：IMAP 整信解析后字节已在内存，走 Content；
	// Graph 走 Body 流式，避免大附件全量驻内存。
	Content []byte
	// Body 非 nil 时调用方必须 Close（读完或放弃都要关），
	// 否则上游连接无法归还连接池。
	Body io.ReadCloser
}

// MessageRef 指向一封邮件，供标已读/删除这类批量操作使用。
type MessageRef struct {
	ID     string `json:"id"`
	IDMode string `json:"id_mode"`
	Folder Folder `json:"folder"`
	// WasUnread 由调用方在批量标已读时带上:协议层只负责写 \Seen 标记,
	// 服务层靠它把账号的未读缓存减掉相应条数(只算收件箱)。
	WasUnread bool `json:"was_unread,omitempty"`
}

// ListOptions 是列表请求的参数。
type ListOptions struct {
	Folder Folder
	Skip   int
	Top    int
}

// UnreadCounts 是收件箱与垃圾箱各自的未读数。
//
// 分开返回而不是给一个总数：列表角标按用户本机偏好显示（收件箱口径或
// 「已收信」= 两者相加），偏好只在前端，协议层只负责把两个原始数查准。
type UnreadCounts struct {
	Inbox int
	Junk  int
}

// ListResult 是一次列表拉取的结果。
type ListResult struct {
	Messages []Message
	// Unread 是本次顺带查到的未读数（收件箱+垃圾箱分开）。nil 表示这次没查，或没查到。
	Unread *UnreadCounts
}

// UnreadLister 是「拉列表时顺带查未读数」的可选能力。
//
// 独立于 Client：单独的未读查询要重新建连、鉴权，过代理时尤其慢。
// 只有手动刷新列表时 service 才用类型断言挑出实现了它的通道，
// 其余通道退回普通 List。
type UnreadLister interface {
	ListWithUnread(ctx context.Context, cred Credential, opt ListOptions) (ListResult, error)
}

// ItemResult 是批量操作里单封邮件的结果。
type ItemResult struct {
	Ref   MessageRef `json:"ref"`
	OK    bool       `json:"ok"`
	Error string     `json:"error,omitempty"`
}

// BatchResult 是批量操作的汇总。
type BatchResult struct {
	Succeeded int          `json:"succeeded"`
	Failed    int          `json:"failed"`
	Items     []ItemResult `json:"items"`
}

// TokenRefresher 只交换 OAuth 令牌，不访问邮箱。独立于 Client，避免让密码型通道
// 或仅做邮件操作的测试桩也承诺具备令牌刷新能力。
type TokenRefresher interface {
	RefreshToken(ctx context.Context, cred Credential) error
}

// UnreadCounter 查询收件箱与垃圾箱的未读数。
//
// 独立于 Client:它只需要元数据命令,不应强迫所有测试桩与通道都实现。
// Graph 与 IMAP 都实现了它,Chain 负责按通道转发。
type UnreadCounter interface {
	UnreadCount(ctx context.Context, cred Credential) (UnreadCounts, error)
}

// AllReadMarker 把一个账号所有文件夹里的邮件标为已读。
//
// 「所有文件夹」由实现负责展开:IMAP 逐个 SELECT 后 STORE,Graph 按
// mailFolders 分页取未读再批量 PATCH。
type AllReadMarker interface {
	MarkAllRead(ctx context.Context, cred Credential) error
}

// Client 是一个邮件通道。imapx 按认证方式构造不同通道，chain 负责回退。
//
// 所有方法都收 context：超时由 service 层用 OverallTimeout 统一控制。
// 只在单次调用上设超时是不够的——整条回退链（3 个通道各自超时）会累计到两分钟以上。
type Client interface {
	// Channel 返回该实现的通道名，用于写回 auth_channel 与错误归因。
	Channel() string
	List(ctx context.Context, cred Credential, opt ListOptions) ([]Message, error)
	Detail(ctx context.Context, cred Credential, folder Folder, id, idMode string) (*Detail, error)
	// Attachment 的 idMode 说的是 msgID 的编号方式，不是附件的。
	// 它必须与列表里返回的 IDMode 一致：IMAP 上按 UID 去取序列号标识的邮件
	// （或反过来）会取到另一封信的附件。
	Attachment(ctx context.Context, cred Credential, folder Folder, msgID, idMode, attID string) (*Attachment, error)
	MarkRead(ctx context.Context, cred Credential, items []MessageRef) (BatchResult, error)
	// Delete 按 mode 处置邮件。mode 语义见 DeleteMode。
	Delete(ctx context.Context, cred Credential, items []MessageRef, mode DeleteMode) (BatchResult, error)
}
