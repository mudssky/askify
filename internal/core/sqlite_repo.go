package core

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

// SQLiteRepository 基于纯 Go 零 CGO 的 modernc.org/sqlite 实现持久化与 FTS5 全文检索。
// 开启 WAL 模式与 busy_timeout，支持多机并发推送与零外部依赖单二进制部署。
type SQLiteRepository struct {
	mu     sync.Mutex
	dbPath string
	db     *sql.DB
}

// NewSQLiteRepository 打开并初始化 SQLite 数据库与 FTS5 索引表。
func NewSQLiteRepository(dbPath string) (*SQLiteRepository, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("create sqlite dir: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	// 单连接串行写避免 SQLite 内部锁争用，WAL 模式下性能已足够支撑高频并发推送。
	db.SetMaxOpenConns(1)

	repo := &SQLiteRepository{
		dbPath: dbPath,
		db:     db,
	}
	if err := repo.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return repo, nil
}

func (r *SQLiteRepository) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS items (
			id          TEXT PRIMARY KEY,
			kind        TEXT NOT NULL,
			status      TEXT NOT NULL,
			priority    TEXT NOT NULL DEFAULT 'normal',
			project     TEXT NOT NULL DEFAULT '',
			host        TEXT NOT NULL DEFAULT '',
			source      TEXT NOT NULL DEFAULT '',
			title       TEXT NOT NULL,
			search_text TEXT NOT NULL DEFAULT '',
			payload     TEXT NOT NULL,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_items_status_created ON items(status, created_at);`,
		`CREATE INDEX IF NOT EXISTS idx_items_project ON items(project);`,
		`CREATE INDEX IF NOT EXISTS idx_items_host ON items(host);`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(
			id UNINDEXED,
			search_text,
			tokenize = 'unicode61'
		);`,
	}
	for _, stmt := range stmts {
		if _, err := r.db.Exec(stmt); err != nil {
			return fmt.Errorf("init sqlite schema: %w", err)
		}
	}
	return nil
}

// Driver 返回 "sqlite"。
func (r *SQLiteRepository) Driver() string {
	return "sqlite"
}

// Location 返回当前 SQLite 文件路径。
func (r *SQLiteRepository) Location() string {
	return r.dbPath
}

// LoadAll 从 SQLite 加载全量历史条目。
func (r *SQLiteRepository) LoadAll() ([]*Item, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.Query(`SELECT payload FROM items ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query items: %w", err)
	}
	defer rows.Close()

	var out []*Item
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan item payload: %w", err)
		}
		var item Item
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			continue
		}
		if item.ID == "" {
			continue
		}
		cp := item
		out = append(out, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate items: %w", err)
	}
	return out, nil
}

// UpsertItem 在同一事务中原子更新 items 主表与 items_fts 全文索引表。
func (r *SQLiteRepository) UpsertItem(item *Item) error {
	if item == nil || item.ID == "" {
		return fmt.Errorf("%w: item id is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(item)
	if err != nil {
		return fmt.Errorf("marshal item %s: %w", item.ID, err)
	}
	searchText := buildSearchText(item)
	updatedAt := item.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = item.CreatedAt
	}
	priority := string(item.Priority)
	if priority == "" {
		priority = string(PriorityNormal)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	_, err = tx.Exec(`
		INSERT INTO items (id, kind, status, priority, project, host, source, title, search_text, payload, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind        = excluded.kind,
			status      = excluded.status,
			priority    = excluded.priority,
			project     = excluded.project,
			host        = excluded.host,
			source      = excluded.source,
			title       = excluded.title,
			search_text = excluded.search_text,
			payload     = excluded.payload,
			updated_at  = excluded.updated_at
	`,
		item.ID,
		string(item.Kind),
		string(item.Status),
		priority,
		item.Project,
		item.Host,
		item.Source,
		item.Title,
		searchText,
		string(payload),
		item.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
		updatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
	)
	if err != nil {
		return fmt.Errorf("upsert item %s: %w", item.ID, err)
	}

	if _, err := tx.Exec(`DELETE FROM items_fts WHERE id = ?`, item.ID); err != nil {
		return fmt.Errorf("clear fts %s: %w", item.ID, err)
	}
	if _, err := tx.Exec(`INSERT INTO items_fts (id, search_text) VALUES (?, ?)`, item.ID, searchText); err != nil {
		return fmt.Errorf("insert fts %s: %w", item.ID, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit item %s: %w", item.ID, err)
	}
	return nil
}

// SearchItemIDs 结合 FTS5 词元索引（覆盖英文前缀/多词）与 LIKE 子串匹配（覆盖中文分词与局部符号）返回命中 ID 集合。
func (r *SQLiteRepository) SearchItemIDs(query string) (map[string]bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	hits := make(map[string]bool)

	// 1. 尝试 FTS5 前缀匹配（适合英文标识符、项目名、ID 前缀）
	if ftsExpr := buildFTSQuery(q); ftsExpr != "" {
		rows, err := r.db.Query(`SELECT id FROM items_fts WHERE items_fts MATCH ?`, ftsExpr)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					hits[id] = true
				}
			}
			_ = rows.Close()
		}
	}

	// 2. 结合大小写不敏感的 LIKE 子串匹配，确保中文词组和符号子串精准命中
	tokens := strings.Fields(strings.ToLower(q))
	if len(tokens) > 0 {
		var clauses []string
		var args []any
		for _, tok := range tokens {
			clauses = append(clauses, `LOWER(search_text) LIKE ? ESCAPE '\'`)
			args = append(args, "%"+escapeLike(tok)+"%")
		}
		sqlStr := `SELECT id FROM items WHERE ` + strings.Join(clauses, ` AND `)
		rows, err := r.db.Query(sqlStr, args...)
		if err != nil {
			return nil, fmt.Errorf("search items: %w", err)
		}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				hits[id] = true
			}
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}

	return hits, nil
}

// Close 关闭底层 SQLite 连接。
func (r *SQLiteRepository) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.db == nil {
		return nil
	}
	err := r.db.Close()
	r.db = nil
	return err
}

func buildFTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	var quoted []string
	for _, f := range fields {
		clean := strings.ReplaceAll(f, `"`, `""`)
		if clean == "" {
			continue
		}
		quoted = append(quoted, `"`+clean+`"*`)
	}
	return strings.Join(quoted, " AND ")
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
