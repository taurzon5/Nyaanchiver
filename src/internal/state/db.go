// Package state is the app's persistent state: one SQLite database per data folder (state.db),
// one table per store, one row per record, each imported once from the JSON file the store used
// to write (decisions/218). config.json is not in it: it stays a file the user can read and edit.
package state

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	_ "modernc.org/sqlite"
)

// FileName is the database's file in the data folder. SQLite keeps state.db-wal and state.db-shm
// next to it while it is open.
const FileName = "state.db"

// schemaVersion is the layout of the database's own tables (schema_version, imports). Every store
// table has the same shape and is created on first use, so adding a store needs no new version.
const schemaVersion = 1

// DB is one data folder's database, shared by every store of that folder.
type DB struct {
	sql *sql.DB
	dir string
}

var (
	openMu sync.Mutex
	opened = map[string]*DB{}
)

// Open returns dir's database, opening (and creating) it the first time. The same folder always
// gets the same *DB: every store of the process shares one connection, so two stores never wait on
// each other's locks, and each test's t.TempDir() gets its own.
func Open(dir string) (*DB, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve the state folder: %w", err)
	}
	openMu.Lock()
	defer openMu.Unlock()
	if db, ok := opened[abs]; ok {
		return db, nil
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create the state folder: %w", err)
	}
	dsn := filepath.Join(abs, FileName) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", FileName, err)
	}
	// One connection: the stores' transactions run one after another inside the process, so none
	// fails with SQLITE_BUSY; busy_timeout covers another process (the CLI's report) reading.
	conn.SetMaxOpenConns(1)
	if testing.Testing() {
		// No idle connection under go test: an open file would keep Windows from removing the
		// test's t.TempDir().
		conn.SetMaxIdleConns(0)
	}
	db := &DB{sql: conn, dir: abs}
	if err := db.migrate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	opened[abs] = db
	return db, nil
}

// Existing is dir's database when dir already has one, without creating it: the bug report reads
// the state of an install that may never have run this version.
func Existing(dir string) (*DB, bool, error) {
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	db, err := Open(dir)
	if err != nil {
		return nil, false, err
	}
	return db, true, nil
}

func (db *DB) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS imports (name TEXT PRIMARY KEY, source TEXT NOT NULL, imported_at TEXT NOT NULL, rows INTEGER NOT NULL)`,
	}
	for _, s := range stmts {
		if _, err := db.sql.Exec(s); err != nil {
			return fmt.Errorf("failed to prepare %s: %w", FileName, err)
		}
	}
	var version int
	err := db.sql.QueryRow(`SELECT version FROM schema_version`).Scan(&version)
	switch {
	case err == sql.ErrNoRows:
		if _, err := db.sql.Exec(`INSERT INTO schema_version (version) VALUES (?)`, schemaVersion); err != nil {
			return fmt.Errorf("failed to stamp %s: %w", FileName, err)
		}
	case err != nil:
		return fmt.Errorf("failed to read the version of %s: %w", FileName, err)
	}
	return nil
}

// Imported reports whether the table name imported its old file (or found none to import): from
// then on the file, if one shows up again, is not the table's.
func (db *DB) Imported(name string) (bool, error) {
	return imported(db.sql, name)
}

// Rows reads every row of the table name, in the order its store keeps them; false when the table
// was never created. For readers outside the stores (the bug report).
func (db *DB) Rows(name string) ([]Row, bool, error) {
	var found int
	if err := db.sql.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&found); err != nil {
		return nil, false, err
	}
	if found == 0 {
		return nil, false, nil
	}
	rows, err := readRows(db.sql, name)
	return rows, true, err
}

func readRows(q querier, name string) ([]Row, error) {
	res, err := q.Query(`SELECT key, body FROM ` + quote(name) + ` ORDER BY pos, key`)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", name, err)
	}
	defer res.Close()
	var out []Row
	for res.Next() {
		var r Row
		var body string
		if err := res.Scan(&r.Key, &body); err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", name, err)
		}
		r.Body = []byte(body)
		out = append(out, r)
	}
	if err := res.Err(); err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", name, err)
	}
	return out, nil
}

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// quote makes name a SQL identifier. Table names come from the stores' file names, never from a
// request, but a dash ("nyaa-files") is not a bare identifier.
func quote(name string) string {
	return `"` + name + `"`
}

// SnapshotTo writes a consistent copy of the whole database to dest, which must not exist yet: a
// backup reads it while the daemon keeps writing (decisions/261). VACUUM INTO takes the copy inside
// one read transaction, so the WAL's pending pages are in it and the live file is never touched.
func (db *DB) SnapshotTo(dest string) error {
	if _, err := db.sql.Exec(`VACUUM INTO ?`, dest); err != nil {
		return fmt.Errorf("failed to copy %s: %w", FileName, err)
	}
	return nil
}

// ContentHash sums every row of every store table but skip's, in key order: a backup's
// fingerprint, which must not change when only a cache does (decisions/261). It reads the whole
// database, so the backup schedule asks it at most once per interval.
func (db *DB) ContentHash(skip []string) (string, error) {
	skipped := map[string]bool{"schema_version": true, "imports": true}
	for _, s := range skip {
		skipped[s] = true
	}
	rows, err := db.sql.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return "", err
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return "", err
		}
		if !skipped[name] {
			tables = append(tables, name)
		}
	}
	rows.Close()
	h := sha256.New()
	for _, table := range tables {
		fmt.Fprintf(h, "table %s\n", table)
		r, err := db.sql.Query(`SELECT key, pos, body FROM ` + quote(table) + ` ORDER BY key`)
		if err != nil {
			return "", err
		}
		for r.Next() {
			var key, body string
			var pos int64
			if err := r.Scan(&key, &pos, &body); err != nil {
				r.Close()
				return "", err
			}
			fmt.Fprintf(h, "%d:%s:%d:%d:%s\n", len(key), key, pos, len(body), body)
		}
		r.Close()
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Close closes dir's database and forgets it, so its file can be replaced (the CLI's restore, with
// the daemon stopped; Windows refuses to rename an open file).
func Close(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	openMu.Lock()
	defer openMu.Unlock()
	db, ok := opened[abs]
	if !ok {
		return nil
	}
	delete(opened, abs)
	return db.sql.Close()
}
