# 04 · 邮件协议层设计（`pkg/mailer`）

> **当前实现（2026-09）**：Microsoft Graph 邮件通道已恢复，实现在 `pkg/mailer/graph/`。
> Outlook 按 `graph → imap_new → imap_old` 回退；Gmail 使用 `imap_gmail`（Gmail XOAUTH2）；
> QQ、163、126、Yahoo、2925 与自定义邮箱使用 `imap`。

本文档是整个方案里**必须严格照搬 outlookEmail 实战经验**的部分。
这些常量、端点、scope、回退顺序、文件夹名，都是靠大量真实账号试出来的，
凭常识重新设计几乎一定会踩坑。来源标注为 `outlookEmail/outlook_web/segments/*.py`。

## 1. 领域接口

```go
// pkg/mailer/mailer.go
package mailer

type Folder string
const (
    FolderInbox    Folder = "inbox"
    FolderJunk     Folder = "junkemail"
    FolderDeleted  Folder = "deleteditems"
    FolderAll      Folder = "all"      // 聚合 inbox + junk，按时间倒序
)

type DeleteMode string
const (
    DeleteModeMove  DeleteMode = "move"  // 默认：标已读后移入已删除（见 §4.2 / §5.7）
    DeleteModePurge DeleteMode = "purge" // 真删，不经过已删除
)
// NormalizeDeleteMode：只有 "purge" 是真删，空值与非法值一律回落 move。

type Credential struct {
    Email        string
    Provider     string      // outlook/gmail/qq/...
    AccountType  AccountType // outlook | imap
    ClientID     string
    ClientSecret string
    RefreshToken string   // 已解密
    Password     string   // 已解密
    IMAPHost     string
    IMAPPort     int
    IMAPPassword string   // 已解密
    AuthChannel  string   // 上次成功的通道，优先尝试
    Proxy        ProxyConfig
}

type Message struct {
    ID             string    // provider message id
    IDMode         string    // uid | sequence
    Folder         Folder
    Subject        string
    From           string
    To             string
    Cc             string
    ReceivedAt     time.Time
    IsRead         bool
    HasAttachments bool
    BodyPreview    string
}

type Detail struct {
    Message
    Body        string
    BodyType    string   // text | html
    Attachments []AttachmentMeta
}

type ListOptions struct{ Folder Folder; Skip, Top int }

type Client interface {
    Channel() string
    List(ctx context.Context, cred Credential, opt ListOptions) ([]Message, error)
    Detail(ctx context.Context, cred Credential, folder Folder, id, idMode string) (*Detail, error)
    Attachment(ctx context.Context, cred Credential, folder Folder, msgID, idMode, attID string) (*Attachment, error)
    MarkRead(ctx context.Context, cred Credential, items []MessageRef) (BatchResult, error)
    Delete(ctx context.Context, cred Credential, items []MessageRef, mode DeleteMode) (BatchResult, error)
}

// 通道级实现：graph.Client / imapx.Client（按 Config.Channel 分 imap_new / imap_old /
// imap_gmail / imap）。mailer.Chain 组合它们并实现回退，对外只暴露一个 Client。
```

**所有方法都接受 `context.Context`**，超时由 service 层用
`context.WithTimeout(ctx, cfg.Mail.OverallTimeout)` 统一控制。
这是相对 Python 版的实质改进——Python 只在每个 HTTP/IMAP 调用上设超时，
整条回退链（3 个通道 × 各自超时）可能累计到 2 分钟以上。

## 2. 常量（照抄，勿改）

来源：`01_bootstrap.py:166-175`

```go
const (
    TokenURLLive   = "https://login.live.com/oauth20_token.srf"                          // 旧版 IMAP
    TokenURLGraph  = "https://login.microsoftonline.com/common/oauth2/v2.0/token"        // Graph
    TokenURLIMAP   = "https://login.microsoftonline.com/consumers/oauth2/v2.0/token"     // 新版 IMAP
    TokenURLGoogle = "https://oauth2.googleapis.com/token"                               // Gmail

    IMAPServerOld   = "outlook.office365.com"
    IMAPServerNew   = "outlook.live.com"
    IMAPServerGmail = "imap.gmail.com"
    DefaultIMAPPort = 993

    ScopeIMAP         = "https://outlook.office.com/IMAP.AccessAsUser.All offline_access"
    ScopeGraphDefault = "https://graph.microsoft.com/.default"
    ScopeGmailIMAP    = "https://mail.google.com/"

    DefaultMicrosoftOAuthClientID = "9e5f94bc-e8a4-4e73-b8be-63364c29d753"
    DefaultOAuthRedirectURI = "http://localhost:8080"
)

// Gmail 授权链接还会申请 openid email profile，以便核对账号身份。
```

> **`login.live.com` 端点特殊性**：请求体里**不带 scope**，只有
> `client_id / grant_type=refresh_token / refresh_token`。这是旧版 IMAP 通道专用。
> 来源 `outlook_mail_reader.py:113-119`。

