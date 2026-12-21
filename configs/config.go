package configs

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"

	"emailbox/pkg/crypto"
	"emailbox/pkg/model"

	"github.com/joho/godotenv"
)

// AppEnvProduction 是生产模式的取值。若干安全项在该模式下从「警告」升级为「启动失败」。
const AppEnvProduction = "production"

// 注册模式取值。
const (
	RegistrationOpen   = "open"   // 任何人可注册
	RegistrationClosed = "closed" // 只能由管理员在后台创建用户
)

type Config struct {
	AppEnv    string            `json:"app_env"`
	Server    ServerConfig      `json:"server"`
	Database  DatabaseConfig    `json:"database"`
	Session   SessionConfig     `json:"session"`
	Crypto    CryptoConfig      `json:"crypto"`
	SaaS      SaaSConfig        `json:"saas"`
	Job       JobConfig         `json:"job"`
	Mailer    MailerConfig      `json:"mailer"`
	OAuth     OAuthConfig       `json:"oauth"`
	Waffo     WaffoConfig       `json:"waffo"`
	Translate TranslationConfig `json:"translate"`
	UI        UIConfig          `json:"ui"`
}
type ServerConfig struct {
	Port        string   `json:"port"`
	Host        string   `json:"host"`
	CORSOrigins []string `json:"cors_origins"`
	TrustProxy  bool     `json:"trust_proxy"`
}
type DatabaseConfig struct {
	Driver   string `json:"driver"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	DBName   string `json:"dbname"`
	SSLMode  string `json:"sslmode"`
	Path     string `json:"path"`
}
type SessionConfig struct {
	ExpireHour   int  `json:"expire_hour"`
	CookieSecure bool `json:"cookie_secure"`
}

// UIConfig 是面向界面的部署默认值,不是强制策略:用户可以在右上角覆盖。
type UIConfig struct {
	// AutoRefreshMinutes 是收信检查自动刷新的部署默认间隔,0 表示默认关闭。
	// 开启时最小 5 分钟:一次检查会打全部账号的上游,间隔太短等于持续轮询。
	AutoRefreshMinutes int `json:"auto_refresh_minutes"`
}

// 翻译兜底引擎的协议名。两者都是显式配置,不存在「没配也能用」的默认端点。
const (
	TranslateProviderLibre = "libretranslate"
	TranslateProviderDeepL = "deepl"
)

// TranslationConfig 是正文翻译的配置。
//
// LLM 是首选,传统引擎是兜底;两者都没有时功能对用户隐藏。任何一项配了一半
// 都按配置非法处理——那几乎总是漏写或拼错变量名,静默关掉功能会让部署方
// 以为翻译没生效是模型的问题。
type TranslationConfig struct {
	LLMBaseURL string `json:"llm_baseurl"`
	LLMAPIKey  string `json:"-"`
	LLMModel   string `json:"llm_model"`
	// LLMTimeoutSeconds 只约束翻译请求,不能沿用邮件接口的 120 秒:
	// 模型不可达时,用户不该为一次点击等两分钟。
	LLMTimeoutSeconds int `json:"llm_timeout_seconds"`

	FallbackProvider string `json:"fallback_provider"`
	FallbackURL      string `json:"fallback_url"`
	// FallbackAPIKeys 是逗号分隔的多把 key(DeepL 支持轮询),
	// 单 key 的配置写法不变。
	FallbackAPIKeys []string `json:"-"`
}

func (c TranslationConfig) LLMEnabled() bool { return c.LLMBaseURL != "" }

// Enabled 表示至少有一种引擎可用。前端据此决定是否显示翻译按钮。
func (c TranslationConfig) Enabled() bool {
	return c.LLMEnabled() || c.FallbackProvider != ""
}

// CryptoConfig 是敏感字段加密的配置。密钥独立于会话密钥，
// 因为两者生命周期不同：轮换会话密钥不应导致全部邮箱账号无法解密。
type CryptoConfig struct {
	Key string `json:"-"` // ENCRYPTION_KEY，32 字节密钥的 base64 或 hex
}

// SaaSConfig 是开放注册与平台管理员相关的配置。
type SaaSConfig struct {
	RegistrationMode string `json:"registration_mode"`
	// 认用户名而不是邮箱：邮箱自 000008 起可以不填，按邮箱找的话，
	// 一个所有人都没填邮箱的部署将永远产生不出管理员。
	BootstrapAdminUsername string `json:"bootstrap_admin_username"`
	// BootstrapAdminPassword 只在该用户尚不存在时用来把他建出来；
	// 用户已存在时不会改他的密码——配置文件不该能悄悄接管一个已有账号。
	BootstrapAdminPassword string `json:"-"`
	DefaultPlanCode        string `json:"default_plan_code"`
}

// JobConfig 是批量任务的调度参数。
//
// 默认值按「5000 个账号、单账号约 1.5 秒」估：8 并发约 16 分钟。
// 调大并发要同时考虑服务商风控——把 AccountDelay 一起调大更稳妥。
type JobConfig struct {
	Workers        int `json:"workers"`
	AccountDelayMS int `json:"account_delay_ms"`
	// EventRetentionDays 控制 job_events 的保留天数。事件量与账号数成正比，
	// 不清理会一直涨；断线重连只需要最近的那些。
	EventRetentionDays int `json:"event_retention_days"`
	// ProviderConcurrency 与 ProviderRatePerSec 是收信检查/批量已读的
	// 「按服务商」限流:同一服务商最多 N 个并发、每秒 N 次请求,
	// 不同服务商互不阻塞。默认 2/2,遇到风控先调小这两个值。
	ProviderConcurrency int `json:"provider_concurrency"`
	ProviderRatePerSec  int `json:"provider_rate_per_sec"`
}

// MailerConfig 是协议层的兼容性开关。
type MailerConfig struct {
	// TLSLegacy 打开 TLS1.2 的静态 RSA 套件。Go 1.22 起这些套件默认禁用,
	// Go 1.27 连 tlsrsakex 兼容开关都移除了;而只支持旧套件的服务商
	// (实测新浪 993)不改这里就永远握手失败。
	//
	// 注意:Go 标准库没有 FFDHE 实现,只支持 DHE 的服务器无法靠这个开关解决。
	TLSLegacy bool `json:"tls_legacy"`
}

// OAuthProviderConfig 是一个服务商的 OAuth 应用配置。ClientSecret 只用于机密客户端；
// 公共客户端依靠 PKCE。
type OAuthProviderConfig struct {
	Enabled      bool   `json:"enabled"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"-"`
	Tenant       string `json:"tenant"`
	RedirectURI  string `json:"redirect_uri"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	IdentityURL  string `json:"identity_url"`
}

