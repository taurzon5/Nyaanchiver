package state

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// MigratedSuffix is what an imported JSON file is renamed with: kept as the backup of the import,
// never read again (decisions/218).
const MigratedSuffix = ".migrated"

var importMu sync.Mutex

// importOnce copies the store's old JSON into the table the first time the table is used, in one
// transaction marked in the imports table, so it never runs twice — also when the table is emptied
// later. The file is renamed <name>.migrated only after the commit. A file that can't be read or
// parsed is logged and left in place, and the table is not marked: the next start tries again, and
// until then reading the table fails as reading the corrupt file did.
func (t *Table) importOnce(db *DB) error {
	// Two stores over one table (the tests build several) must not both read and rename the file.
	importMu.Lock()
	defer importMu.Unlock()
	if done, err := imported(db.sql, t.name); err != nil || done {
		return err
	}
	var (
		rows  []Row
		moved []string
		err   error
	)
	if t.src.folder {
		rows, moved, err = t.readFolder()
	} else {
		rows, moved, err = t.readFile()
	}
	if err != nil {
		logger.Logger.Warn().Err(err).Str("path", t.src.path).Str("table", t.name).
			Msg("Failed to import the old state file; it is left in place and the import runs again at the next start")
		return err
	}
	if err := t.commitImport(db, rows); err != nil {
		return err
	}
	for _, p := range moved {
		if err := t.src.rename(p, p+MigratedSuffix); err != nil {
			logger.Logger.Warn().Err(err).Str("path", p).Msg("Imported the old state file but failed to rename it; it is no longer read")
		}
	}
	if len(moved) > 0 {
		logger.Logger.Info().Str("table", t.name).Int("count", len(rows)).Str("path", t.src.path).
			Msg("Imported the old state file into state.db")
	}
	return nil
}

func imported(q *sql.DB, name string) (bool, error) {
	var one int
	err := q.QueryRow(`SELECT 1 FROM imports WHERE name = ?`, name).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read the imports of %s: %w", FileName, err)
	}
	return true, nil
}

// commitImport writes the imported rows and the mark together. A row the table already holds wins:
// it was written by this version, after the file.
func (t *Table) commitImport(db *DB, rows []Row) error {
	rows = uniqueKeys(rows)
	tx, err := db.sql.Begin()
	if err != nil {
		return fmt.Errorf("failed to import %s: %w", t.name, err)
	}
	defer func() { _ = tx.Rollback() }()
	var one int
	switch err := tx.QueryRow(`SELECT 1 FROM imports WHERE name = ?`, t.name).Scan(&one); {
	case err == nil:
		return nil // another store over the same table imported it first
	case err != sql.ErrNoRows:
		return fmt.Errorf("failed to import %s: %w", t.name, err)
	}
	insert, err := tx.Prepare(`INSERT OR IGNORE INTO ` + quote(t.name) + ` (key, pos, body) VALUES (?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("failed to import %s: %w", t.name, err)
	}
	defer insert.Close()
	for i, r := range rows {
		pos := 0
		if t.kind == List {
			pos = i
		}
		if _, err := insert.Exec(r.Key, pos, string(r.Body)); err != nil {
			return fmt.Errorf("failed to import %s: %w", t.name, err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO imports (name, source, imported_at, rows) VALUES (?, ?, ?, ?)`,
		t.name, t.src.path, time.Now().UTC().Format(time.RFC3339), len(rows)); err != nil {
		return fmt.Errorf("failed to import %s: %w", t.name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to import %s: %w", t.name, err)
	}
	return nil
}

// readFile reads the store's old file. Missing: nothing to import (a new install). Empty: no rows,
// as the store read it.
func (t *Table) readFile() ([]Row, []string, error) {
	if t.src.path == "" {
		return nil, nil, nil
	}
	data, err := t.src.readFile(t.src.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", filepath.Base(t.src.path), err)
	}
	moved := []string{t.src.path}
	if strings.TrimSpace(string(data)) == "" {
		return nil, moved, nil
	}
	rows, err := t.src.parse(data)
	if err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", filepath.Base(t.src.path), err)
	}
	return rows, moved, nil
}

// readFolder reads each record file of the store's old folder. A file that doesn't parse is skipped
// and left in place: the stores kept in folders (the sweeps, the file lists) already skipped a
// damaged file, so it is not imported and does not hold back the others.
func (t *Table) readFolder() ([]Row, []string, error) {
	entries, err := os.ReadDir(t.src.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", filepath.Base(t.src.path), err)
	}
	var (
		rows  []Row
		moved []string
	)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		key, ok := t.src.entryKey(e.Name())
		if !ok {
			continue
		}
		p := filepath.Join(t.src.path, e.Name())
		data, err := t.src.readFile(p)
		if err == nil {
			data, err = t.src.entryBody(data)
		}
		if err != nil {
			logger.Logger.Warn().Err(err).Str("path", p).Msg("Skipped an old state file that does not parse; it is left in place")
			continue
		}
		rows = append(rows, Row{Key: key, Body: data})
		moved = append(moved, p)
	}
	slices.SortFunc(rows, func(a, b Row) int { return strings.Compare(a.Key, b.Key) })
	return rows, moved, nil
}
