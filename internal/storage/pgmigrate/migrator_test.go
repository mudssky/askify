package pgmigrate

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestImportCatalogIntegrity(t *testing.T) {
	cat := Catalog()
	if len(cat) != 24 {
		t.Fatalf("expected 24 whitelisted tables in importCatalog, got %d", len(cat))
	}
	seen := make(map[string]bool, len(cat))
	coreCount := 0
	wsCount := 0
	for _, spec := range cat {
		if seen[spec.Name] {
			t.Fatalf("duplicate table in catalog: %s", spec.Name)
		}
		seen[spec.Name] = true
		switch spec.Source {
		case SourceCore:
			coreCount++
		case SourceWorkspaces:
			wsCount++
		default:
			t.Fatalf("unexpected source %q for table %s", spec.Source, spec.Name)
		}
		if len(spec.PrimaryKeys) == 0 {
			t.Fatalf("table %s has no primary keys", spec.Name)
		}
		colSet := make(map[string]bool, len(spec.Columns))
		for _, col := range spec.Columns {
			if colSet[col.Name] {
				t.Fatalf("duplicate column %s.%s", spec.Name, col.Name)
			}
			colSet[col.Name] = true
		}
		for _, pk := range spec.PrimaryKeys {
			if !colSet[pk] {
				t.Fatalf("primary key %s.%s missing from column list", spec.Name, pk)
			}
		}
	}
	if coreCount != 16 || wsCount != 8 {
		t.Fatalf("expected 16 core + 8 workspace tables, got core=%d ws=%d", coreCount, wsCount)
	}
}

