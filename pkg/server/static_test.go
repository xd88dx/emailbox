package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v5"
)

// 预压缩路径必须真的发出 gzip 字节且能解回原文，
// 否则浏览器拿到的是打不开的 JS，整站白屏。
func TestServeAssetPrecompressed(t *testing.T) {
	js := strings.Repeat("console.log('emailbox');\n", 200)
	fsys := fstest.MapFS{
		"assets/app-abc123.js": {Data: []byte(js)},
	}
	assets := newPrecompressedAssets(fsys)

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	if err := assets.serveAsset(c, "assets/app-abc123.js"); err != nil {
		t.Fatalf("serveAsset: %v", err)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q，期望 gzip", got)
	}
	if rec.Body.Len() >= len(js) {
		t.Fatalf("gzip 体积 %d 不小于原文 %d", rec.Body.Len(), len(js))
	}
	reader, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("响应不是合法 gzip: %v", err)
	}
	plain, err := io.ReadAll(reader)
	if err != nil || string(plain) != js {
		t.Fatalf("解压结果与原文不一致: err=%v", err)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("缺少 ETag")
	}

	// 带 If-None-Match 再请求应回 304，不重发字节。
	req2 := httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil)
	req2.Header.Set("Accept-Encoding", "gzip")
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	if err := assets.serveAsset(e.NewContext(req2, rec2), "assets/app-abc123.js"); err != nil {
		t.Fatalf("serveAsset 304: %v", err)
	}
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match 命中时状态码 = %d，期望 304", rec2.Code)
	}
}

// 不接受 gzip 的客户端必须拿到原文，不能硬塞压缩字节。
func TestServeAssetWithoutGzipAccept(t *testing.T) {
	js := strings.Repeat("console.log('emailbox');\n", 200)
	fsys := fstest.MapFS{"assets/app-abc123.js": {Data: []byte(js)}}
	assets := newPrecompressedAssets(fsys)

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil)
	req.Header.Set("Accept-Encoding", "gzip;q=0")
	rec := httptest.NewRecorder()
	if err := assets.serveAsset(e.NewContext(req, rec), "assets/app-abc123.js"); err != nil {
		t.Fatalf("serveAsset: %v", err)
	}
	if got := rec.Header().Get("Content-Encoding"); got == "gzip" {
		t.Fatal("客户端拒绝 gzip 时不应发压缩字节")
	}
	if rec.Body.String() != js {
		t.Fatal("未压缩响应与原文不一致")
	}
}

func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"gzip":              true,
		"gzip, deflate, br": true,
		"br, gzip;q=0.8":    true,
		"gzip;q=0":          false,
		"br":                false,
		"":                  false,
	} {
		if got := acceptsGzip(header); got != want {
			t.Errorf("acceptsGzip(%q) = %v，期望 %v", header, got, want)
		}
	}
}
