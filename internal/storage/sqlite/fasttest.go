package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	_ "modernc.org/sqlite"

	"github.com/mudssky/askify/internal/storage/migrate"
)

type templateCache struct {
	once sync.Once
	data []byte
	err  error
}

var (
	fastTestMode atomic.Bool
	coreTemplate templateCache
	wsTemplate   templateCache
)

// EnableFastTestMode 开启测试专用 SQLite 加速模式（模板库复用 + PRAGMA synchronous=OFF）。
// 仅应在测试进程的 TestMain 中调用，生产默认关闭以保持完整的持久化落盘语义。
func EnableFastTestMode() {
	fastTestMode.Store(true)
}

// FastTestEnabled 返回当前进程是否开启了测试专用 SQLite 加速模式。
func FastTestEnabled() bool {
	return fastTestMode.Load()
}

// SynchronousPragma 返回当前进程应使用的 SQLite synchronous PRAGMA 值（生产默认 NORMAL，测试加速模式为 OFF）。
func SynchronousPragma() string {
	if fastTestMode.Load() {
		return "OFF"
	}
	return "NORMAL"
}

// MaterializeCoreTemplate 在测试加速模式下为尚不存在的主库文件写入预迁移模板副本，跳过重复 DDL 迁移。
// 若未开启加速模式或目标文件已存在，则返回 seeded=false，由调用方按常规流程执行迁移。
func MaterializeCoreTemplate(dbPath string) (bool, error) {
	return materializeTemplate(dbPath, &coreTemplate, CoreMigrationsFS, "core")
}

// MaterializeWorkspaceTemplate 在测试加速模式下为尚不存在的工作区投影库文件写入预迁移模板副本。
// 若未开启加速模式或目标文件已存在，则返回 seeded=false，由调用方按常规流程执行迁移。
func MaterializeWorkspaceTemplate(dbPath string) (bool, error) {
	return materializeTemplate(dbPath, &wsTemplate, WorkspaceMigrationsFS, "workspace")
}

func materializeTemplate(dbPath string, cache *templateCache, loadFS func() (fs.FS, error), kind string) (bool, error) {
	if !fastTestMode.Load() {
		return false, nil
	}
	if _, err := os.Stat(dbPath); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}

	cache.once.Do(func() {
		cache.data, cache.err = buildTemplateBytes(loadFS)
	})
	if cache.err != nil {
		return false, cache.err
	}
	if err := os.WriteFile(dbPath, cache.data, 0o600); err != nil {
		return false, fmt.Errorf("write %s sqlite template: %w", kind, err)
	}
	return true, nil
}

func buildTemplateBytes(loadFS func() (fs.FS, error)) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "askify-sqlite-tpl-*")
	if err != nil {
		return nil, fmt.Errorf("create sqlite template dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tplPath := filepath.Join(tmpDir, "template.db")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(DELETE)&_pragma=synchronous(OFF)", tplPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite template: %w", err)
	}
	db.SetMaxOpenConns(1)

	migFS, err := loadFS()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("load sqlite template migrations: %w", err)
	}
	if err := migrate.UpSQLite(context.Background(), db, migFS); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, fmt.Errorf("close sqlite template: %w", err)
	}

	data, err := os.ReadFile(tplPath)
	if err != nil {
		return nil, fmt.Errorf("read sqlite template bytes: %w", err)
	}
	return data, nil
}
