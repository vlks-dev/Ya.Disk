package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store дедупликация по resource_id + revision.
type Store struct {
	db *sql.DB
}

func OpenSQLite(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	p := filepath.ToSlash(abs)
	dsn := "file:" + p + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS processed (
  resource_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  path TEXT,
  name TEXT,
  processed_at INTEGER NOT NULL,
  PRIMARY KEY (resource_id, revision)
);`)
	return err
}

func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// IsProcessed возвращает true, если пара уже успешно обработана.
func (s *Store) IsProcessed(ctx context.Context, resourceID string, revision int64) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM processed WHERE resource_id = ? AND revision = ? LIMIT 1`,
		resourceID, revision,
	).Scan(&n)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// MarkProcessed сохраняет успешную обработку.
func (s *Store) MarkProcessed(ctx context.Context, resourceID string, revision int64, path, name string) error {
	ts := time.Now().Unix()
	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO processed (resource_id, revision, path, name, processed_at)
		 VALUES (?, ?, ?, ?, ?)`,
		resourceID, revision, path, name, ts,
	)
	if err != nil {
		return fmt.Errorf("mark processed: %w", err)
	}
	return nil
}
