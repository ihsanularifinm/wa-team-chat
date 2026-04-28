package whatsapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"go.mau.fi/whatsmeow/store/sqlstore"
	waLog "go.mau.fi/whatsmeow/util/log"

	// Pure-Go SQLite driver (no CGO required on Windows).
	_ "modernc.org/sqlite"
)

// NewSQLStore membuat container session WhatsApp (SQLite, file-based).
//
// dbPath contoh: ./session/whatsmeow.db
// Folder akan dibuat otomatis jika belum ada.
func NewSQLStore(ctx context.Context, dbPath string, logger waLog.Logger) (*sqlstore.Container, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir session dir: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)", dbPath)
	container, err := sqlstore.New(ctx, "sqlite", dsn, logger)
	if err != nil {
		return nil, fmt.Errorf("init sqlstore: %w", err)
	}
	return container, nil
}