### 2.1 Provider 表

来源：`01_bootstrap.py:570-644`

```go
var Providers = map[string]Provider{
    "outlook": {Code: "outlook", Label: "Outlook",    IMAPHost: IMAPServerNew,        IMAPPort: 993, Type: AccountTypeOutlook},
    "gmail":   {Code: "gmail",   Label: "Gmail",      IMAPHost: "imap.gmail.com",     IMAPPort: 993, Type: AccountTypeIMAP},
    "qq":      {Code: "qq",      Label: "QQ邮箱",     IMAPHost: "imap.qq.com",        IMAPPort: 993, Type: AccountTypeIMAP},
    "163":     {Code: "163",     Label: "163邮箱",    IMAPHost: "imap.163.com",       IMAPPort: 993, Type: AccountTypeIMAP},
    "126":     {Code: "126",     Label: "126邮箱",    IMAPHost: "imap.126.com",       IMAPPort: 993, Type: AccountTypeIMAP},
    "yahoo":   {Code: "yahoo",   Label: "Yahoo",      IMAPHost: "imap.mail.yahoo.com", IMAPPort: 993, Type: AccountTypeIMAP},
    "2925":    {Code: "2925",    Label: "2925邮箱",   IMAPHost: "imap.2925.com",      IMAPPort: 993, Type: AccountTypeIMAP},
    "custom":  {Code: "custom",  Label: "自定义 IMAP", IMAPHost: "",                   IMAPPort: 993, Type: AccountTypeIMAP},
}

var domainProvider = map[string]string{ // 未导出
    "outlook.com": "outlook", "hotmail.com": "outlook", "live.com": "outlook", "live.cn": "outlook",
    "gmail.com": "gmail", "googlemail.com": "gmail",
    "qq.com": "qq", "foxmail.com": "qq",
    "163.com": "163", "126.com": "126",
    "yahoo.com": "yahoo", "yahoo.co.jp": "yahoo", "yahoo.co.uk": "yahoo",
    // 阿里云域名不再由内置 provider 推断；需要时使用 custom IMAP 配置。
    "2925.com": "2925",
}
```

### 2.2 IMAP 文件夹候选表

来源：`01_bootstrap.py:646-688`。**这些 `&V4NXPpCuTvY-` 是 IMAP modified UTF-7 编码的中文名。**

> **⚠️ 本表原先有一处错**：QQ/163/126 与 2925 的 `FolderDeleted` 候选原本写的是
> `&XfJT0ZABkK5O9g-` 与 `&XfJT0ZAB-`，解码出来是**「已发送邮件」/「已发送」**，不是已删除。
> 照抄的话，用户点「已删除」会 SELECT 到发件箱——看到的是自己发出去的信，
> 在那里执行删除就是真的删发件箱。正确值是 `&XfJSIJZkkK5O9g-` / `&XfJSIJZk-`，下表已修正。
>
> 编码名靠肉眼 review 看不出来，`imapx` 里有 `TestEncodedFolderNamesDecodeToWhatTheyClaim`
> 逐条解码校验这张表，新增服务商时它会拦住同类错误。

```go
var ProviderFolders = map[string]map[Folder][]string{
    "gmail": {
        FolderInbox:   {"INBOX", "Inbox"},
        FolderJunk:    {"[Gmail]/Spam", "[Gmail]/垃圾邮件"},
        FolderDeleted: {"[Gmail]/Trash", "[Gmail]/已删除邮件"},
    },
    // &V4NXPpCuTvY- = 垃圾邮件；&XfJSIJZkkK5O9g- = 已删除邮件
    "qq":  {FolderInbox: {"INBOX","Inbox"}, FolderJunk: {"Junk","&V4NXPpCuTvY-"}, FolderDeleted: {"Deleted Messages","&XfJSIJZkkK5O9g-"}},
    "163": {同 qq},
    "126": {同 qq},
    "yahoo": {FolderInbox: {"INBOX","Inbox"}, FolderJunk: {"Bulk Mail","Spam"}, FolderDeleted: {"Trash"}},
    // &V4NXPnux- = 垃圾箱；&XfJSIJZk- = 已删除
    "2925": {FolderInbox: {"INBOX","Inbox"},
             FolderJunk:    {"&V4NXPnux-","Junk","Junk Email","Spam","SPAM"},
             FolderDeleted: {"&XfJSIJZk-","Trash","Deleted","Deleted Items","Deleted Messages"}},
    "_default": {
        FolderInbox:   {"INBOX", "Inbox"},
        FolderJunk:    {"Junk", "Junk Email", "Spam", "SPAM", "Bulk Mail"},
        FolderDeleted: {"Trash", "Deleted", "Deleted Items", "Deleted Messages"},
    },
}

// LIST 结果打分匹配用的别名集合（小写比较）
var FolderMatchAliases = map[Folder][]string{
    FolderInbox:   {"inbox", "收件箱"},
    FolderJunk:    {"junk", "junk email", "spam", "bulk mail", "垃圾邮件", "垃圾箱"},
    FolderDeleted: {"trash", "deleted", "deleted items", "deleted messages", "已删除邮件", "已删除", "垃圾箱"},
}
```

