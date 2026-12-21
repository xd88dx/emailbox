package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/labstack/echo/v5"

	"emailbox/pkg/webui"
)

// staticFilePath 把 URL 路径映射成嵌入文件系统里的路径。
//
// 先以根路径清洗再去掉前导斜杠：path.Clean("/"+p) 保证结果里不会残留 ".."，
// 于是 "/assets/../../etc/passwd" 会被折叠成 "/etc/passwd" 而不是逃出去。
// io/fs 本身也会拒绝非法路径，但这里不依赖那一层——清洗是这个函数的职责，
// 换一个 fs 实现不该让路径穿透重新变得可能。
func staticFilePath(urlPath string) string {
	return strings.TrimPrefix(path.Clean("/"+urlPath), "/")
}

// regularFile 判断嵌入文件系统里的路径是否为可直接返回的普通文件。
// 目录必须排除：FileFS 对目录会回落到其中的 index.html，
// 于是 /assets/.. 这类请求会拿到带一年强缓存的首页。
func regularFile(fsys fs.FS, name string) bool {
	if name == "" {
		return false
	}
	info, err := fs.Stat(fsys, name)
	return err == nil && info.Mode().IsRegular()
}

// precompressedAssets 缓存 /assets 下文本资源的 gzip 字节。
//
// 此前每个访客的第一次加载都要由 Gzip 中间件现压一遍几百 KB 的 JS / CSS，
// 压完即弃；下一个人来再压一遍。这些文件带内容哈希、永不变化，
// 完全可以只压一次（还可以用最高压缩级别）然后反复发同一份字节。
// 缓存总量就是全部前端 chunk 的 gzip 体积，几百 KB 量级，不需要淘汰策略。
type precompressedAssets struct {
	fsys  fs.FS
	mu    sync.Mutex
	cache map[string]*precompressedAsset
}

type precompressedAsset struct {
	body        []byte
	contentType string
	etag        string
}

// compressibleExt 只压文本类资源。图片 / 字体已经是压缩格式，再压只费 CPU。
var compressibleExt = map[string]string{
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".svg":  "image/svg+xml",
	".json": "application/json",
	".map":  "application/json",
	".txt":  "text/plain; charset=utf-8",
}

func newPrecompressedAssets(fsys fs.FS) *precompressedAssets {
	return &precompressedAssets{fsys: fsys, cache: make(map[string]*precompressedAsset)}
}

// get 返回 name 的预压缩字节。不可压缩或读取失败时返回 nil，
// 调用方回落到 FileFS——静态资源发不出去比多压一次严重得多。
func (a *precompressedAssets) get(name string) *precompressedAsset {
	contentType, ok := compressibleExt[path.Ext(name)]
	if !ok {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if hit, ok := a.cache[name]; ok {
		return hit
	}
	raw, err := fs.ReadFile(a.fsys, name)
	if err != nil {
		return nil
	}
	var buf bytes.Buffer
	// 只压一次，所以用最高级别换最小体积；现压路径用这个级别会拖慢首字节。
	writer, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil
	}
	if _, err := writer.Write(raw); err != nil {
		return nil
	}
	if err := writer.Close(); err != nil {
		return nil
	}
	// 压完反而更大（极小文件）就别发 gzip 版。
	if buf.Len() >= len(raw) {
		return nil
	}
	sum := sha256.Sum256(buf.Bytes())
	asset := &precompressedAsset{
		body:        buf.Bytes(),
		contentType: contentType,
		etag:        `"` + hex.EncodeToString(sum[:16]) + `"`,
	}
	a.cache[name] = asset
	return asset
}

// acceptsGzip 判断请求是否接受 gzip。显式 gzip;q=0 表示拒绝，不能只看子串。
func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(strings.TrimSpace(strings.ToLower(part)), ";")
		if strings.TrimSpace(fields[0]) != "gzip" {
			continue
		}
		// q=0 才是拒绝；q=0.8 是接受，不能按子串判断。
		for _, param := range fields[1:] {
			param = strings.TrimSpace(param)
			if strings.HasPrefix(param, "q=") {
				q, err := strconv.ParseFloat(strings.TrimPrefix(param, "q="), 64)
				return err != nil || q > 0
			}
		}
		return true
	}
	return false
}

