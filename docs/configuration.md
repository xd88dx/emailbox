# 配置

项目通过环境变量配置，示例见根目录 `.env.example`。本文代码块里的值除注明
「默认」外都是**示例占位**（如 `password`、`YOUR_GOOGLE_CLIENT_ID`），
照抄到真实部署等于没配；默认值以 `configs/config.go` 为准。

## 运行模式

```env
APP_ENV=development
```

`production` 下若干安全项会从「启动告警」升级为「启动失败」，目前包括 `ENCRYPTION_KEY`。

**只有逐字等于 `production` 才算生产模式。** 代码不校验 `APP_ENV` 的取值
（`configs.Init` 直接取字符串，`IsProduction()` 只做等值比较），写成
`prod`、`Production` 或任何拼写错误都不会报错，而是**静默按开发模式运行**：
缺 `ENCRYPTION_KEY` 只打一条告警、邮箱凭据明文落库。部署后请确认启动日志
没有那条明文告警。

## 服务监听

```env
SERVER_HOST=0.0.0.0
SERVER_PORT=1323
```

单进程部署，Go 同时伺服 API 与经 `go:embed` 嵌进二进制的前端产物
（构建时落在 `pkg/webui/static/`），运行时不需要单独的静态目录。

## SQLite

```env
DB_DRIVER=sqlite
DB_PATH=app.db
```

文件库开 8 个连接（WAL 模式多读并行，写由 `busy_timeout=5000` 串行等待），
事务以 `BEGIN IMMEDIATE` 开启（DSN `_txlock=immediate`），避免先读后写升级时的
`SQLITE_BUSY_SNAPSHOT`。内存库（`:memory:`）保持单连接。长事务期间其他写最多等
5 秒，批量导入等大事务请保持短小。DSN 的 pragma 由程序拼接，不需要也不能在
`DB_PATH` 里自己带。

## PostgreSQL

```env
DB_DRIVER=postgres
DB_HOST=localhost
DB_PORT=5432
DB_USERNAME=postgres
DB_PASSWORD=password   # 示例占位，换成数据库的实际口令
DB_NAME=emailbox
DB_SSLMODE=disable
```

## Session

```env
SESSION_EXPIRE_HOUR=24
# HTTPS 部署必须设为 true，否则会话 Cookie 可能被明文传输
COOKIE_SECURE=false
```

会话 token 为随机生成，服务端只保存其 SHA-256 哈希，因此不需要额外的签名密钥。
生产环境请通过 HTTPS 提供服务并设置 `COOKIE_SECURE=true`。

### 为什么不需要 CSRF token

会话 Cookie 带 `SameSite=Lax`：浏览器不会在跨站的 `POST/PATCH/DELETE` 上附带它，
而本项目所有写操作都用这三个方法（不用 GET 改状态）。这已经堵住了 CSRF 的入口，
再加一层 token 只增加复杂度。

这个结论依赖两个前提，**破坏其中任何一个都必须重新引入 CSRF token**：

1. 不出现「用 GET 触发写操作」的接口——`SameSite=Lax` 对跨站的顶层 GET 导航是放行的
2. 前端与后端处于同一个可注册域（如 `app.example.com` 与 `api.example.com`）。
   若拆到不同顶级域部署，`Lax` 会连正常请求的 Cookie 也一并挡掉，
   届时改用 `SameSite=None; Secure`，而那时就**必须**配 CSRF token

## CORS

```env
# 允许跨域访问的前端来源，逗号分隔
CORS_ALLOW_ORIGINS=http://localhost:5173,http://localhost:3000
```

来源列表不能为空，也不接受 `*`（会话使用 Cookie 凭证，通配来源不被允许）。
配置非法时服务会在启动阶段报错退出。

## 敏感字段加密

```env
# 32 字节密钥的 base64 或 hex，用 `make gen-key` 生成
ENCRYPTION_KEY=
```

`.env.example` 里带了一个**示例密钥**（解开来是 `example-key-do-not-use-in-prod!!`），
只为让人 `cp .env.example .env` 之后能直接跑起来。它写在仓库里、谁都看得见，
用它等于没加密——任何真实部署都必须 `make gen-key` 换成自己的。

邮箱账号的登录密码、OAuth `refresh_token`、含认证信息的代理地址等在落库前用
AES-256-GCM 加密，密文格式为 `enc:v1:` + base64url(nonce ‖ 密文 ‖ tag)，每条记录使用独立随机 nonce。

- 密钥**独立于会话密钥**：两者生命周期不同，轮换会话密钥不应导致全部邮箱账号无法解密。
- 留空时：开发模式打告警并明文存储（便于本地调试），`APP_ENV=production` 直接启动失败。
- 解密失败会返回明确错误而非空串——静默失败会让批量刷新把上万个账号误判为「令牌无效」。
- 密钥丢失后已存凭据无法恢复；轮换密钥需要先用旧密钥解密再用新密钥加密。

