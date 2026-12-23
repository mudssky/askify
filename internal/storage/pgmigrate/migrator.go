//go:build !nopostgres

package pgmigrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/storage/migrate"
	pgstorage "github.com/mudssky/askify/internal/storage/postgres"
)

const (
	maxBatchRows   = 100
	maxBatchParams = 2000
	maxBatchBytes  = 2 * 1024 * 1024
)

// Run 执行从 SQLite（askify.db + 可选 workspaces.db）到目标 PostgreSQL 的全量数据迁移。
//
// 安全保证：
//  1. 严格白名单 + fail-closed：源库存在未登记的表或列时立即拒绝，绝不静默漏迁；
//  2. 自动在目标 PostgreSQL 上运行 goose 嵌入式迁移，确保表结构与最新版本一致；
//  3. 默认 mode=empty：目标表非空时拒绝写入，防误覆盖；
//  4. 全表写入包在单个 PostgreSQL 事务内并在提交前逐表核对导入行数，任一错误自动回滚。
func Run(ctx context.Context, opts Options) (*Report, error) {
	start := time.Now()
	mode, err := ParseMode(string(opts.Mode))
	if err != nil {
		return nil, err
	}
	targetDSN := strings.TrimSpace(opts.TargetDSN)
	if targetDSN == "" {
		return nil, errors.New("target postgres DSN is required (set --target or ASKIFY_DATABASE_URL)")
	}

	corePath, wsPath, hasWS, err := resolveSourcePaths(opts)
	if err != nil {
		return nil, err
	}

	coreDB, err := openSQLiteReadOnly(ctx, corePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = coreDB.Close() }()

	coreTables, err := inspectSQLiteSource(ctx, coreDB, SourceCore)
	if err != nil {
		return nil, err
	}

	var wsDB *sql.DB
	var wsTables map[string]sqliteTableInfo
	if hasWS {
		wsDB, err = openSQLiteReadOnly(ctx, wsPath)
		if err != nil {
			return nil, err
		}
		defer func() { _ = wsDB.Close() }()

		wsTables, err = inspectSQLiteSource(ctx, wsDB, SourceWorkspaces)
		if err != nil {
			return nil, err
		}
	}

	pgDB, err := openAndMigratePostgres(ctx, targetDSN)
	if err != nil {
		return nil, err
	}
	defer func() { _ = pgDB.Close() }()

	report := &Report{
		DryRun:       opts.DryRun,
		Mode:         mode,
		CoreDB:       corePath,
		WorkspacesDB: wsPath,
		Target:       core.MaskDatabaseURL(targetDSN),
		Tables:       make([]TableReport, 0, len(importCatalog)),
	}

	// 1. 预检：统计源/目标行数并在 mode=empty 时拒绝非空目标库。
	if err := preflightTables(ctx, coreDB, coreTables, wsDB, wsTables, pgDB, mode, report); err != nil {
		return nil, err
	}

	if opts.DryRun {
		report.DurationMs = time.Since(start).Milliseconds()
		return report, nil
	}

	// 2. 单事务全量写入与提交前行数核对。
	if err := executeMigrationTx(ctx, coreDB, coreTables, wsDB, wsTables, pgDB, mode, report); err != nil {
		return nil, err
	}

	report.DurationMs = time.Since(start).Milliseconds()
	return report, nil
}

func openAndMigratePostgres(ctx context.Context, dsn string) (*sql.DB, error) {
	pgDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open target postgres: %w", err)
	}
	pgDB.SetMaxOpenConns(4)
	pgDB.SetMaxIdleConns(2)

	if err := pgDB.PingContext(ctx); err != nil {
		_ = pgDB.Close()
		return nil, fmt.Errorf("ping target postgres: %w", err)
	}
	migFS, err := pgstorage.MigrationsFS()
	if err != nil {
		_ = pgDB.Close()
		return nil, fmt.Errorf("load postgres migrations: %w", err)
	}
	if err := migrate.UpPostgres(ctx, pgDB, migFS); err != nil {
		_ = pgDB.Close()
		return nil, fmt.Errorf("apply target postgres migrations: %w", err)
	}
	return pgDB, nil
}