// serveAsset 发一份 /assets 资源：能发预压缩字节就发，
// 否则回落 FileFS（Gzip 中间件已跳过 /assets，见 server.go 的 Skipper，
// 避免把预压缩字节再压一遍；不接受 gzip 的客户端拿到原文，功能不受影响）。
func (a *precompressedAssets) serveAsset(c *echo.Context, name string) error {
	if !acceptsGzip(c.Request().Header.Get("Accept-Encoding")) {
		return c.FileFS(name, a.fsys)
	}
	asset := a.get(name)
	if asset == nil {
		return c.FileFS(name, a.fsys)
	}
	header := c.Response().Header()
	header.Set("Content-Encoding", "gzip")
	header.Set("Content-Type", asset.contentType)
	header.Set("ETag", asset.etag)
	header.Add("Vary", "Accept-Encoding")
	if match := c.Request().Header.Get("If-None-Match"); match == asset.etag || match == "*" {
		return c.NoContent(http.StatusNotModified)
	}
	header.Set("Content-Length", strconv.Itoa(len(asset.body)))
	c.Response().WriteHeader(http.StatusOK)
	_, err := c.Response().Write(asset.body)
	return err
}

// setupStaticFiles 把嵌入的前端产物挂到 echo 上。
//
// 前端产物没被构建进来时只告警不失败：make dev 下前端由 Vite 提供，
// 后端不需要产物在场。桌面版没有这个兜底，缺产物在 New 里就已经报错了。
func setupStaticFiles(e *echo.Echo) {
	if !webui.Built() {
		slog.Warn("二进制内未嵌入前端产物，跳过静态文件服务", "hint", "开发模式下前端由 Vite 提供；打包请运行 make build")
		return
	}
	fsys, err := webui.FS()
	if err != nil {
		slog.Error("读取嵌入的前端产物失败，跳过静态文件服务", "error", err)
		return
	}

	assets := newPrecompressedAssets(fsys)

	// 带哈希的资源文件，长期强缓存。文本资源发预压缩字节（见上）。
	e.GET("/assets/*", func(c *echo.Context) error {
		name := staticFilePath(c.Request().URL.Path)
		if !regularFile(fsys, name) {
			return echo.NewHTTPError(http.StatusNotFound, "File not found")
		}
		c.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")

		return assets.serveAsset(c, name)
	})

	// favicon（短期缓存）。
	e.GET("/favicon.ico", func(c *echo.Context) error {
		c.Response().Header().Set("Cache-Control", "public, max-age=86400")
		return c.FileFS("favicon.ico", fsys)
	})

	// 网站图标 SVG（长期缓存）。
	e.GET("/vite.svg", func(c *echo.Context) error {
		c.Response().Header().Set("Cache-Control", "public, max-age=604800")
		return c.FileFS("vite.svg", fsys)
	})

	// SPA 路由：非 API 的请求都回落到 index.html。
	e.GET("/*", func(c *echo.Context) error {
		urlPath := c.Request().URL.Path
		if strings.HasPrefix(urlPath, "/api") {
			return echo.NewHTTPError(http.StatusNotFound, "API endpoint not found")
		}

		name := staticFilePath(urlPath)
		if urlPath == "/" {
			name = "index.html"
		}
		if regularFile(fsys, name) {
			// HTML 走协商缓存，否则改版后用户会一直拿到旧壳。
			if path.Ext(name) == ".html" {
				c.Response().Header().Set("Cache-Control", "no-cache")
			}

			return c.FileFS(name, fsys)
		}

		c.Response().Header().Set("Cache-Control", "no-cache")

		return c.FileFS("index.html", fsys)
	})
}
