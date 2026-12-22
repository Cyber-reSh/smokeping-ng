// Package store keeps targets, checks and measurement rounds in SQLite.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/brightcolor/spng/internal/apperr"
	_ "modernc.org/sqlite" // registers the "sqlite" driver (pure Go)
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Errors that callers compare with errors.Is. The concrete errors carry a message that names the item.
var (
	ErrDuplicateName = apperr.New("duplicate_name", "An item with this name already exists in the folder.", "Choose another name.")
	ErrCycle         = apperr.New("cycle", "A folder cannot be moved into itself or one of its subfolders.", "Choose another destination.")
	ErrNotFound      = apperr.New("not_found", "The item does not exist.", "Reload the page; it may have been deleted.")
)

// Store is the SQLite-backed storage.
type Store struct {
	db *sql.DB
	// pathSync lets one sync of the path rows run at a time, so two of them cannot create the same row.
	pathSync sync.Mutex
}

// Open opens (and creates) the database at path and applies pending migrations.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, apperr.New("store_path_missing", "No database path was given.", "Set the setting data.dir to a writable folder.")
	}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	// Every transaction takes the write lock at its start and waits for it up to busy_timeout. One that began by
	// reading would fail at once when another connection wrote before its own first change.
	q.Set("_txlock", "immediate")
	dsn := "file:" + filepath.ToSlash(path) + "?" + q.Encode()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, openError(path, err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, openError(path, err)
	}
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.fillPublicIDs(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func openError(path string, err error) error {
	return apperr.New("store_open_failed",
		fmt.Sprintf("The database file %q could not be opened: %v.", path, err),
		"Check that the folder exists and is writable by the user running Smokeping-ng (setting data.dir).")
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// SetConnections sets how many connections to the database stay open and are used at the same time. They stay
// open between requests: a new connection reads the whole schema before its first query, which costs more than
// the query of a page. A value below one changes nothing.
func (s *Store) SetConnections(n int) {
	if n < 1 {
		return
	}
	// The idle limit goes up first and down last, so no connection is closed in between.
	s.db.SetMaxIdleConns(n)
	s.db.SetMaxOpenConns(n)
}

// DB exposes the connection to sibling packages of this module (users, sessions).
func (s *Store) DB() *sql.DB { return s.db }

// migrate applies the embedded SQL files in name order. PRAGMA user_version stores how many were applied.
func (s *Store) migrate(ctx context.Context) error {
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)

	var applied int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&applied); err != nil {
		return err
	}
	for i, name := range names {
		if i < applied {
			continue
		}
		body, err := migrationFiles.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return apperr.New("migration_failed",
				fmt.Sprintf("The database upgrade step %s failed: %v.", name, err),
				"Restore the database from a backup, or report this problem with the message above.")
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// isUnique reports whether err is a violated UNIQUE constraint.
func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// nullID maps the root (0) to a NULL parent.
func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// CopyTo writes a complete, consistent copy of the database to a new file while the server keeps working.
func (s *Store) CopyTo(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", filepath.ToSlash(path))
	return err
}