// OAuthConfig 同时承载 Microsoft IMAP OAuth 与 Gmail IMAP OAuth。
type OAuthConfig struct {
	Microsoft OAuthProviderConfig `json:"microsoft"`
	Google    OAuthProviderConfig `json:"google"`
	ReturnURL string              `json:"return_url"`
}

// WaffoConfig 是服务端直连 Waffo Pancake 的运行时配置。
// 私钥与 Webhook 公钥永远不进入 JSON、日志或数据库。
//
// 必填的只有 WAFFO_MERCHANT_ID / WAFFO_STORE_ID / WAFFO_PRIVATE_KEY 三项（生产再加 WAFFO_ENV=prod）。
// 三项都不配时支付不可用、服务照常启动；配了就必须配全且能解析。
// Webhook 公钥是 Waffo 平台级的，已内置，两个 *_PUBLIC_KEY 只在 Waffo 轮换公钥时用来覆盖。
type WaffoConfig struct {
	Environment    string `json:"environment"`
	APIBaseURL     string `json:"api_base_url"`
	MerchantID     string `json:"merchant_id"`
	StoreID        string `json:"store_id"`
	PrivateKey     string `json:"-"`
	WebhookTestKey string `json:"-"`
	WebhookProdKey string `json:"-"`
	SuccessURL     string `json:"success_url"`
}

var AppConfig *Config