## 注册与平台管理员

```env
# open（任何人可注册）/ closed（仅管理员创建）
REGISTRATION_MODE=open

# 启动时把该用户名对应的用户提升为平台管理员
BOOTSTRAP_ADMIN_USERNAME=admin
# 该用户还不存在时，用这个密码把他建出来（连同个人工作空间、默认分组、配额）
BOOTSTRAP_ADMIN_PASSWORD=admin123..

# 新注册租户默认套餐的 code
DEFAULT_PLAN_CODE=free
```

不采用「第一个注册的人自动成为管理员」——那在开放注册的平台上是明显的抢注漏洞。

两条规则：

- **只填用户名**：用户不存在时什么都不做，等他注册后下次启动生效
- **填了密码**：用户不存在时直接建号并提权（绕过 `REGISTRATION_MODE=closed`，
  这是部署者在自己机器上开门，不是公开注册）。**用户已存在时不会改他的密码**——
  配置文件不该能悄悄接管一个已有账号，也不该在用户改完密码后于下次重启静默改回去

`.env.example` 里的 `admin` / `admin123..` 是为了 `cp .env.example .env` 之后后台直接能进。
它写在仓库里，等于公开凭据：**建号成功后立刻登录改密码，并把 `BOOTSTRAP_ADMIN_PASSWORD`
从环境里删掉**。启动日志里的那条 WARN 就是提醒这件事的。

认用户名而不是邮箱：邮箱是可选字段，按邮箱找的话，一个所有人都没填邮箱的部署
将永远产生不出管理员，后台也就永远进不去。用户名两端的空白会被忽略，
但**大小写敏感**——用户名是原样存的，这里擅自转小写会让用户名带大写字母的人提不了权。

## 反向代理

```env
TRUST_PROXY=false
```

登录和注册接口按客户端 IP 限流。默认只信任 TCP 连接来源；
部署在 Nginx、Traefik、云负载均衡等反向代理后面时**必须**设为 `true`，
否则所有请求的来源 IP 都是代理地址，会被算作同一个客户端——
一个人触发限流就会导致所有用户都无法登录。

## OAuth 重新授权

```env
MICROSOFT_OAUTH_ENABLED=true   # 默认 true（自带参考项目 client ID）
MICROSOFT_OAUTH_CLIENT_ID=9e5f94bc-e8a4-4e73-b8be-63364c29d753
MICROSOFT_OAUTH_TENANT=common
MICROSOFT_OAUTH_REDIRECT_URI=http://localhost:8080
# 机密客户端才填写；公共客户端依靠 PKCE
# MICROSOFT_OAUTH_CLIENT_SECRET=
OAUTH_RETURN_URL=http://localhost:5173/mail/tokens
```

默认 client ID 与 `http://localhost:8080` 沿用参考项目。该回调适合先把功能跑通：授权后
本地页面即使没有监听，复制浏览器地址栏里的完整 URL 到 Token 页也能完成交换；服务端会
重新校验一次性 state，refresh token 不经过浏览器业务接口。

正式部署建议在自己的 Microsoft 应用里注册：

```text
https://YOUR_DOMAIN/api/v1/oauth/callback
```

然后把它原样填入 `MICROSOFT_OAUTH_REDIRECT_URI`，并把 `OAUTH_RETURN_URL` 设成
前端 Token 页的公开地址（旧变量名 `MICROSOFT_OAUTH_RETURN_URL` 仍被兼容读取，
新部署用 `OAUTH_RETURN_URL`）。两边必须与 Microsoft 应用注册值逐字一致。授权申请
`openid profile email offline_access` 与 Graph 的 `Mail.Read`、`Mail.ReadWrite`、
`User.Read`（`pkg/service/oauth_service.go` 拼装、`pkg/mailer/provider.go` 定义），
交换后通过身份端点核对账号主邮箱或已登记别名，
再用 Microsoft Graph 令牌端点验证新 refresh token；收信失败时服务端仍会回退到两条 IMAP OAuth 通道。

### Gmail IMAP OAuth

```env
GOOGLE_OAUTH_ENABLED=false   # 默认 false；启用改 true，且必须同时填 CLIENT_ID，否则启动失败
GOOGLE_OAUTH_CLIENT_ID=YOUR_GOOGLE_CLIENT_ID   # 示例占位
GOOGLE_OAUTH_REDIRECT_URI=http://localhost:8080
# GOOGLE_OAUTH_CLIENT_SECRET=YOUR_GOOGLE_CLIENT_SECRET
OAUTH_RETURN_URL=http://localhost:5173/mail/tokens
```

