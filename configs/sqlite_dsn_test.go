package configs

import (
	"strings"
	"testing"
)

// SQLite 的性能相关 pragma 必须真的进 DSN：
// 少了 WAL / synchronous(NORMAL)，批量写回会把单连接堵住，
// 界面列表请求跟着排队，表现为「用起来卡」。
func TestSQLiteDSNCarriesPerformancePragmas(t *testing.T) {
	dsn := sqliteDSN("data/app.db")
	for _, want := range []string{
		"foreign_keys(1)",
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"synchronous(NORMAL)",
		"cache_size(-16384)",
		"temp_store(MEMORY)",
	} {
		if !strings.Contains(dsn, want) {
			t.Errorf("DSN 缺少 %s: %s", want, dsn)
		}
	}
	if !strings.HasPrefix(dsn, "file:data/app.db?") {
		t.Errorf("DSN 路径不对: %s", dsn)
	}
}

// 路径里的 ? / # 必须转义，否则 pragma 会被 URI 解析截断。
func TestSQLiteDSNEscapesPath(t *testing.T) {
	dsn := sqliteDSN("data/a?b#c.db")
	if strings.Contains(dsn, "a?b") || !strings.Contains(dsn, "a%3Fb%23c.db") {
		t.Errorf("路径未转义: %s", dsn)
	}
}