// IsProduction 表示当前是否运行在生产模式。
func (c *Config) IsProduction() bool { return c.AppEnv == AppEnvProduction }

func Init() error {
	if err := loadDotEnv(".env"); err != nil {
		return err
	}
	if env := getEnv("APP_ENV", "development"); env != "development" && env != AppEnvProduction {
		// 写成 prod 之类拼写时静默当开发模式会让凭据明文落库，必须启动失败。
		return fmt.Errorf("APP_ENV 只接受 development 或 production，当前为 %q", env)
	}
	origins, err := parseOrigins(getEnv("CORS_ALLOW_ORIGINS", "http://localhost:5173,http://localhost:3000"))
	if err != nil {
		return err
	}
	cookieSecure, err := getEnvBool("COOKIE_SECURE", false)
	if err != nil {
		return err
	}
	trustProxy, err := getEnvBool("TRUST_PROXY", false)
	if err != nil {
		return err
	}
	microsoftOAuthEnabled, err := getEnvBool("MICROSOFT_OAUTH_ENABLED", true)
	if err != nil {
		return err
	}
	googleOAuthEnabled, err := getEnvBool("GOOGLE_OAUTH_ENABLED", false)
	if err != nil {
		return err
	}
	tlsLegacy, err := getEnvBool("IMAP_TLS_LEGACY", false)
	if err != nil {
		return err
	}
	translateCfg := TranslationConfig{
		LLMBaseURL:        strings.TrimRight(strings.TrimSpace(getEnv("LLM_BASEURL", "")), "/"),
		LLMAPIKey:         strings.TrimSpace(getEnv("LLM_APIKEY", "")),
		LLMModel:          strings.TrimSpace(getEnv("LLM_MODEL", "")),
		LLMTimeoutSeconds: getEnvInt("LLM_TIMEOUT_SECONDS", 20),
		FallbackProvider:  strings.ToLower(strings.TrimSpace(getEnv("TRANSLATE_FALLBACK_PROVIDER", ""))),
		FallbackURL:       strings.TrimRight(strings.TrimSpace(getEnv("TRANSLATE_FALLBACK_URL", "")), "/"),
		FallbackAPIKeys:   splitAPIKeys(getEnv("TRANSLATE_FALLBACK_APIKEY", "")),
	}
	returnURL := strings.TrimSpace(getEnv("OAUTH_RETURN_URL", ""))
	if returnURL == "" {
		// 兼容旧配置名，避免升级后已完成授权的部署丢失回跳地址。
		returnURL = strings.TrimSpace(getEnv("MICROSOFT_OAUTH_RETURN_URL", "http://localhost:5173/mail/tokens"))
	}
	uiCfg := UIConfig{AutoRefreshMinutes: getEnvInt("AUTO_REFRESH_MIN", 0)}
	AppConfig = &Config{AppEnv: getEnv("APP_ENV", "development"), Server: ServerConfig{Port: getEnv("SERVER_PORT", "1323"), Host: getEnv("SERVER_HOST", "0.0.0.0"), CORSOrigins: origins, TrustProxy: trustProxy}, Database: DatabaseConfig{Driver: getEnv("DB_DRIVER", "sqlite"), Host: getEnv("DB_HOST", "localhost"), Port: getEnv("DB_PORT", "5432"), Username: getEnv("DB_USERNAME", "postgres"), Password: getEnv("DB_PASSWORD", ""), DBName: getEnv("DB_NAME", "emailbox"), SSLMode: getEnv("DB_SSLMODE", "disable"), Path: getEnv("DB_PATH", "app.db")}, Session: SessionConfig{ExpireHour: getEnvInt("SESSION_EXPIRE_HOUR", 24), CookieSecure: cookieSecure}, Crypto: CryptoConfig{Key: getEnv("ENCRYPTION_KEY", "")}, SaaS: SaaSConfig{RegistrationMode: getEnv("REGISTRATION_MODE", RegistrationOpen), BootstrapAdminUsername: strings.TrimSpace(getEnv("BOOTSTRAP_ADMIN_USERNAME", "")), BootstrapAdminPassword: getEnv("BOOTSTRAP_ADMIN_PASSWORD", ""), DefaultPlanCode: getEnv("DEFAULT_PLAN_CODE", "free")}, Job: JobConfig{Workers: getEnvInt("JOB_WORKERS", 8), AccountDelayMS: getEnvInt("JOB_ACCOUNT_DELAY_MS", 0), EventRetentionDays: getEnvInt("JOB_EVENT_RETENTION_DAYS", 7), ProviderConcurrency: getEnvInt("JOB_PROVIDER_CONCURRENCY", 2), ProviderRatePerSec: getEnvInt("JOB_PROVIDER_RATE", 2)}, Mailer: MailerConfig{TLSLegacy: tlsLegacy}, OAuth: OAuthConfig{
		Microsoft: OAuthProviderConfig{Enabled: microsoftOAuthEnabled, ClientID: strings.TrimSpace(getEnv("MICROSOFT_OAUTH_CLIENT_ID", "9e5f94bc-e8a4-4e73-b8be-63364c29d753")), ClientSecret: getEnv("MICROSOFT_OAUTH_CLIENT_SECRET", ""), Tenant: strings.TrimSpace(getEnv("MICROSOFT_OAUTH_TENANT", "common")), RedirectURI: strings.TrimSpace(getEnv("MICROSOFT_OAUTH_REDIRECT_URI", "http://localhost:8080"))},
		Google:    OAuthProviderConfig{Enabled: googleOAuthEnabled, ClientID: strings.TrimSpace(getEnv("GOOGLE_OAUTH_CLIENT_ID", "")), ClientSecret: getEnv("GOOGLE_OAUTH_CLIENT_SECRET", ""), RedirectURI: strings.TrimSpace(getEnv("GOOGLE_OAUTH_REDIRECT_URI", "http://localhost:8080"))},
		ReturnURL: returnURL,
	}, Waffo: WaffoConfig{
		Environment:    strings.TrimSpace(getEnv("WAFFO_ENV", "test")),
		APIBaseURL:     strings.TrimRight(strings.TrimSpace(getEnv("WAFFO_API_BASE_URL", "https://api.waffo.ai")), "/"),
		MerchantID:     strings.TrimSpace(getEnv("WAFFO_MERCHANT_ID", "")),
		StoreID:        strings.TrimSpace(getEnv("WAFFO_STORE_ID", "")),
		PrivateKey:     getEnv("WAFFO_PRIVATE_KEY", getEnv("WAFFO_PRIVATE_KEY_BASE64", "")),
		WebhookTestKey: getEnv("WAFFO_WEBHOOK_TEST_PUBLIC_KEY", ""),
		WebhookProdKey: getEnv("WAFFO_WEBHOOK_PROD_PUBLIC_KEY", ""),
		// 留空时按请求域名推导，见 BillingService.successURLFor。
		SuccessURL: strings.TrimSpace(getEnv("WAFFO_SUCCESS_URL", "")),
	}, Translate: translateCfg, UI: uiCfg}
	if AppConfig.Database.Driver != "sqlite" && AppConfig.Database.Driver != "postgres" && AppConfig.Database.Driver != "postgresql" {
		return fmt.Errorf("DB_DRIVER 仅支持 sqlite 或 postgres")
	}
	switch AppConfig.SaaS.RegistrationMode {
	case RegistrationOpen, RegistrationClosed:
	default:
		return fmt.Errorf("REGISTRATION_MODE 仅支持 %s / %s", RegistrationOpen, RegistrationClosed)
	}
	if err := validateOAuth(AppConfig); err != nil {
		return err
	}
	if err := validateWaffo(AppConfig); err != nil {
		return err
	}
	if err := validateTranslation(AppConfig); err != nil {
		return err
	}
	if err := validateUI(AppConfig); err != nil {
		return err
	}
	return validateCrypto(AppConfig)
}