Google Cloud 中的 OAuth 客户端需要登记与环境一致的回调地址。Emailbox 申请
`openid email profile https://mail.google.com/`（与代码中的 scope 拼装一致），
并使用 `access_type=offline` 保存
refresh token；邮件连接使用 Gmail XOAUTH2。Outlook 取件优先使用 Microsoft Graph，失败后回退到 IMAP OAuth。

## 批量任务

```env
# 每个任务内部的并发数
JOB_WORKERS=8
# 同一任务里两个账号之间的间隔（毫秒），0 表示不等待
JOB_ACCOUNT_DELAY_MS=0
# job_events 的保留天数，由后台协程每 6 小时清理一轮（首轮在启动 6 小时后，
# 不是启动时）；设为 0 或负数则完全不清理
JOB_EVENT_RETENTION_DAYS=7
# 收信检查与批量已读:同一服务商的最大并发、每秒请求数
JOB_PROVIDER_CONCURRENCY=2
JOB_PROVIDER_RATE=2
```

默认值按「5000 个账号、单账号约 1.5 秒」估算：8 并发约 16 分钟跑完。
**调大并发时要同时调大 `JOB_ACCOUNT_DELAY_MS`**——批量刷新是最容易触发服务商风控的操作，
而风控的代价是用户的账号被封，比慢几分钟严重得多。

## 界面默认值

```env
# 邮箱页自动收信检查的默认间隔(分钟),0 关闭;开启时最小 5、最大 1440
AUTO_REFRESH_MIN=0
```

这是**部署默认值,不是强制策略**:用户在邮箱页右上角可以自行开关并选择
5/10/15/30/60 分钟,选择存进用户资料,换设备后仍然生效;用户显式设置过之后,
再改这里不会覆盖他。自动检查走的是不扣取件额度的收信检查任务,但会真实访问上游,
账号多时要相应调大 `JOB_PROVIDER_CONCURRENCY` / `JOB_ACCOUNT_DELAY_MS` 或间隔。

## 出站地址校验与代理

```env
# 允许连接内网代理/IMAP（默认拦截内网与云元数据地址防 SSRF；代理在局域网时才开）
ALLOW_PRIVATE_OUTBOUND=false
```

自定义 IMAP 主机与代理地址由租户填写。拨号时在 DNS 解析后校验实际 IP，
回环、私有、链路本地（含云元数据 `169.254.169.254`）、未指定与组播地址默认拦截，
域名解析到内网也挡得住。自部署且代理或 IMAP 就在内网时设
`ALLOW_PRIVATE_OUTBOUND=true` 放行。

代理语义：**配了代理就只走代理**，全部候选失败直接报错，绝不直连兜底
（静默直连会泄漏服务器真实 IP）；没配代理才直连。IMAP 与 Graph 都支持
`socks5`/`socks5h` 与 `http`/`https` 代理，IMAP 经 HTTP 代理走 CONNECT 隧道。

## IMAP TLS 兼容

```env
# 打开后 TLS1.2 套件 = 默认 ECDHE + 静态 RSA
IMAP_TLS_LEGACY=false
```

部分服务商的 IMAP 只接受静态 RSA 或 DHE。静态 RSA 从 Go 1.22 起默认禁用,
Go 1.27 又移除了 `tlsrsakex` 兼容开关(但实现仍在,显式配置套件即可启用),
因此这类服务器在默认配置下会握手失败,报 `tls_handshake`。打开本开关后,
TLS1.2 的套件列表会额外包含 `TLS_RSA_WITH_*` 四条,同时保留默认的 ECDHE 套件。

实测新浪邮箱 `993` 在 `TLS1.2 + AES128-GCM-SHA256`(静态 RSA)下可正常建连。

注意:**Go 标准库没有 FFDHE 实现**,只支持 DHE 的服务器无法通过本开关解决,
需要换 TLS 实现(如 OpenSSL 绑定),属于当前版本不支持的范围。

## 正文翻译

邮件详情页的「翻译成中文」是显式动作,只对登录用户开放(API Key 一律 403)。
两个引擎同时发起:传统引擎的结果先到先显示,大模型结果返回后替换它;
大模型失败时保留传统引擎的译文。两者都没有配置时功能对用户隐藏。

```bash
# 首选:OpenAI 兼容端点。三项必须同时配置,只配一半会启动失败;全不配则不用大模型。
# 下面 URL 与模型名是示例,按你的端点改。
LLM_BASEURL=https://api.openai.com/v1
LLM_APIKEY=
LLM_MODEL=gpt-4o-mini
# 单次翻译请求超时,默认 20 秒
LLM_TIMEOUT_SECONDS=20

# 兜底:libretranslate 或 deepl,二选一。
TRANSLATE_FALLBACK_PROVIDER=libretranslate
# 自建:LibreTranslate,数据不出你的服务器
TRANSLATE_FALLBACK_URL=http://libretranslate:5000
# DeepL Free 用 https://api-free.deepl.com。
# 多个 key 用英文逗号分隔,按请求轮询;某个 key 额度用尽时自动换下一个。
TRANSLATE_FALLBACK_APIKEY=key1:fx,key2:fx
```