## 3. 通道回退链（`pkg/mailer/chain.go`）

对应 `03_mail_helpers.py` 各 `*_result` 函数与调用方的组合逻辑。

```
账号 provider == "gmail" 且有 refresh_token
    → 单通道：Gmail IMAP + XOAUTH2

账号 account_type == "imap"（QQ/163/126/Yahoo/2925/...）
    → 单通道：IMAP + 密码鉴权（LOGIN/PLAIN）

账号 account_type == "outlook"（OAuth）
    → 通道顺序（若 auth_channel 有值则把它提到最前）：
        1. graph      graph.microsoft.com   （token: TokenURLGraph，Graph scopes）
        2. imap_new   outlook.live.com      （token: TokenURLIMAP，  scope=ScopeIMAP）
        3. imap_old   outlook.office365.com （token: TokenURLLive，  无 scope）
    → 任一通道成功：把该通道写回 accounts.auth_channel，本次结果返回
    → 全部失败：返回最后一个通道的结构化错误 + 各通道失败摘要
```

**不该继续回退的情形**（否则白白浪费 3 倍时间并放大风控）：

- 响应体含 `User account is found to be in service abuse mode` → **账号被封**，
  直接返回 `ErrKindBanned`，不再试下一通道，并把 `accounts.status` 置为 `banned`。
  来源：`outlook_mail_reader.py:124`、`03_mail_helpers.py` 多处。
- **IMAP 登录阶段**的 `auth_failed` / 授权码错误不再回退，保留现有停止策略。
  `invalid_grant` 只是 OAuth 错误大类，具体过期、撤销、权限或配置原因按 §8 分类。
- `context.Canceled` / `DeadlineExceeded` → 直接返回。

值得回退的：网络错误、代理错误、单通道 5xx、IMAP SELECT 失败，
**以及 Graph 的 token/API HTTP 响应或 IMAP OAuth 令牌端点返回的
`auth_failed` / `consent_required`**。本地缺少令牌等没有 HTTP 响应的错误不在此列。

> **Graph 的 `auth_failed` 要继续回退**（`mailer.RetriableFrom`，2026-08-27）。
> 这里一度写着「三条通道用的是同一个 refresh_token，一条认证失败则三条都会失败」。
> token 确实是同一个，但**请求的资源与 scope 不同**：Graph 要
> `https://graph.microsoft.com/...`；项目的新版 IMAP 兼容通道向 v2 `consumers` 端点发送
> `https://outlook.office.com/IMAP.AccessAsUser.All offline_access`，旧版兼容通道按历史实现走
> `login.live.com` 且省略 scope。微软说明 refresh token 绑定用户与客户端、不绑定单一资源，
> 但只能为已授权的资源换取 access token。因此管理员回收了 Graph 权限、应用注册变更、
> 或该账号本就只被授予过 IMAP scope，都会打到这个组合上。按旧逻辑这类账号在 Graph 一步就被判死，
> 尽管两条 IMAP 通道拿同一个 token 拉信完全正常。实测确认：mailprobe 逐通道试时
> Graph 报 `auth_failed`，而两条 IMAP 都成功拉到了邮件。
>
> `banned` 仍然立即停手（那才是越试越严的一类），IMAP LOGIN / XOAUTH2 登录阶段的
> `auth_failed` 也仍然立即停手。2026-08-30 补齐 IMAP OAuth 端点的回退：新版与旧版端点、
> scope 不同，一次 HTTP 令牌交换被拒绝不代表另一端点同样失败。
> Graph/IMAP 错误携带 HTTP `StatusCode` 时表示上游 HTTP 响应；本地凭据检查与
> IMAP 协议登录错误没有 HTTP 状态码。
> `mailer.Retriable` 保留原语义，收信与刷新共用 `RetriableFrom`。

### 3.1 令牌刷新复用同一条通道链

手动、批量刷新与收信共用 `ChannelOrder`、回退判断和成功回调，优先上次成功的
`auth_channel`。Graph、IMAP 新版、IMAP 旧版任一通道换取 access token 成功即为刷新成功，
成功通道与上次不同时才窄 UPDATE；响应返回非空且与当前值不同的 refresh token 时，
加密写回数据库。
刷新只访问 OAuth 令牌端点，不建立 IMAP 会话、不取邮件、不消费取件额度。
它证明令牌交换成功，而非保证所有邮件操作都可用；响应未给新 refresh token 时保留旧值。
密码型 IMAP 账号不参与令牌刷新。

