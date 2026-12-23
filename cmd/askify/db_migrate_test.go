package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDBMigrateCLIHelpAndValidation(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		err := runCLI([]string{"db", "migrate-to-postgres", "--help"}, cliIO{
			in:  strings.NewReader(""),
			out: &out,
			err: &errBuf,
		})
		if err != nil {
			t.Fatalf("expected nil error for --help, got: %v", err)
		}
		if !strings.Contains(out.String(), "askify db migrate-to-postgres") {
			t.Fatalf("expected usage text, got: %s", out.String())
		}
	})

	t.Run("missing target dsn", func(t *testing.T) {
		t.Setenv("ASKIFY_DATABASE_URL", "")
		var out, errBuf bytes.Buffer
		err := runCLI([]string{"db", "migrate-to-postgres", "--data-dir", t.TempDir()}, cliIO{
			in:  strings.NewReader(""),
			out: &out,
			err: &errBuf,
		})
		if err == nil {
			t.Fatalf("expected error when target DSN is missing")
		}
	})

	t.Run("invalid mode", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		err := runCLI([]string{
			"db", "migrate-to-postgres",
			"--data-dir", t.TempDir(),
			"--target", "postgres://127.0.0.1:5432/askify?sslmode=disable",
			"--mode", "invalid-mode",
		}, cliIO{
			in:  strings.NewReader(""),
			out: &out,
			err: &errBuf,
		})
		if err == nil || !strings.Contains(err.Error(), "invalid migration mode") {
			t.Fatalf("expected invalid migration mode error, got: %v", err)
		}
	})
}
