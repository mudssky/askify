package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/storage/pgmigrate"
)

const dbMigrateUsageText = `用法:
  askify db migrate-to-postgres [--data-dir PATH | --core-db PATH] [--workspaces-db PATH]
                                [--target POSTGRES_DSN] [--mode empty|upsert|replace]
                                [--dry-run] [--json] [--timeout 15m] [--config PATH]

说明:
  将现有 SQLite 实例（askify.db + 可选 workspaces.db）全量迁移至 PostgreSQL：
  - 先以只读模式打开源 SQLite，按 24 表显式白名单 fail-closed 校验（遇到未知表或未知列立即中止）；
  - 自动在目标 PostgreSQL 执行 goose 嵌入式建表/升级迁移；
  - 默认 --mode empty：目标表若已有数据则拒绝写入，防止误覆盖；
  - 单事务批量写入并逐表核对导入行数，任一步失败自动回滚。

建议切库流程:
  1. 先停止正在运行的 askify serve，确保 SQLite WAL 完全落盘并冷备 *.db；
  2. 先执行 --dry-run 检查表与行数；
  3. 再去掉 --dry-run 执行正式迁移，核对输出计数后切至 PostgreSQL 启动服务。`

func runDBMigrateToPostgres(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("db migrate-to-postgres", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		configFlag   string
		dataDirFlag  string
		coreDBFlag   string
		wsDBFlag     string
		targetFlag   string
		modeFlag     string
		dryRunFlag   bool
		jsonFlag     bool
		timeoutFlag  time.Duration
		serverUnused string
		tokenUnused  string
	)
	fs.StringVar(&configFlag, "config", "", "配置文件路径（用于读取默认 database.url）")
	fs.StringVar(&dataDirFlag, "data-dir", "", "SQLite 数据目录（自动定位 askify.db 与可选 workspaces.db）")
	fs.StringVar(&coreDBFlag, "core-db", "", "核心 SQLite 文件路径（默认 <data-dir>/askify.db）")
	fs.StringVar(&wsDBFlag, "workspaces-db", "", "工作区 SQLite 文件路径（默认 <data-dir>/workspaces.db，若存在则一并迁移）")
	fs.StringVar(&targetFlag, "target", "", "目标 PostgreSQL 连接串 DSN（留空时回退到 ASKIFY_DATABASE_URL 或配置 database.url）")
	fs.StringVar(&modeFlag, "mode", string(pgmigrate.ModeEmpty), "目标非空策略：empty（默认安全拒绝）| upsert（幂等覆盖同主键）| replace（事务内清表后全量重导）")
	fs.BoolVar(&dryRunFlag, "dry-run", false, "仅执行源库校验、目标建表与行数预检，不写入业务数据")
	fs.BoolVar(&jsonFlag, "json", false, "以结构化 JSON 输出迁移报告")
	fs.DurationVar(&timeoutFlag, "timeout", 15*time.Minute, "整次迁移最大超时时间")
	// 兼容全局根 flag 透传，避免传入 --server / --token 时触发未知 flag 报错。
	fs.StringVar(&serverUnused, "server", "", "")
	fs.StringVar(&tokenUnused, "token", "", "")

	fs.Usage = func() {
		fmt.Fprintln(ioSet.out, dbMigrateUsageText)
	}

	if len(args) == 1 && (args[0] == "-h" || args[0] == shareFlagHelp) {
		fs.Usage()
		return nil
	}
	if err := fs.Parse(args); err != nil {
		return err
	}

	explicitWS := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "workspaces-db" {
			explicitWS = true
		}
	})

	targetDSN, err := resolveMigrateTargetDSN(targetFlag, configFlag)
	if err != nil {
		return err
	}

	mode, err := pgmigrate.ParseMode(strings.TrimSpace(modeFlag))
	if err != nil {
		return err
	}

	dataDir := strings.TrimSpace(dataDirFlag)
	if dataDir == "" && strings.TrimSpace(coreDBFlag) == "" {
		dataDir = core.DefaultDataDir()
	}
	if timeoutFlag <= 0 {
		timeoutFlag = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeoutFlag)
	defer cancel()

	report, err := pgmigrate.Run(ctx, pgmigrate.Options{
		DataDir:              dataDir,
		CoreDBPath:           strings.TrimSpace(coreDBFlag),
		WorkspacesDB:         strings.TrimSpace(wsDBFlag),
		WorkspacesDBExplicit: explicitWS,
		TargetDSN:            targetDSN,
		Mode:                 mode,
		DryRun:               dryRunFlag,
	})
	if err != nil {
		return err
	}

	if jsonFlag {
		enc := json.NewEncoder(ioSet.out)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	writeDBMigrateTextReport(ioSet, report)
	return nil
}

func resolveMigrateTargetDSN(targetFlag, configFlag string) (string, error) {
	if targetDSN := strings.TrimSpace(targetFlag); targetDSN != "" {
		return targetDSN, nil
	}
	cfgPath := resolveConfigPath(configFlag)
	wd, _ := os.Getwd()
	projCfg := ""
	if wd != "" {
		projCfg = core.FindProjectConfigPath(wd)
	}
	cfg, err := core.LoadLayeredConfig(cfgPath, projCfg, os.Getenv)
	if err != nil {
		return "", fmt.Errorf("load config for target database url: %w", err)
	}
	return strings.TrimSpace(cfg.Database.URL), nil
}

func writeDBMigrateTextReport(ioSet cliIO, report *pgmigrate.Report) {
	action := "迁移完成"
	if report.DryRun {
		action = "Dry-Run 预检完成（未写入业务数据）"
	}
	fmt.Fprintf(ioSet.out, "%s | mode=%s | 耗时=%dms\n", action, report.Mode, report.DurationMs)
	fmt.Fprintf(ioSet.out, "  core_db:       %s\n", report.CoreDB)
	if report.WorkspacesDB != "" {
		fmt.Fprintf(ioSet.out, "  workspaces_db: %s\n", report.WorkspacesDB)
	} else {
		fmt.Fprintf(ioSet.out, "  workspaces_db: (未检测到，已跳过工作区表)\n")
	}
	fmt.Fprintf(ioSet.out, "  target:        %s\n", report.Target)
	fmt.Fprintf(ioSet.out, "  合计:          source=%d 行, migrated=%d 行\n", report.TotalSource, report.TotalMigrated)
	fmt.Fprintln(ioSet.out, "  明细:")
	for _, tbl := range report.Tables {
		if tbl.SourceMissing {
			fmt.Fprintf(ioSet.out, "    - %-24s [%s] 源库无此表（已跳过） | target_before=%d target_after=%d\n",
				tbl.Table, tbl.Source, tbl.TargetBefore, tbl.TargetAfter)
			continue
		}
		fmt.Fprintf(ioSet.out, "    - %-24s [%s] source=%-6d target_before=%-6d migrated=%-6d target_after=%d\n",
			tbl.Table, tbl.Source, tbl.SourceRows, tbl.TargetBefore, tbl.MigratedRows, tbl.TargetAfter)
	}
}
