package database

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"emailbox/configs"
)

// TestSQLiteConcurrentReadWrite 验证 WAL 多连接下并发读写不报
// database is locked：写事务 BEGIN IMMEDIATE + busy_timeout 串行等待，
// 读走其他连接并行。
func TestSQLiteConcurrentReadWrite(t *testing.T) {
	old := configs.AppConfig
	configs.AppConfig = &configs.Config{Database: configs.DatabaseConfig{
		Driver: "sqlite", Path: filepath.Join(t.TempDir(), "app.db"),
	}}
	t.Cleanup(func() { configs.AppConfig = old; _ = Close() })
	if err := Init(); err != nil {
		t.Fatal(err)
	}
	if got := DB.Stats().MaxOpenConnections; got != 8 {
		t.Fatalf("MaxOpenConnections = %d, want 8", got)
	}
	if _, err := DB.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v INTEGER)`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				tx, err := DB.BeginTx(context.Background(), nil)
				if err != nil {
					errs <- err
					return
				}
				if _, err := tx.Exec(`INSERT INTO t (v) VALUES (?)`, w); err != nil {
					_ = tx.Rollback()
					errs <- err
					return
				}
				if err := tx.Commit(); err != nil {
					errs <- err
					return
				}
				var n int
				if err := DB.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var n int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n); err != nil || n != 200 {
		t.Fatalf("rows = %d err = %v, want 200", n, err)
	}
}
