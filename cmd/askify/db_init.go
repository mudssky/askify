package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

// initServerDatabases 根据 cfg.Database（ASKIFY_DB_DRIVER / ASKIFY_DATABASE_URL）装配核心主库与工作区仓储。
// 默认零配置使用 SQLite；切换到 PostgreSQL 时主库、认证表与工作区表统一共享同一连接池。
func initServerDatabases(dataDir string, cfg core.Config, cfgPath string) (*core.Store, *workspace.Registry, func(), error) {
	onModeSave := func(updated core.ModeConfig) error {
		latest, loadErr := core.LoadConfig(cfgPath)
		if loadErr != nil {
			latest = core.DefaultConfig()
		}
		latest.Mode = updated
		return core.SaveConfig(cfgPath, latest)
	}

	if cfg.Database.IsPostgres() {
		dsn := strings.TrimSpace(cfg.Database.URL)
		if dsn == "" {
			return nil, nil, nil, errors.New("ASKIFY_DB_DRIVER=postgres requires ASKIFY_DATABASE_URL (or database.url in config)")
		}
		pgRepo, err := core.NewPostgresRepository(dsn)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("init postgres repository: %w", err)
		}
		store, err := core.NewStore(core.StoreOptions{
			DataDir:    dataDir,
			Repository: pgRepo,
			Mode:       cfg.Mode,
			OnModeSave: onModeSave,
		})
		if err != nil {
			_ = pgRepo.Close()
			return nil, nil, nil, err
		}
		wsReg, err := workspace.NewRegistryWithPostgresDB(pgRepo.DB(), pgRepo.Location(), cfg.Workspaces)
		if err != nil {
			_ = store.Close()
			_ = pgRepo.Close()
			return nil, nil, nil, fmt.Errorf("init postgres workspace registry: %w", err)
		}
		closeFn := func() {
			_ = wsReg.Close()
			_ = store.Close()
			_ = pgRepo.Close()
		}
		return store, wsReg, closeFn, nil
	}

	store, err := core.NewStore(core.StoreOptions{
		DataDir:    dataDir,
		Mode:       cfg.Mode,
		OnModeSave: onModeSave,
	})
	if err != nil {
		return nil, nil, nil, err
	}
	wsDBPath := filepath.Join(dataDir, "workspaces.db")
	wsReg, err := workspace.NewRegistryWithDB(wsDBPath, cfg.Workspaces)
	if err != nil {
		_ = store.Close()
		return nil, nil, nil, fmt.Errorf("init workspace observer db: %w", err)
	}
	closeFn := func() {
		_ = wsReg.Close()
		_ = store.Close()
	}
	return store, wsReg, closeFn, nil
}