微软当前的 IMAP OAuth 文档要求完整的 IMAP scope，并说明可通过 `offline_access`
获得 refresh token。对 `login.microsoftonline.com` v2 端点，刷新时的 `scope` 可省略；若传入，
必须与初始授权的 scope 等同或为其子集。微软要求保存刷新响应中的新值，并明确 v2 平台不会仅因
用旧 refresh token 换取新 token 就吊销旧值。`login.live.com` 是历史兼容端点：微软归档示例的
refresh 请求不带 scope，成功响应会返回 refresh token 并要求更新存储，但不应把 v2
的“使用时不吊销旧值”保证直接扩大到该历史端点。`.local` 原始凭据文件不随数据库轮换更新。
参考：[IMAP OAuth](https://learn.microsoft.com/en-us/exchange/client-developer/legacy-protocols/how-to-authenticate-an-imap-pop-smtp-application-by-using-oauth#get-an-access-token)、
[刷新响应](https://learn.microsoft.com/en-us/entra/identity-platform/v2-oauth2-auth-code-flow#refresh-the-access-token)、
[令牌生命周期](https://learn.microsoft.com/en-us/entra/identity-platform/refresh-tokens)、
[旧版 Microsoft account OAuth（归档）](https://learn.microsoft.com/en-us/previous-versions/office/office-365-api/how-to/onenote-auth#get-a-new-access-token-after-it-expires-consumer-apps)。

## 4. Microsoft Graph 通道（`pkg/mailer/graph/`）

Graph 通道参与 Outlook 回退链。邮件列表、详情、附件、已读与删除均使用 Graph API；
Graph 失败后才按错误分类回退到两条 IMAP OAuth 通道。

### 4.1 Token 获取与 scope 降级

来源：`03_mail_helpers.py:355-444`。**这是最容易被低估的一段逻辑。**

```
候选 scope 依次为：
  1. "configured" = Mail.Read + Mail.ReadWrite + User.Read + offline_access
  2. "read"       = 去掉 Mail.ReadWrite（有些账号只授权了只读）
  3. "default"    = "https://graph.microsoft.com/.default"
（去重后按序尝试；每个候选自身还要走代理 failover）

判定「是否降级重试下一个 scope」：
  HTTP 状态码 ∈ {400, 401, 403} 且结构化错误分类为 consent_required
    只对明确的 scope / 权限 / 同意缺失尝试较低权限
    过期、撤销、MFA、登录频率策略、客户端配置不触发 scope 降级
  否则：直接返回该响应（不再降级）
```

Go 实现要点：响应体只读一次；结构化解析 OAuth `error` 与微软 `error_codes`，
缺少结构化数字码时，只把描述中的完整 AADSTS 码作为兼容信号。数字码用于
best-effort 的诊断细分，不是稳定的 OAuth 协议契约。

**access token 与连接池缓存**（`graph.SessionCache`，`pkg/mailer/graph/cache.go`）：
缓存实例由 service 层持有并注入（`MessageService.graphCache`），协议层不设包级全局
状态；为 nil 时每次现换 token、新建连接（mailprobe 等一次性调用方）。

- token 按 `sha256(client_id + refresh_token)` 分键，缓存里不留 refresh_token 原文，
  凭据轮换后旧键自然失效。只缓存带 `Mail.ReadWrite` 的 token——scope 降级拿到的
  只读 token 若被缓存，后续删除/标已读必然失败，降级账号每次现换。
  `expires_in ≤ 120` 不缓存；缓存时提前 60 秒过期，避免请求飞到一半 token 失效。
- Graph 返回 401 时清掉该 token 的缓存条目，下一次调用现换，不在缓存有效期内
  反复撞同一个坏 token。「刷新 Token」走 `forceFresh` 绕过缓存现换——命中缓存
  等于什么都没验证。
- HTTP 客户端按「代理 URL + 超时」分键复用连接池（keep-alive），不同代理分键、
  出口身份不变。两张表都有上限（token 4096、client 256），超限整体清空，
  代价只是各账号多换一次 token / 重建连接。

### 4.2 API 调用

来源：`03_mail_helpers.py:567-985`

| 操作 | 请求 |
|---|---|
| 列表 | `GET /v1.0/me/mailFolders/{folder}/messages`<br>`$top`, `$skip`（>0 时才带）, `$orderby=receivedDateTime desc`<br>`$select=id,subject,from,toRecipients,receivedDateTime,isRead,hasAttachments,bodyPreview` |
| 详情 | 正文与附件列表用一个 `$batch` 往返取回（见下）：<br>`GET /me/messages/{id}?$select=<列表字段>,ccRecipients,body`<br>`GET /me/messages/{id}/attachments?$select=id,name,contentType,size,isInline` |
| 附件下载 | 先 `$select=id,name,contentType,size,isInline` 取元数据，再 `GET /v1.0/me/messages/{id}/attachments/{attID}/$value` 流式下载原始字节，不再 base64 全量驻内存（IMAP 附件仍随整信解析） |
| 标已读 | `PATCH /v1.0/me/messages/{id}`，body `{"isRead": true}`（经 `$batch`） |
| 删除 `move`（默认） | 先批量标已读，再 `POST /v1.0/me/messages/{id}/move`，body `{"destinationId": "deleteditems"}`；本来就在已删除里的信再删是清空语义，走 `POST .../permanentDelete` |
| 删除 `purge` | `POST /v1.0/me/messages/{id}/permanentDelete`，不经过已删除、不标已读 |

> **删除绝不能用 Graph 的 `DELETE /me/messages/{id}`。**它不是「移入已删除」：
> 跳过 Deleted Items 直接进 Recoverable Items（可恢复项目），在 Outlook 和本应用的
> 已删除里都看不见，用户会以为信被永久清除了。所以两种模式都不用 DELETE——
> `move` 用 `/move` 把信挪进 `deleteditems`（点错还有地方找回，标已读失败不拦移动），
> `purge` 与「在已删除里再删」用 `/permanentDelete` 真删。
> 实现：`pkg/mailer/graph/batch.go` 的 `Delete`。

folder 映射（well-known folder names）：`inbox→inbox`、`junkemail→junkemail`、
`deleteditems→deleteditems`；`all` 不对应真实邮件夹，由上层拆成收件箱+垃圾箱归并，
协议层收到 `all` 直接报错。

批量标已读/删除在 Graph 上没有原生批量接口，Python 是逐条循环。Go 侧走 `$batch`
（`POST /v1.0/$batch`，每批最多 20 个子请求）——批量场景下这是 20 倍的往返差距。
`$batch` 整批失败时回退逐条，但认证失败、封禁、权限不足、取消、限流这几类不回退：
逐条也是一样的结果，直接把错误抛给回退链决定要不要换通道。

详情同样用 `$batch` 把正文与附件列表一个往返取回（串行两请求时打开带附件的信
要付两遍网络延迟）；`$batch` 本身不可用时回退串行，附件列表取不到不拦正文。

### 4.3 限流

Graph 会返回 `429` 并带 `Retry-After`。Python 版没有处理这个。
Go 侧实现（`graph.go` 的 `doJSON` / `retryAfter`）：仅 `429`/`503` 且
`Retry-After` 是非负整数秒时，按其值 sleep 后重试，最多重试 2 次；
**`Retry-After` 超过 30 秒（`maxRetryAfter`）不重试**——Graph 偶尔给出几分钟，
等下去不如让本次调用失败、把账号留给下一轮。没有该头、或它是 HTTP-date
形式时同样不重试，直接按限流/上游故障分类返回。

## 5. IMAP 通道（`pkg/mailer/imapx/`）

### 5.1 鉴权

**OAuth 账号（XOAUTH2）** —— 来源 `outlook_mail_reader.py:157,263`：

```
auth string = "user=" + email + "\x01auth=Bearer " + accessToken + "\x01\x01"
```
go-imap v2 + go-sasl：`sasl.NewXoauth2Client(email, token)`，或自行实现 `sasl.Client`
返回上述字节串（注意是 base64 编码后作为 `AUTHENTICATE XOAUTH2` 的初始响应）。

**密码账号**：`LOGIN` / `AUTHENTICATE PLAIN`。
错误信息要归一化（`normalize_imap_auth_error`）：QQ/163 等返回的是自家提示语，
要翻译成「授权码错误或未开启 IMAP 服务」这类可操作文案。

### 5.2 IMAP ID 扩展（网易系必需）

来源：`03_mail_helpers.py:1630-1673`。163/126 强制要求客户端发送 `ID` 命令，
否则报 `Unsafe Login`。发送内容：

```
ID ("name" "emailbox" "version" "<app version>" "vendor" "emailbox")
```

实现用 go-imap v2 的 `imapclient.Client.ID()`，且只在服务器宣告 ID 能力时发；
失败只记日志不拦鉴权——真正需要 ID 的服务器会在 LOGIN 上报 Unsafe Login，
那条错误更有指向性。

### 5.3 文件夹解析

来源：`03_mail_helpers.py:1674-1789`

```
0. 会话池里有上次解析成功的名字（1 小时缓存）→ 先 SELECT 它，失败清缓存走下面
1. 取 ProviderFolders[provider][folder] 候选列表
2. 逐个尝试 SELECT（候选名原样传给 go-imap，含 modified UTF-7 编码名）
3. 全失败 → LIST "" "*" 拿到全部邮箱名
   → 每个名字做 UTF-7 解码 + 小写归一
   → 用 FolderMatchAliases[folder] 打分排序
   → 按分数从高到低再试 SELECT
4. 仍失败 → 返回 ErrKindFolderUnavailable，附带诊断信息（试过哪些名字、各自的错误）
```

IMAP modified UTF-7 编解码需要自己实现（Go 标准库没有）：
基于 RFC 2152 的变体，`&` 是转义符，`,` 替代 base64 的 `/`，`&-` 表示字面量 `&`。
`03_mail_helpers.py` 的 `decode_imap_utf7` 可直接作为参照与测试用例来源。

### 5.4 UID vs 序列号

来源：README「Outlook/Hotmail OAuth 的 IMAP 回退链路默认按 UID 读取详情和附件」。

- 列表返回的 `Message.IDMode` 必须如实标注（`uid` 或 `sequence`）
- 详情/附件请求必须带回同样的 `id_mode`，服务端据此决定用 `UID FETCH` 还是 `FETCH`
- **混用会取到错误的邮件**——这是 outlookEmail 修过的真实 bug，不要重蹈

Go 侧当前登录后恒按 UID 编号（`uidCapable` 无条件置真，列表 `IDMode` 恒为
`uid`）；取单封时 `numSetFor` 按回传的 `id_mode` 决定 UID 还是序列号，
`id_mode` 不是 `uid` 就按序列号解析。批量标已读/删除按 `id_mode` 分组，
两套编号绝不放进同一个 NumSet。

### 5.5 分页

IMAP 没有原生分页。Python 的做法（`get_emails_imap_with_server:1122-1131`）：
`SEARCH ALL` 拿全部 ID → 按 `total - skip - top : total - skip` 切片 → 反转（新→旧）。

对邮件数很多的邮箱这会拉回巨大的 ID 列表。Go 侧先 `SELECT` 取 `EXISTS` 计数，
直接按序号区间 `FETCH`，不走 `SEARCH ALL`；列表接口也没有按发件人/主题/正文的
筛选参数（见 05 文档 §5），不存在「需要过滤时才 SEARCH」的路径。

抓取项只有元数据：`UID / ENVELOPE / FLAGS / INTERNALDATE / RFC822SIZE /
BODYSTRUCTURE`，不拉正文——**列表页不需要正文全文**，这是批量场景下最大的
带宽优化点。代价是 **IMAP 列表的 `body_preview` 恒为空**（`bufferToMessage`
不填该字段）；只有 Graph 列表带 `bodyPreview`，IMAP 的预览只在详情里由正文生成。
详情与附件才用 `BODY.PEEK[]` 取整封原文，PEEK 保证不意外标已读。

### 5.6 MIME 解析

来源：`03_mail_helpers.py:1456-1558`

- 头部解码：`=?UTF-8?B?...?=` 等编码字（Go: `mime.WordDecoder`，
  需设置 `CharsetReader` 以支持 GBK/GB2312/Big5——**中文邮箱常见**，
  Python 的 `decode_header` 默认能处理，Go 必须显式接 `golang.org/x/text/encoding`）
- 正文提取：优先 `text/html`，回退 `text/plain`；详情的 `body_preview` 由正文生成（HTML 转纯文本截断，纯文本直接取），列表不生成（见 §5.5）
- 附件枚举：`Content-Disposition: attachment` 或有 `filename` 参数的 part
- 附件文件名净化（防路径穿越）：`SanitizeAttachmentFilename`

### 5.7 删除语义（双模式）

删除处置由 `DeleteMode` 决定（用户的「删除偏好」，请求体 `mode` 字段；
空值/非法值回落默认 `move`，见 05 文档 §5）。IMAP 实现在
`pkg/mailer/imapx/ops.go` 的 `Delete`，按邮件夹分组、每组 SELECT 一次：

- **`move`（默认）**：先标 `\Seen`，再把信移入该账号的已删除邮件夹
  （`deletedMailbox` 按候选表 + LIST 别名打分找真实名字，只 LIST 不 SELECT，
  免得 MOVE/COPY 作用到错误的邮箱）。服务器支持 MOVE 扩展就用 `MOVE`；
  不支持则 `COPY`（连同刚标的 `\Seen` 一起复制）后对原件真删，效果等价。
  两处例外走真删：邮件本来就在已删除里（再删一次就是清空，通行语义）；
  服务器上找不到已删除邮件夹（无处可移，退回真删，标已读尽力而为，
  让删除动作不至于整体失败）。
- **`purge`**：跳过移动与标已读，直接真删。
- **真删**（`expungeSelected`）：打 `\Deleted` 后立刻清除——UID 编号且服务器
  支持 UIDPLUS 时用 `UID EXPUNGE`（只清指定的，不顺手清别的客户端刚标的），
  否则 `EXPUNGE`。EXPUNGE 对整个邮箱生效，所以打完本批标记必须立刻执行。

Graph 侧对应语义见 §4.2：`move` = 标已读 + `/move` 到 `deleteditems`
（在已删除里再删走 `permanentDelete`），`purge` = `permanentDelete`。

### 5.8 会话池

已登录的 IMAP 会话跨请求复用（`imapx.SessionPool`，`pkg/mailer/imapx/pool.go`）：
列表慢的主因是每个请求重走 TCP + TLS + LOGIN，经代理、跨地域时是秒级固定开销。
池由 service 层持有并随 Client 注入，不是包级全局变量；未注入池或
`PoolScope` 为空时不复用（没有账号作用域就可能让不同账号共用一条连接）。

- 键 = 账号作用域（`tenantID|accountID`）+ 通道 + 主机:端口 + 出口代理。
  代理必须进键：换代理等于换出口身份，复用旧连接会让 `{mail}` 模板失去意义。
- 默认空闲保留 5 分钟、最多 64 条空闲会话；取最近使用的那条，超 TTL 的关闭。
  用完且无错才放回；出过错的会话状态不明，直接丢弃。复用到的会话已死
  （网络层断裂）时新建一条只重试一次，业务错误不重试。
- 池里还缓存上次解析成功的邮件夹名（1 小时、最多 512 条，见 §5.3 第 0 步）。

## 6. 代理（`pkg/mailer/proxy.go`）

### 6.1 解析优先级

来源：`02_groups_accounts.py:1173-1299`

```
账号自身 proxy_url 非空  → 整组用账号的（主代理 + 它自己的 2 个 fallback，不与分组混搭）
否则                     → 用所属分组的那一条（分组已压平成一层、没有父分组，
                            且分组只有一条代理、没有 fallback 位）
仍为空（或分组取不到）   → 直连
```

解析在 service 层（`MessageService.resolveProxy`）：账号配了就不再查分组；
`mailer.ResolveProxy` 虽保留「分组链」入参，调用方只传当前这一个分组。

### 6.2 `{mail}` 模板

来源：`02_groups_accounts.py:1144-1163`，README「代理与 Resin `{mail}` 模板」

```go
// 把 URL 中字面量 {mail} 替换为：邮箱 @ 前的 local-part，去掉所有非字母数字字符，转小写
// user.name+tag@outlook.com  →  usernametag
// 配置原样入库，编辑回显不展开，只在出站时替换
func ExpandMailPlaceholder(rawURL, email string) string
```

示例：`socks5h://outlook.{mail}:TOKEN@127.0.0.1:2260`

### 6.3 failover 候选

来源：`03_mail_helpers.py:100-141`

```
候选序列 = [primary, fallback1, fallback2]（去空、去重，{mail} 先展开）；
  配了代理绝不追加直连，全部失败直接报错；完全没配代理时才只有 [DIRECT]
逐个尝试；仅网络类错误（连不上/超时/连接中断）才换下一个候选
代理配置非法、代理认证失败（proxy_failed）当场报错，绝不滑到直连——
  用户以为流量走着代理、实际从服务器公网 IP 直连，正是最容易触发风控的情形
认证/业务类错误同样不换代理（换出口不会变好，只会重复提交坏账号）
全部代理候选都因连不上而失败时，归因 proxy_failed 而不是 network
```

### 6.4 Go 实现（相对 Python 的关键改进）

```go
// HTTP：mailer.NewHTTPClient 按代理 URL 构造 Transport（http/https 走 Proxy 字段，
// socks5/socks5h 走 DialContext）；Graph 侧经 SessionCache 按代理复用连接池（§4.1），
// 不同代理身份不串池。
transport := &http.Transport{Proxy: http.ProxyURL(u)}                 // http/https 代理
// 或
dialer, _ := proxy.SOCKS5("tcp", host, auth, proxy.Direct)            // socks5 / socks5h
transport := &http.Transport{DialContext: dialer.(proxy.ContextDialer).DialContext}

// IMAP：直接用 dialer 建 TCP，再 tls.Client 包装，最后交给 imapclient；
// 登录后的会话进会话池跨请求复用（§5.8）。
conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
tlsConn := tls.Client(conn, &tls.Config{ServerName: host}) // ServerName 必须显式设
c := imapclient.New(tlsConn, opts)
```

> **这是本方案相对 outlookEmail 最重要的性能改进。**
> Python 靠 `socks.set_default_proxy()` 全局改 `socket.socket`，并用进程锁保护，
> 导致**所有 IMAP 连接被强制串行**。Go 的每连接 Dialer 没有全局状态，
> 可以在 worker pool 里真正并发拉信，且不同账号可以用不同代理同时出站。

### 6.5 出站地址校验（SSRF）与 CONNECT 隧道

自定义 IMAP 主机与代理地址由租户填写，拨号统一经带校验的 dialer：
`net.Dialer.Control` 在 DNS 解析后、连接前校验实际 IP，回环/私有/链路本地
（含云元数据 `169.254.169.254`）/未指定/组播默认拦截，域名重绑定同样挡住。
直连、连 SOCKS5 代理、HTTP Transport 拨号都走这条路径。
自部署内网代理用 `ALLOW_PRIVATE_OUTBOUND=true` 放行（见 configuration.md）。

IMAP 经 `http`/`https` 代理走 CONNECT 隧道（`connectDialer`，含
Proxy-Authorization 与 407 归类 `proxy_failed`），与 Graph 的 Transport Proxy
同一出口语义；此前 IMAP 只支持 socks5。

### 6.6 日志脱敏

代理 URL 含口令。日志输出前必须打码（`mailer.MaskProxy`）：
`socks5h://outlook.abc:****@127.0.0.1:2260`。

## 7. 账号导入解析（`pkg/mailer/importer.go` 或 service 层）

来源：`02_groups_accounts.py:3649-3800`

```
Outlook OAuth（4 段）：邮箱----密码----A----B
    A/B 中形如 UUID 的那个是 client_id，另一个是 refresh_token
    （is_probable_client_id：8-4-4-4-12 的十六进制形态）
    两者都像/都不像 → 按 account_format 参数指定的顺序，默认 client_id 在前

标准 IMAP（2 段）：邮箱----授权码
    provider 由域名推断，imap_host/port 查 Providers 表

自定义 IMAP（4 段）：邮箱----密码----imap_host----imap_port
    第 3 段不像 UUID 且像域名 → 判定为自定义 IMAP
```

导入接口的返回必须是**逐行结果**，而不是全部成功/全部失败：

```json
{ "total": 5000, "created": 4812, "updated": 100, "skipped": 60, "failed": 28,
  "errors": [{ "line": 137, "email": "x@y.com", "reason": "邮箱已存在于其他分组" }] }
```

`errors` 数组要截断（如最多 200 条）并给出总数，否则响应体会失控。

## 8. 错误分类（`pkg/mailer/errors.go`）

```go
type ErrKind string
const (
    ErrKindAuthFailed        ErrKind = "auth_failed"        // 认证/令牌交换失败，原因见 message
    ErrKindBanned            ErrKind = "banned"             // service abuse mode
    ErrKindAccountUnavailable ErrKind = "account_unavailable" // 令牌有效但邮箱拒绝连接（被锁定/停用），不可回退
    ErrKindConsentRequired   ErrKind = "consent_required"   // scope/权限不足，需重新授权
    ErrKindProxyFailed       ErrKind = "proxy_failed"       // 代理配置/认证或全部候选失败
    ErrKindNetwork           ErrKind = "network"            // 超时、连接重置
    ErrKindRateLimited       ErrKind = "rate_limited"       // 429
    ErrKindFolderUnavailable ErrKind = "folder_unavailable" // SELECT 失败
    ErrKindProviderError     ErrKind = "provider_error"     // 服务商故障或应用配置错误
    ErrKindCanceled          ErrKind = "canceled"           // 调用取消或整体超时
    ErrKindTLSHandshake      ErrKind = "tls_handshake"      // TLS 协商失败（换代理无用，见 IMAP_TLS_LEGACY）
)

type Error struct {
    Kind        ErrKind
    Channel     string   // graph | imap_new | imap_old | imap_gmail | imap
    Message     string   // 面向用户的中文文案
    StatusCode  int
    Detail      string   // 已脱敏，供排障
    Attempts    []Attempt // 各通道/各代理的尝试记录
}
```

`ErrKind` 直接落到 `job_items.error_kind` 与 `mail_refresh_logs.error_kind`，
前端据此做筛选与聚合统计（「本次刷新失败 312 个，其中被封 47 个、认证失败 210 个、代理故障 55 个」）——
这是 outlookEmail 只有自由文本 error_message 时做不到的。

OAuth 错误细分保留现有 `ErrKind`，用明确的中文 `message` 表达处置：
闲置过期、固定期限到期、授权撤销、需要重新登录或额外验证、权限不足、客户端配置错误。
`invalid_grant` 缺少进一步证据时只报当前通道令牌交换失败，不推断过期；429/5xx
优先按限流/上游故障分类。已知的结构化 AADSTS 数字码只做 best-effort 的分类与文案细化，
展示时限于白名单，不回显上游原始描述、凭据或响应。微软明确警告数字码与消息可能变化，
`error_description` 不应成为程序分支契约；因此映射表必须有回归测试并定期复核。
具体依据：[微软错误码](https://learn.microsoft.com/en-us/entra/identity-platform/reference-error-codes)。

代理返回 407、HTTPS CONNECT 报 `Proxy Authentication Required`，以及 SOCKS5 用户名/密码
握手失败均归 `proxy_failed`，并停止该通道的代理候选，避免认证配置错误时滑到直连。

## 9. 测试策略

| 层次 | 方法 |
|---|---|
| 纯函数 | provider 推断、`{mail}` 展开、导入解析、UTF-7 编解码、邮箱候选生成、scope 降级判定 → 普通单测，用 outlookEmail 的常量表做 golden case |
| OAuth IMAP 客户端 | `httptest.Server` 模拟 Microsoft/Gmail token 端点，覆盖 scope、refresh_token 轮换与 XOAUTH2 |
| IMAP 客户端 | 起一个最小 IMAP 服务器桩（或用 `go-imap` 自带的 server 包）覆盖：XOAUTH2、ID、文件夹解析回退、UID/序列号、分页边界 |
| 回退链 | 用可编程的假通道组合，断言：banned 不回退、network 回退、成功后写回 auth_channel |
| 代理 | 起本地 SOCKS5 桩，验证 failover 顺序与"是否值得重试"判定 |
| 端到端 | 手工，用真实账号跑一份 checklist（阶段 2 验收） |

协议层不依赖数据库，全部可以纯单测覆盖 —— 这正是把 `mailer` 独立成包的收益。
