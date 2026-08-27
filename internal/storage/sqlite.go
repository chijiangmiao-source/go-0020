package storage

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// SQLiteRepository persists every process aggregate and transaction boundary.
// A single writer connection makes optimistic conflicts deterministic while WAL
// keeps restart recovery independent of in-memory state.
type SQLiteRepository struct {
	db     *sql.DB
	faults FaultInjector
}

// OpenSQLite opens or creates a durable repository and applies its idempotent schema.
func OpenSQLite(path string, faults FaultInjector) (*SQLiteRepository, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, domain.NewError(domain.CodeValidation, "database_path", "database path is required")
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		directory := filepath.Dir(path)
		if directory != "." {
			if err := os.MkdirAll(directory, 0o750); err != nil {
				return nil, fmt.Errorf("create database directory: %w", err)
			}
		}
	}
	dsn := path
	if path == ":memory:" {
		dsn = "file:chamber-memory?mode=memory&cache=shared"
	}
	database, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	repository := &SQLiteRepository{db: database, faults: faults}
	if repository.faults == nil {
		repository.faults = noFaults{}
	}
	if err := repository.initialize(context.Background()); err != nil {
		_ = database.Close()
		return nil, err
	}
	return repository, nil
}

// Close flushes and closes the durable database handle.
func (s *SQLiteRepository) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *SQLiteRepository) initialize(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, sqliteSchema); err != nil {
		return fmt.Errorf("initialize sqlite schema: %w", err)
	}
	return s.db.PingContext(ctx)
}

func beginTx(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	return db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
}

func versionConflict(field, message string) error {
	return domain.NewError(domain.CodeVersionConflict, field, message)
}

func notFound(field, message string) error {
	return domain.NewError(domain.CodeNotFound, field, message)
}

func constraintError(err error, field string) error {
	if err == nil {
		return nil
	}
	text := strings.ToLower(err.Error())
	if strings.Contains(text, "constraint") || strings.Contains(text, "unique") || strings.Contains(text, "locked") || strings.Contains(text, "busy") {
		return versionConflict(field, "concurrent persistent update lost")
	}
	return err
}

func rollback(tx *sql.Tx) {
	if tx != nil {
		_ = tx.Rollback()
	}
}

func existsTx(ctx context.Context, tx *sql.Tx, query string, arguments ...any) (bool, error) {
	var marker int
	err := tx.QueryRowContext(ctx, query, arguments...).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