func preflightTables(
	ctx context.Context,
	coreDB *sql.DB,
	coreTables map[string]sqliteTableInfo,
	wsDB *sql.DB,
	wsTables map[string]sqliteTableInfo,
	pgDB *sql.DB,
	mode Mode,
	report *Report,
) error {
	var nonEmptyTargets []string

	for _, spec := range importCatalog {
		srcDB, srcInfo, exists := resolveTableSource(spec, coreDB, coreTables, wsDB, wsTables)
		var srcCount int64
		if exists {
			var err error
			srcCount, err = countRows(ctx, srcDB, spec.Name)
			if err != nil {
				return fmt.Errorf("count sqlite %s: %w", spec.Name, err)
			}
		}

		targetBefore, err := countRows(ctx, pgDB, spec.Name)
		if err != nil {
			return fmt.Errorf("count postgres %s: %w", spec.Name, err)
		}
		if mode == ModeEmpty && targetBefore > 0 {
			nonEmptyTargets = append(nonEmptyTargets, fmt.Sprintf("%s(%d)", spec.Name, targetBefore))
		}

		_ = srcInfo
		report.TotalSource += srcCount
		report.Tables = append(report.Tables, TableReport{
			Table:         spec.Name,
			Source:        spec.Source,
			SourceMissing: !exists,
			SourceRows:    srcCount,
			TargetBefore:  targetBefore,
			TargetAfter:   targetBefore,
		})
	}

	if len(nonEmptyTargets) > 0 {
		return fmt.Errorf(
			"target postgres is not empty in mode=empty: %s (use --mode upsert or --mode replace)",
			strings.Join(nonEmptyTargets, ", "),
		)
	}
	return nil
}