func TestParseMode(t *testing.T) {
	cases := []struct {
		in      string
		want    Mode
		wantErr bool
	}{
		{"", ModeEmpty, false},
		{"empty", ModeEmpty, false},
		{"UPSERT", ModeUpsert, false},
		{" replace ", ModeReplace, false},
		{"overwrite", "", true},
	}
	for _, tc := range cases {
		got, err := ParseMode(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseMode(%q) expected error, got %q", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseMode(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestConvertCellValue(t *testing.T) {
	conv := func(kind ColumnKind, raw any) (any, error) {
		return convertCellValue("test_tbl", ColumnSpec{Name: "col", Kind: kind}, raw)
	}

	// Text + NUL byte sanitization
	gotText, err := conv(ColText, "hello\x00world")
	if err != nil || gotText != "helloworld" {
		t.Fatalf("ColText NUL sanitization failed: got=%#v err=%v", gotText, err)
	}

	// Nullable text: empty -> nil
	gotNullText, err := conv(ColNullableText, "   ")
	if err != nil || gotNullText != nil {
		t.Fatalf("ColNullableText empty expected nil, got=%#v err=%v", gotNullText, err)
	}
	gotNonEmptyNullText, err := conv(ColNullableText, "union-1")
	if err != nil || gotNonEmptyNullText != "union-1" {
		t.Fatalf("ColNullableText value failed: got=%#v err=%v", gotNonEmptyNullText, err)
	}

	// Bool from integer & string
	gotBool1, err := conv(ColBool, int64(1))
	if err != nil || gotBool1 != true {
		t.Fatalf("ColBool(1) failed: got=%#v err=%v", gotBool1, err)
	}
	gotBool0, err := conv(ColBool, "0")
	if err != nil || gotBool0 != false {
		t.Fatalf("ColBool(0) failed: got=%#v err=%v", gotBool0, err)
	}

	// Int & Float
	gotInt, err := conv(ColInt, int64(42))
	if err != nil || gotInt != int64(42) {
		t.Fatalf("ColInt failed: got=%#v err=%v", gotInt, err)
	}
	gotFloat, err := conv(ColFloat, float64(3.5))
	if err != nil || gotFloat != float64(3.5) {
		t.Fatalf("ColFloat failed: got=%#v err=%v", gotFloat, err)
	}

	// Timestamp & NullableTimestamp
	gotTS, err := conv(ColTimestamp, "2026-12-23T08:00:00Z")
	if err != nil {
		t.Fatalf("ColTimestamp RFC3339 failed: %v", err)
	}
	if ts, ok := gotTS.(time.Time); !ok || ts.Year() != 2026 {
		t.Fatalf("ColTimestamp unexpected type/value: %#v", gotTS)
	}
	gotNullTS, err := conv(ColNullableTimestamp, "")
	if err != nil || gotNullTS != nil {
		t.Fatalf("ColNullableTimestamp empty expected nil, got=%#v err=%v", gotNullTS, err)
	}

	// JSON object & array defaults
	gotJSONObj, err := conv(ColJSONObject, "")
	if err != nil || gotJSONObj != "{}" {
		t.Fatalf("ColJSONObject empty expected {}, got=%#v err=%v", gotJSONObj, err)
	}
	gotJSONArr, err := conv(ColJSONArray, "")
	if err != nil || gotJSONArr != "[]" {
		t.Fatalf("ColJSONArray empty expected [], got=%#v err=%v", gotJSONArr, err)
	}
	if _, err := conv(ColJSONObject, "{not-valid-json"); err == nil {
		t.Fatalf("expected invalid JSON object to fail")
	}
}

func TestInspectSQLiteSourceFailClosed(t *testing.T) {
	ctx := context.Background()

	// 1. Unknown table must fail closed.
	badTablePath := filepath.Join(t.TempDir(), "bad_table.db")
	db, err := sql.Open("sqlite", badTablePath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY AUTOINCREMENT, version_id INTEGER);
		CREATE TABLE surprise_extra_table (id TEXT PRIMARY KEY);
	`); err != nil {
		t.Fatalf("seed bad table db: %v", err)
	}
	_ = db.Close()

	ro, err := openSQLiteReadOnly(ctx, badTablePath)
	if err != nil {
		t.Fatalf("openSQLiteReadOnly: %v", err)
	}
	defer func() { _ = ro.Close() }()
	_, err = inspectSQLiteSource(ctx, ro, SourceCore)
	if err == nil || !strings.Contains(err.Error(), "unsupported table") {
		t.Fatalf("expected unsupported table error, got: %v", err)
	}

	// 2. Unknown column on a known table must fail closed.
	badColPath := filepath.Join(t.TempDir(), "bad_col.db")
	db2, err := sql.Open("sqlite", badColPath)
	if err != nil {
		t.Fatalf("open sqlite2: %v", err)
	}
	if _, err := db2.ExecContext(ctx, `
		CREATE TABLE share_meta (key TEXT PRIMARY KEY, value TEXT, extra_unknown_col TEXT);
	`); err != nil {
		t.Fatalf("seed bad col db: %v", err)
	}
	_ = db2.Close()

	ro2, err := openSQLiteReadOnly(ctx, badColPath)
	if err != nil {
		t.Fatalf("openSQLiteReadOnly2: %v", err)
	}
	defer func() { _ = ro2.Close() }()
	_, err = inspectSQLiteSource(ctx, ro2, SourceCore)
	if err == nil || !strings.Contains(err.Error(), "unsupported column") {
		t.Fatalf("expected unsupported column error, got: %v", err)
	}

	// 3. Valid whitelisted table + ignored tables must succeed and return column metadata.
	okPath := filepath.Join(t.TempDir(), "ok.db")
	db3, err := sql.Open("sqlite", okPath)
	if err != nil {
		t.Fatalf("open sqlite3: %v", err)
	}
	if _, err := db3.ExecContext(ctx, `
		CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY AUTOINCREMENT, version_id INTEGER);
		CREATE TABLE share_meta (key TEXT PRIMARY KEY, value TEXT);
	`); err != nil {
		t.Fatalf("seed ok db: %v", err)
	}
	_ = db3.Close()

	ro3, err := openSQLiteReadOnly(ctx, okPath)
	if err != nil {
		t.Fatalf("openSQLiteReadOnly3: %v", err)
	}
	defer func() { _ = ro3.Close() }()
	tables, err := inspectSQLiteSource(ctx, ro3, SourceCore)
	if err != nil {
		t.Fatalf("expected valid db to pass inspectSQLiteSource, got: %v", err)
	}
	if len(tables) != 1 || !tables["share_meta"].Columns["key"] || !tables["share_meta"].Columns["value"] {
		t.Fatalf("unexpected inspected tables map: %#v", tables)
	}
}