// validateUI 校验界面默认值。0 是「默认关闭」,其余必须是服务层允许的区间。
// 静默夹到 5 会让部署方以为写下的 2 分钟生效了,实际跑的是另一个值。
func validateUI(c *Config) error {
	m := c.UI.AutoRefreshMinutes
	if m == 0 {
		return nil
	}
	if m < model.MinAutoRefreshMinutes || m > model.MaxAutoRefreshMinutes {
		return fmt.Errorf("AUTO_REFRESH_MIN 只支持 0(关闭)或 %d~%d 分钟",
			model.MinAutoRefreshMinutes, model.MaxAutoRefreshMinutes)
	}
	return nil
}

// validateWaffo 校验支付配置。
//
// 环境不论是否配置凭据都要合法：它决定 Webhook 只接受哪个环境的事件。
// 凭据「配了一半」一律报错：那几乎总是漏写或拼错变量名，放它启动的话，
// 管理员要到后台看见「缺少配置」才发现，而排查方向完全不指向这里。
func validateWaffo(c *Config) error {
	if c.Waffo.Environment != "test" && c.Waffo.Environment != "prod" {
		return fmt.Errorf("WAFFO_ENV 仅支持 test 或 prod")
	}
	set := map[string]bool{
		"WAFFO_MERCHANT_ID": c.Waffo.MerchantID != "",
		"WAFFO_STORE_ID":    c.Waffo.StoreID != "",
		"WAFFO_PRIVATE_KEY": strings.TrimSpace(c.Waffo.PrivateKey) != "",
	}
	var missing []string
	for _, name := range []string{"WAFFO_MERCHANT_ID", "WAFFO_STORE_ID", "WAFFO_PRIVATE_KEY"} {
		if !set[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 && len(missing) < len(set) {
		return fmt.Errorf("waffo 配置不完整，缺少 %s（三项要么都配，要么都不配）", strings.Join(missing, "、"))
	}
	return nil
}

// loadDotEnv 加载 .env。文件不存在是正常情况（容器里通常直接注入环境变量）；
// 文件存在却解析失败必须报错退出——godotenv 解析失败时一行都不加载，
// 继续启动等于让整份配置静默退回默认值：数据库、密钥、支付全都不是你写的那个。
//
// 报错只给行号，不转述 godotenv 的错误：它会把出错位置之后的原文（常常是密钥）整段带出来。
func loadDotEnv(path string) error {
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		slog.Info("未找到 .env，使用环境变量或默认值")
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	values, err := godotenv.UnmarshalBytes(content)
	if err != nil {
		if line := suspiciousDotEnvLine(string(content)); line > 0 {
			return fmt.Errorf("%s 第 %d 行无法解析：多行的值（如 PEM 密钥）必须用双引号整体括起来，或改写成一行", path, line)
		}
		return fmt.Errorf("%s 格式有误，无法解析", path)
	}
	// 与 godotenv.Load 一致：已经存在的环境变量优先，.env 不覆盖它们。
	for key, value := range values {
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

// suspiciousDotEnvLine 找出第一行既不是注释、空行、KEY=VALUE，也不在引号括起的多行值里的行。
// 最常见的就是没加引号的多行 PEM 的第二行。
func suspiciousDotEnvLine(content string) int {
	inQuote := byte(0)
	for i, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if inQuote != 0 {
			if strings.Count(trimmed, string(inQuote))%2 == 1 {
				inQuote = 0
			}
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(trimmed, "export "), "=")
		if !ok || strings.ContainsAny(strings.TrimSpace(key), " \t") {
			return i + 1
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '"' || value[0] == '\'') && strings.Count(value, string(value[0]))%2 == 1 {
			inQuote = value[0]
		}
	}
	return 0
}

func validateOAuth(c *Config) error {
	if !c.OAuth.Microsoft.Enabled && !c.OAuth.Google.Enabled {
		return nil
	}
	if c.OAuth.Microsoft.Enabled && (c.OAuth.Microsoft.ClientID == "" || c.OAuth.Microsoft.Tenant == "") {
		return fmt.Errorf("微软 OAuth 已启用，但 client_id 或 tenant 为空")
	}
	if c.OAuth.Google.Enabled && c.OAuth.Google.ClientID == "" {
		return fmt.Errorf("google OAuth 已启用，但 client_id 为空")
	}
	urls := map[string]string{"OAUTH_RETURN_URL": c.OAuth.ReturnURL}
	if c.OAuth.Microsoft.Enabled {
		urls["MICROSOFT_OAUTH_REDIRECT_URI"] = c.OAuth.Microsoft.RedirectURI
	}
	if c.OAuth.Google.Enabled {
		urls["GOOGLE_OAUTH_REDIRECT_URI"] = c.OAuth.Google.RedirectURI
	}
	for name, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("%s 含非法 URL %q", name, raw)
		}
	}
	return nil
}

// validateTranslation 校验翻译配置。
//
// 一项都不配是合法状态(功能关闭);只配一半几乎总是漏写或拼错变量名,
// 必须报错——否则部署方会以为是模型或网络的问题。
func validateTranslation(c *Config) error {
	t := c.Translate
	if t.LLMBaseURL != "" || t.LLMAPIKey != "" || t.LLMModel != "" {
		missing := make([]string, 0, 3)
		if t.LLMBaseURL == "" {
			missing = append(missing, "LLM_BASEURL")
		}
		if t.LLMAPIKey == "" {
			missing = append(missing, "LLM_APIKEY")
		}
		if t.LLMModel == "" {
			missing = append(missing, "LLM_MODEL")
		}
		if len(missing) > 0 {
			return fmt.Errorf("LLM 翻译配置不完整:缺少 %s", strings.Join(missing, ", "))
		}
		if err := validateHTTPURL("LLM_BASEURL", t.LLMBaseURL); err != nil {
			return err
		}
		if t.LLMTimeoutSeconds <= 0 {
			return fmt.Errorf("LLM_TIMEOUT_SECONDS 必须大于 0")
		}
	}

	switch t.FallbackProvider {
	case "":
		if t.FallbackURL != "" || len(t.FallbackAPIKeys) > 0 {
			return fmt.Errorf("配置了 TRANSLATE_FALLBACK_URL/TRANSLATE_FALLBACK_APIKEY 但没指定 TRANSLATE_FALLBACK_PROVIDER")
		}
	case TranslateProviderLibre, TranslateProviderDeepL:
		if t.FallbackURL == "" {
			return fmt.Errorf("TRANSLATE_FALLBACK_PROVIDER=%s 时必须配置 TRANSLATE_FALLBACK_URL", t.FallbackProvider)
		}
		if err := validateHTTPURL("TRANSLATE_FALLBACK_URL", t.FallbackURL); err != nil {
			return err
		}
		if t.FallbackProvider == TranslateProviderDeepL && len(t.FallbackAPIKeys) == 0 {
			return fmt.Errorf("DeepL 兜底必须配置 TRANSLATE_FALLBACK_APIKEY")
		}
		if t.FallbackProvider == TranslateProviderLibre && len(t.FallbackAPIKeys) > 1 {
			return fmt.Errorf("LibreTranslate 只支持一个 API Key,多 key 轮询仅 DeepL 可用")
		}
	default:
		return fmt.Errorf("TRANSLATE_FALLBACK_PROVIDER 仅支持 %s / %s",
			TranslateProviderLibre, TranslateProviderDeepL)
	}
	return nil
}

// splitAPIKeys 解析逗号分隔的 key 列表,顺带去掉空项。
func splitAPIKeys(raw string) []string {
	parts := strings.Split(raw, ",")
	keys := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keys = append(keys, p)
		}
	}
	return keys
}

func validateHTTPURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%s 含非法 URL %q", name, raw)
	}
	return nil
}

// validateCrypto 校验加密密钥。生产模式缺少密钥直接启动失败——
// 邮箱凭据以明文落库的风险远高于一次启动失败。
func validateCrypto(c *Config) error {
	if c.Crypto.Key == "" {
		if c.IsProduction() {
			return fmt.Errorf("生产模式必须配置 ENCRYPTION_KEY（32 字节密钥的 base64 或 hex）")
		}
		slog.Warn("未配置 ENCRYPTION_KEY，邮箱凭据将以明文存储，仅限本地开发")
		return nil
	}
	if _, err := crypto.ParseKey(c.Crypto.Key); err != nil {
		return fmt.Errorf("ENCRYPTION_KEY 非法: %w", err)
	}
	return nil
}

// NewCipher 按配置构造敏感字段加解密器。未配置密钥时（仅开发模式可达）返回明文实现。
func (c *Config) NewCipher() (crypto.Cipher, error) {
	if c.Crypto.Key == "" {
		return crypto.NewPlaintext(), nil
	}
	return crypto.New(c.Crypto.Key)
}

// parseOrigins 解析逗号分隔的来源列表。这里必须自己校验并返回错误，
// 因为 echo 的 CORS 中间件遇到非法来源会直接 panic，而不是报配置错误。
func parseOrigins(raw string) ([]string, error) {
	items := strings.Split(raw, ",")
	origins := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if item == "*" {
			return nil, fmt.Errorf("CORS_ALLOW_ORIGINS 不能为 *，会话使用 Cookie 凭证，通配来源不被允许")
		}
		u, err := url.Parse(item)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("CORS_ALLOW_ORIGINS 含非法来源 %q，需形如 https://example.com", item)
		}
		origins = append(origins, item)
	}
	if len(origins) == 0 {
		return nil, fmt.Errorf("CORS_ALLOW_ORIGINS 不能为空")
	}
	return origins, nil
}
func getEnv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func getEnvInt(k string, d int) int {
	raw := os.Getenv(k)
	if raw == "" {
		return d
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		slog.Warn("环境变量不是合法整数，使用默认值", "key", k, "value", raw, "default", d)
		return d
	}
	return v
}

