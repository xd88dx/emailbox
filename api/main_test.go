package api_test

import (
	"os"
	"testing"
)

// 测试用 httptest 令牌端点都在 127.0.0.1，出站 SSRF 校验默认会拦截。
func TestMain(m *testing.M) {
	_ = os.Setenv("ALLOW_PRIVATE_OUTBOUND", "true")
	os.Exit(m.Run())
}