- 未配置 `LLM_*` 时直接使用兜底;两者都未配置时详情页不显示翻译按钮。
- `LLM_BASEURL` 要写到版本前缀(如 `https://api.openai.com/v1`):程序只在后面追加
  `/chat/completions`。中转网关漏掉 `/v1` 常回一个 200 的 HTML 首页,表现为「响应无法解析」。
- 两个引擎同时调用:传统引擎先返回就先显示,界面上标注「大模型翻译中...」;
  大模型结果到达后替换。大模型报错或超时后熔断 60 秒,期间只显示传统引擎的译文。
  切换邮件或关闭详情会取消两个引擎的调用。
- `LLM_TIMEOUT_SECONDS` 只限制大模型这一次调用。配了传统引擎时首个译文不受它影响,
  免费中转慢可以调到 60 秒,让替换有机会完成;只配大模型时调大意味着用户空等更久。
- DeepL 可以配多个 key(英文逗号分隔),按请求轮询摊平额度;遇到 401/403/429/456
  会在同一次调用里换下一个 key。LibreTranslate 只支持一个 key,配多个会启动失败。
- DeepL 免费版(Developer 计划)的 100 万字符是**一次性总额,用完不会重置**,
  `GET /v2/usage` 可以查已用量。长期使用请自建 LibreTranslate、升级付费计划,
  或配置多个免费账号的 key 轮询。
- 正文按段落分块(每块 4000 字符、最多 3 块并发);超过 3.2 万字符只翻译前段并在界面上提示。
- 译文在内存里缓存 10 分钟。每次点击仍计一次套餐的 `daily_translate` 配额。
- 正文会发送到配置的翻译服务;自建 LibreTranslate 时数据不离开服务器。
- HTML 正文先转成纯文本再翻译,译文单独展示;原文的净化与 sandbox 渲染链路不变。

## Waffo 订阅支付

Waffo 由 Go 服务端通过 HTTP API 直连，数据模型、路由与事件状态机见
[09-billing.md](plan/09-billing.md)。只需要三个变量，生产再加一个：

```env
WAFFO_MERCHANT_ID=MER_xxx
WAFFO_STORE_ID=STO_xxx
WAFFO_PRIVATE_KEY=MIIEv...        # 一行 Base64；或用双引号括起的多行 PEM
WAFFO_ENV=prod                    # 默认 test
```

- **三项要么都不填，要么都填。** 都不填时支付不可用、服务照常启动；只填一部分或私钥解析不了，
  启动直接失败并指出是哪一项——而不是等管理员在后台看见「缺少配置」再去猜。
- **支付开关在后台**「套餐」页，不在环境变量里。打开前后台会列出还缺什么。
- **Webhook 公钥不用配**：它是 Waffo 平台级的，测试与生产各一把，已内置（与官方 SDK 相同）。
  Waffo 轮换公钥时用 `WAFFO_WEBHOOK_TEST_PUBLIC_KEY` / `WAFFO_WEBHOOK_PROD_PUBLIC_KEY` 覆盖。
- **付款回跳地址不用配**：按用户访问的域名推导为 `https://<域名>/settings/usage?billing=success`。
  只有 https 才会带上——Waffo 创建会话时接受非 https 的值，却会在买家付款那一步拒绝。
  本地 http 开发时不带，买家付完停在 Waffo 自己的成功页。需要固定地址时用 `WAFFO_SUCCESS_URL`（必须 https）。
- 其余可选项：`WAFFO_API_BASE_URL`（默认 `https://api.waffo.ai`）。旧变量名 `WAFFO_PRIVATE_KEY_BASE64`
  仍然认，`WAFFO_ENABLED` 已废弃（写了也不起作用）。
- 在 Waffo Dashboard 把 Webhook 地址设为 `https://<域名>/api/v1/webhooks/waffo`。
  没有 Webhook 时首次订阅仍能生效（用量页打开时会向 Waffo 对账），但续费、取消、逾期这些后续事件
  只能靠 Webhook 送达。本地开发要测它们，需要用 https 隧道把这个路径暴露出去。

### `.env` 里的多行值

`.env` 解析失败时服务直接启动失败并指出行号。最常见的原因是多行 PEM 没加引号：
`godotenv` 遇到这种写法会**整份文件一行都不加载**。曾经的处理是记一句「未找到 .env」继续启动，
结果数据库、密钥、支付配置全部静默退回默认值。多行值请用双引号整体括起来，或改写成一行。