// getEnvBool 严格解析布尔值：安全开关一旦拼写错误就静默失败，比启动失败更危险。
func getEnvBool(k string, d bool) (bool, error) {
	raw := os.Getenv(k)
	if raw == "" {
		return d, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("环境变量 %s=%q 不是合法布尔值（true/false/1/0）", k, raw)
	}
	return v, nil
}

// sqliteDSN 拼接 SQLite DSN。加了 file: 前缀后整串会按 URI 解析，
// 路径里未转义的 ? 和 # 会截断文件名，并把 pragma 一起丢掉。
func sqliteDSN(path string) string {
	// journal_mode(WAL) + synchronous(NORMAL)：默认的 rollback journal
	// 每次写事务都要 fsync 并阻塞读，批量任务逐账号写回时尤其明显，
	// 界面上的列表请求只能在单连接后面排队。WAL 下写不阻塞读，
	// NORMAL 只在 checkpoint 时 fsync——断电可能丢最后几个事务，
	// 但不会损坏库；托管凭据的权威副本在上游邮箱服务商那边，
	// 这个取舍对本项目成立。cache_size 负数是 KiB，这里给 16 MiB 页缓存，
	// 账号列表的筛选 / 排序基本都能命中内存。temp_store(MEMORY)
	// 让排序与临时表不落盘。
	const pragmas = "_txlock=immediate&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)" +
		"&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)" +
		"&_pragma=cache_size(-16384)&_pragma=temp_store(MEMORY)"
	if strings.HasPrefix(path, "file:") {
		if strings.Contains(path, "?") {
			return path + "&" + pragmas
		}
		return path + "?" + pragmas
	}
	escaped := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(path)
	return "file:" + escaped + "?" + pragmas
}

func (c *Config) GetDatabaseDSN() string {
	if c.Database.Driver == "sqlite" {
		// 外键约束是连接级设置，必须通过 DSN 在每个连接上开启，
		// 否则 ON DELETE CASCADE / SET NULL 都不会生效。
		return sqliteDSN(c.Database.Path)
	}
	u := &url.URL{Scheme: "postgres", Host: c.Database.Host + ":" + c.Database.Port, Path: c.Database.DBName}
	if c.Database.Username != "" {
		u.User = url.UserPassword(c.Database.Username, c.Database.Password)
	}
	q := u.Query()
	q.Set("sslmode", c.Database.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}
func (c *Config) GetServerAddress() string { return c.Server.Host + ":" + c.Server.Port }