func executeMigrationTx(
	ctx context.Context,
	coreDB *sql.DB,
	coreTables map[string]sqliteTableInfo,
	wsDB *sql.DB,
	wsTables map[string]sqliteTableInfo,
	pgDB *sql.DB,
	mode Mode,
	report *Report,
) error {
	tx, err := pgDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin postgres migration tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if mode == ModeReplace {
		if err := truncateCatalogTables(ctx, tx); err != nil {
			return err
		}
	}

	for i, spec := range importCatalog {
		srcDB, srcInfo, exists := resolveTableSource(spec, coreDB, coreTables, wsDB, wsTables)
		if exists && report.Tables[i].SourceRows > 0 {
			migrated, copyErr := copyTable(ctx, srcDB, srcInfo, tx, spec, mode)
			if copyErr != nil {
				return copyErr
			}
			report.Tables[i].MigratedRows = migrated
			report.TotalMigrated += migrated
		}

		afterCount, cntErr := countRowsTx(ctx, tx, spec.Name)
		if cntErr != nil {
			return fmt.Errorf("verify postgres row count for %s: %w", spec.Name, cntErr)
		}
		report.Tables[i].TargetAfter = afterCount

		if report.Tables[i].MigratedRows != report.Tables[i].SourceRows {
			return fmt.Errorf(
				"row count mismatch on %s: migrated=%d source=%d",
				spec.Name, report.Tables[i].MigratedRows, report.Tables[i].SourceRows,
			)
		}
		if (mode == ModeEmpty || mode == ModeReplace) && afterCount != report.Tables[i].SourceRows {
			return fmt.Errorf(
				"post-migration verification failed on %s: target=%d source=%d",
				spec.Name, afterCount, report.Tables[i].SourceRows,
			)
		}
		if mode == ModeUpsert && afterCount < report.Tables[i].SourceRows {
			return fmt.Errorf(
				"post-migration upsert verification failed on %s: target=%d < source=%d",
				spec.Name, afterCount, report.Tables[i].SourceRows,
			)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit postgres migration tx: %w", err)
	}
	return nil
}

func truncateCatalogTables(ctx context.Context, tx *sql.Tx) error {
	quoted := make([]string, 0, len(importCatalog))
	for _, spec := range importCatalog {
		quoted = append(quoted, quoteIdent(spec.Name))
	}
	// 所有表名均来自硬编码 importCatalog 白名单。
	if _, err := tx.ExecContext(ctx, "TRUNCATE TABLE "+strings.Join(quoted, ", ")); err != nil {
		return fmt.Errorf("truncate target postgres tables: %w", err)
	}
	return nil
}

func computeBatchLimit(colCount int) int {
	limit := maxBatchRows
	if byParams := maxBatchParams / colCount; byParams < limit {
		limit = byParams
	}
	return max(limit, 1)
}

func buildTableRowArgs(spec TableSpec, presentIdx []int, rawVals []any) ([]any, int, error) {
	rowArgs := make([]any, len(spec.Columns))
	for i, col := range spec.Columns {
		rowArgs[i] = defaultValueForMissingColumn(col)
	}
	var rowBytes int
	for pos, colIdx := range presentIdx {
		val, convErr := convertCellValue(spec.Name, spec.Columns[colIdx], rawVals[pos])
		if convErr != nil {
			return nil, 0, convErr
		}
		rowArgs[colIdx] = val
		if s, ok := val.(string); ok {
			rowBytes += len(s)
		}
	}
	return rowArgs, rowBytes, nil
}

func copyTable(
	ctx context.Context,
	srcDB *sql.DB,
	srcInfo sqliteTableInfo,
	tx *sql.Tx,
	spec TableSpec,
	mode Mode,
) (int64, error) {
	presentCols := make([]ColumnSpec, 0, len(spec.Columns))
	presentIdx := make([]int, 0, len(spec.Columns))
	for i, col := range spec.Columns {
		if srcInfo.Columns[col.Name] {
			presentCols = append(presentCols, col)
			presentIdx = append(presentIdx, i)
		}
	}

	selectCols := make([]string, len(presentCols))
	for i, col := range presentCols {
		selectCols[i] = quoteIdent(col.Name)
	}
	// 所有表名与列名均来自硬编码 importCatalog 白名单。
	//nolint:gosec // G202: identifiers come strictly from static importCatalog whitelist.
	selectSQL := "SELECT " + strings.Join(selectCols, ", ") + " FROM " + quoteIdent(spec.Name)
	rows, err := srcDB.QueryContext(ctx, selectSQL)
	if err != nil {
		return 0, fmt.Errorf("query sqlite %s: %w", spec.Name, err)
	}
	defer func() { _ = rows.Close() }()

	batchLimit := computeBatchLimit(len(spec.Columns))
	rawVals := make([]any, len(presentCols))
	scanDest := make([]any, len(presentCols))
	for i := range rawVals {
		scanDest[i] = &rawVals[i]
	}

	batch := make([][]any, 0, batchLimit)
	var batchBytes int
	var migrated int64

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := insertBatch(ctx, tx, spec, mode, batch); err != nil {
			return err
		}
		migrated += int64(len(batch))
		batch = batch[:0]
		batchBytes = 0
		return nil
	}

	for rows.Next() {
		clear(rawVals)
		if scanErr := rows.Scan(scanDest...); scanErr != nil {
			return 0, fmt.Errorf("scan sqlite %s: %w", spec.Name, scanErr)
		}
		rowArgs, rowBytes, convErr := buildTableRowArgs(spec, presentIdx, rawVals)
		if convErr != nil {
			return 0, convErr
		}
		batch = append(batch, rowArgs)
		batchBytes += rowBytes
		if len(batch) >= batchLimit || batchBytes >= maxBatchBytes {
			if err := flush(); err != nil {
				return 0, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate sqlite %s: %w", spec.Name, err)
	}
	if err := flush(); err != nil {
		return 0, err
	}
	return migrated, nil
}

func insertBatch(ctx context.Context, tx *sql.Tx, spec TableSpec, mode Mode, batch [][]any) error {
	colCount := len(spec.Columns)
	colNames := make([]string, colCount)
	for i, c := range spec.Columns {
		colNames[i] = quoteIdent(c.Name)
	}

	var b strings.Builder
	b.Grow(128 + len(batch)*colCount*4)
	b.WriteString("INSERT INTO ")
	b.WriteString(quoteIdent(spec.Name))
	b.WriteString(" (")
	b.WriteString(strings.Join(colNames, ", "))
	b.WriteString(") VALUES ")

	args := make([]any, 0, len(batch)*colCount)
	paramIdx := 1
	for rIdx, row := range batch {
		if rIdx > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('(')
		for cIdx, val := range row {
			if cIdx > 0 {
				b.WriteString(", ")
			}
			b.WriteByte('$')
			b.WriteString(strconvItoa(paramIdx))
			if spec.Columns[cIdx].Kind == ColJSONObject || spec.Columns[cIdx].Kind == ColJSONArray {
				b.WriteString("::jsonb")
			}
			paramIdx++
			args = append(args, val)
		}
		b.WriteByte(')')
	}

	if mode == ModeUpsert {
		b.WriteString(buildUpsertClause(spec))
	}

	if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
		return fmt.Errorf("insert postgres %s (batch=%d): %w", spec.Name, len(batch), err)
	}
	return nil
}

func buildUpsertClause(spec TableSpec) string {
	pkSet := make(map[string]bool, len(spec.PrimaryKeys))
	quotedPKs := make([]string, len(spec.PrimaryKeys))
	for i, pk := range spec.PrimaryKeys {
		pkSet[pk] = true
		quotedPKs[i] = quoteIdent(pk)
	}
	var updates []string
	for _, col := range spec.Columns {
		if pkSet[col.Name] {
			continue
		}
		q := quoteIdent(col.Name)
		updates = append(updates, q+" = EXCLUDED."+q)
	}
	if len(updates) == 0 {
		return " ON CONFLICT (" + strings.Join(quotedPKs, ", ") + ") DO NOTHING"
	}
	return " ON CONFLICT (" + strings.Join(quotedPKs, ", ") + ") DO UPDATE SET " + strings.Join(updates, ", ")
}

func resolveTableSource(
	spec TableSpec,
	coreDB *sql.DB,
	coreTables map[string]sqliteTableInfo,
	wsDB *sql.DB,
	wsTables map[string]sqliteTableInfo,
) (*sql.DB, sqliteTableInfo, bool) {
	if spec.Source == SourceCore {
		info, ok := coreTables[spec.Name]
		return coreDB, info, ok
	}
	if wsDB == nil {
		return nil, sqliteTableInfo{}, false
	}
	info, ok := wsTables[spec.Name]
	return wsDB, info, ok
}

func countRows(ctx context.Context, db *sql.DB, tableName string) (int64, error) {
	var n int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quoteIdent(tableName)).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func countRowsTx(ctx context.Context, tx *sql.Tx, tableName string) (int64, error) {
	var n int64
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quoteIdent(tableName)).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func quoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func strconvItoa(n int) string {
	return strconv.Itoa(n)
}

// resolveSourcePaths 根据 DataDir / CoreDBPath / WorkspacesDB 解析源 SQLite 路径。
func resolveSourcePaths(opts Options) (corePath, wsPath string, hasWS bool, err error) {
	corePath = strings.TrimSpace(opts.CoreDBPath)
	wsPath = strings.TrimSpace(opts.WorkspacesDB)
	dataDir := strings.TrimSpace(opts.DataDir)

	if corePath == "" && dataDir != "" {
		corePath = filepath.Join(dataDir, "askify.db")
	}
	if corePath == "" {
		return "", "", false, errors.New("core sqlite database path is required (set --core-db or --data-dir)")
	}
	if _, statErr := os.Stat(corePath); statErr != nil {
		return "", "", false, fmt.Errorf("core sqlite database not accessible (%s): %w", corePath, statErr)
	}

	if wsPath != "" {
		if _, statErr := os.Stat(wsPath); statErr != nil {
			if opts.WorkspacesDBExplicit {
				return "", "", false, fmt.Errorf("workspaces sqlite database not accessible (%s): %w", wsPath, statErr)
			}
			return corePath, "", false, nil
		}
		return corePath, wsPath, true, nil
	}

	if dataDir != "" {
		candidate := filepath.Join(dataDir, "workspaces.db")
		if _, statErr := os.Stat(candidate); statErr == nil {
			return corePath, candidate, true, nil
		}
	}
	return corePath, "", false, nil
}

func defaultValueForMissingColumn(col ColumnSpec) any {
	switch col.Kind {
	case ColText:
		return ""
	case ColNullableText, ColNullableTimestamp:
		return nil
	case ColInt:
		return int64(0)
	case ColFloat:
		return float64(0)
	case ColBool:
		return false
	case ColTimestamp:
		return time.Unix(0, 0).UTC()
	case ColJSONObject:
		return "{}"
	case ColJSONArray:
		return "[]"
	default:
		return nil
	}
}
