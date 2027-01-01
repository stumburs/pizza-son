// Package storage owns the SQLite database, its schema migrations and all
// database queries. Other packages should depend on small interfaces exposed
// by this package rather than on database/sql directly.
package storage

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

// DB wraps the single SQLite database connection pool.
type DB struct {
	path string
	sql  *sql.DB
	q    *Queries
}

// Open opens the SQLite database at path, applies pending migrations and
// verifies the required connection pragmas. The parent directory is created if
// it does not exist.
func Open(path string) (*DB, error) {
	if path == "" {
		return nil, fmt.Errorf("database path is required")
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	sqlDB, err := sql.Open("sqlite", dsn(absPath))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// Start with a single connection. SQLite serialises writers anyway and a
	// single connection keeps pragmas and transaction behavior predictable.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(0)

	db := &DB{path: absPath, sql: sqlDB, q: New(sqlDB)}
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	if err := db.verifyPragmas(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := db.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return db, nil
}

func dsn(absPath string) string {
	// Use an absolute file URI. On Windows "C:/..." needs a leading slash to
	// become file:///C:/... rather than file:C:/... (whose authority is invalid).
	slashPath := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	u := url.URL{Scheme: "file", Path: slashPath}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	u.RawQuery = q.Encode()
	return u.String()
}

func (db *DB) verifyPragmas() error {
	var journal string
	if err := db.sql.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		return fmt.Errorf("read journal_mode: %w", err)
	}
	if journal != "wal" {
		return fmt.Errorf("journal_mode = %q, want wal", journal)
	}

	var busy int
	if err := db.sql.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil {
		return fmt.Errorf("read busy_timeout: %w", err)
	}
	if busy != 5000 {
		return fmt.Errorf("busy_timeout = %d, want 5000", busy)
	}

	var fk int
	if err := db.sql.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		return fmt.Errorf("read foreign_keys: %w", err)
	}
	if fk != 1 {
		return fmt.Errorf("foreign_keys = %d, want 1", fk)
	}
	return nil
}

func (db *DB) migrate() error {
	fsys, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("open migrations: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.sql, fsys, goose.WithLogger(goose.NopLogger()))
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// Path returns the absolute path of the database file.
func (db *DB) Path() string {
	return db.path
}

// SQL returns the underlying database handle for code within the storage
// package or tests. Prefer storage package methods from other packages.
func (db *DB) SQL() *sql.DB {
	return db.sql
}

// Close closes the database connection.
func (db *DB) Close() error {
	if db == nil || db.sql == nil {
		return nil
	}
	return db.sql.Close()
}
