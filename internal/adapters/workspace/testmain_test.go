package workspace

import (
	"os"
	"testing"

	sqlitestorage "github.com/mudssky/askify/internal/storage/sqlite"
)

func TestMain(m *testing.M) {
	sqlitestorage.EnableFastTestMode()
	os.Exit(m.Run())
}
