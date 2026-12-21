package graph

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"emailbox/pkg/mailer"
)

// SessionCache 跨请求复用 Graph 的 access token 与 HTTP 连接池。
//
// 此前每次拉信都重新用 refresh_token 换一次 access token（一次完整的
// HTTPS 往返，过代理时更贵），并且新建 HTTP 客户端、TLS 握手从零开始。
// access token 有效期约 1 小时，连接也能 keep-alive 复用——这两笔固定
// 开销与拉多少封信无关，恰恰是「点开邮箱要等几秒」的主要来源。
//
// 缓存实例由 service 层持有并注入（与 IMAP 会话池同一模式），协议层
// 不设包级全局状态；不同租户/账号的 token 按凭据哈希分键，不会串号。
type SessionCache struct {
	mu      sync.Mutex
	tokens  map[string]cachedToken
	clients map[string]*http.Client
	now     func() time.Time
}

type cachedToken struct {
	token   string
	expires time.Time
}

// NewSessionCache 构造空缓存。
func NewSessionCache() *SessionCache {
	return &SessionCache{
		tokens:  make(map[string]cachedToken),
		clients: make(map[string]*http.Client),
		now:     time.Now,
	}
}

// tokenKey 按凭据分键。只存哈希：缓存里不留 refresh_token 原文，
// 凭据轮换后旧键自然失效（新 refresh_token 算出新键）。
func tokenKey(clientID, refreshToken string) string {
	sum := sha256.Sum256([]byte(clientID + "\x00" + refreshToken))
	return hex.EncodeToString(sum[:])
}

func (c *SessionCache) getToken(clientID, refreshToken string) (string, bool) {
	if c == nil {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.tokens[tokenKey(clientID, refreshToken)]
	if !ok || !c.now().Before(entry.expires) {
		return "", false
	}
	return entry.token, true
}

// putToken 只缓存带 Mail.ReadWrite 的 token。scope 降级拿到的只读 token
// 若被缓存，后续删除/标已读会拿着只读权限去写、必然失败；降级账号
// 本来就是少数，让它每次现换，正确性优先。
func (c *SessionCache) putToken(clientID, refreshToken, scope, accessToken string, expiresIn int) {
	if c == nil || accessToken == "" || expiresIn <= 120 {
		return
	}
	if !strings.Contains(scope, "Mail.ReadWrite") {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.tokens) >= 4096 {
		// 账号量远超预期时整体清空，避免无界增长；代价只是各账号多换一次 token。
		clear(c.tokens)
	}
	// 提前 60 秒过期，避免请求飞到一半 token 失效。
	c.tokens[tokenKey(clientID, refreshToken)] = cachedToken{
		token:   accessToken,
		expires: c.now().Add(time.Duration(expiresIn-60) * time.Second),
	}
}

// dropToken 在 Graph 返回 401 时清掉缓存：token 可能被吊销或提前失效，
// 下一次调用现换，而不是在缓存有效期内反复撞同一个坏 token。
func (c *SessionCache) dropToken(token string) {
	if c == nil || token == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, entry := range c.tokens {
		if entry.token == token {
			delete(c.tokens, key)
		}
	}
}

// httpClient 按代理复用连接池。同一代理出口的连接可以 keep-alive，
// 省掉每次拉信的 TCP + TLS（过代理还有 CONNECT）握手。
// 不同代理分键，账号的出口身份不变。
func (c *SessionCache) httpClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	if c == nil {
		return mailer.NewHTTPClient(proxyURL, timeout)
	}
	key := proxyURL + "\x00" + timeout.String()
	c.mu.Lock()
	defer c.mu.Unlock()
	if hc, ok := c.clients[key]; ok {
		return hc, nil
	}
	hc, err := mailer.NewHTTPClient(proxyURL, timeout)
	if err != nil {
		return nil, err
	}
	if len(c.clients) >= 256 {
		for k, old := range c.clients {
			old.CloseIdleConnections()
			delete(c.clients, k)
		}
	}
	c.clients[key] = hc
	return hc, nil
}
