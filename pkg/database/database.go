// Package database manages SQL database connections.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"emailbox/configs"

	_ "github.com/jackc/pgx/v5/stdlib" // 注册 PostgreSQL database/sql 驱动。
	_ "modernc.org/sqlite"             // 注册 SQLite database/sql 驱动。
)

var DB *sql.DB

func Init() error {
	if configs.AppConfig == nil {
		return fmt.Errorf("配置未初始化")
	}
	driver, dsn, err := connectionConfig(configs.AppConfig.Database.Driver, configs.AppConfig.GetDatabaseDSN())
	if err != nil {
		return err
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	if driver == "sqlite" {
		// WAL 下读不阻塞写、写不阻塞读，多连接让列表/鉴权等读请求
		// 不再排在批量任务的写回后面。写并发由 busy_timeout(5000)
		// 串行等待，事务以 BEGIN IMMEDIATE 开启（DSN _txlock），
		// 避免 deferred 事务读后升级写时的 SQLITE_BUSY_SNAPSHOT。
		// 内存库每条连接是独立数据库，必须保持单连接。
		if strings.Contains(dsn, ":memory:") || strings.Contains(dsn, "mode=memory") {
			db.SetMaxOpenConns(1)
		} else {
			db.SetMaxOpenConns(8)
			db.SetMaxIdleConns(8)
		}
	} else {
		db.SetMaxOpenConns(25)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(30 * time.Minute)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("数据库连接失败: %w", err)
	}
	DB = db
	return nil
}

func connectionConfig(driver, dsn string) (string, string, error) {
	switch driver {
	case "sqlite":
		return "sqlite", dsn, nil
	case "postgres", "postgresql":
		return "pgx", dsn, nil
	default:
		return "", "", fmt.Errorf("不支持的数据库驱动: %s", driver)
	}
}
func GetDB() *sql.DB { return DB }
func Close() error {
	if DB == nil {
		return nil
	}
	return DB.Close()
}
