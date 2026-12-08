package state

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Kind is how a table keeps its records.
type Kind int

const (
	// Map: records by key, in no order of their own; read back sorted by key.
	Map Kind = iota
	// List: records in an order the store chose (the lists in the order made, the filters by
	// priority, the episodes as downloaded); read back in that order.
	List
	// Doc: one record, the whole store, under the key "". For a store whose file was one object
	// (a state struct).
	Doc
)

// Row is one record: its key and its JSON.
type Row struct {
	Key  string
	Body []byte
}

// ParseFunc turns the content of a store's old JSON file into its rows.
type ParseFunc func(data []byte) ([]Row, error)

// Table is one store's table. It opens its database and imports the store's old JSON on first use,
// so building one does no I/O and a store's constructor keeps returning no error.
type Table struct {
	dir  string
	name string
	kind Kind
	src  source

	mu        sync.Mutex
	db        *DB
	importErr error
}

// source is what a table imports once: one JSON file, or a folder of one JSON file per record.
type source struct {
	path  string
	parse ParseFunc
	// folder: path is a folder; entryKey picks the files that are records (and their keys) and
	// entryBody checks one and returns its row's JSON.
	folder    bool
	entryKey  func(name string) (string, bool)
	entryBody func(data []byte) ([]byte, error)
	readFile  func(string) ([]byte, error)
	rename    func(string, string) error
}

// ForFile is the table of the store that used to live in the JSON file at path: in the database of
// path's folder, named after the file ("releases.json" → releases), importing path once.
func ForFile(path string, kind Kind, parse ParseFunc) *Table {
	return &Table{
		dir:  filepath.Dir(path),
		name: TableName(filepath.Base(path)),
		kind: kind,
		src:  source{path: path, parse: parse, readFile: os.ReadFile, rename: os.Rename},
	}
}

// ForFolder is the table of the store that used to keep one JSON file per record in the folder dir
// (sweeps/, nyaa-files/): in the database of dir's parent, named after the folder. entryKey says
// which files are records and their key; entryBody checks one file's content and returns the row's
// JSON. Other files in the folder are left alone.
func ForFolder(dir string, entryKey func(name string) (string, bool), entryBody func(data []byte) ([]byte, error)) *Table {
	return &Table{
		dir:  filepath.Dir(dir),
		name: TableName(filepath.Base(dir)),
		kind: Map,
		src: source{path: dir, folder: true, entryKey: entryKey, entryBody: entryBody,
			readFile: os.ReadFile, rename: os.Rename},
	}
}

// InDatabaseOf moves the table to dir's database: for a store whose file sat in a subfolder of the
// data folder (browser/gathered.json).
func (t *Table) InDatabaseOf(dir string) *Table {
	t.dir = dir
	return t
}

// ReadingWith makes the import read and rename the old file through these, for a store that does
// its file I/O through an interface its tests mock (files.FileManager).
func (t *Table) ReadingWith(readFile func(string) ([]byte, error), rename func(string, string) error) *Table {
	t.src.readFile, t.src.rename = readFile, rename
	return t
}

// TableName is the table of a store file: the name without ".json", with every character that is
// not a letter, digit or underscore made an underscore.
func TableName(file string) string {
	base := strings.TrimSuffix(file, ".json")
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// Name is the table's name in the database.
func (t *Table) Name() string { return t.name }

// ready opens the database, creates the table and runs the import the first time. A failed import
// (an unreadable or corrupt file) is remembered in importErr for the process and retried at the
// next start; the database itself still opened.
func (t *Table) ready() (*DB, error) {
	if readOnly.Load() {
		return nil, errReadOnly
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.db != nil {
		return t.db, nil
	}
	db, err := Open(t.dir)
	if err != nil {
		return nil, err
	}
	create := `CREATE TABLE IF NOT EXISTS ` + quote(t.name) +
		` (key TEXT PRIMARY KEY, pos INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL)`
	if _, err := db.sql.Exec(create); err != nil {
		return nil, fmt.Errorf("failed to create the %s table: %w", t.name, err)
	}
	t.importErr = t.importOnce(db)
	t.db = db
	return db, nil
}

// readable is ready plus the import's outcome: reading a table whose old file failed to import
// fails the way reading that corrupt file failed before.
func (t *Table) readable() (*DB, error) {
	db, err := t.ready()
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return db, t.importErr
}

// Rows is every record, in the table's order (Map: by key; List: the saved order).
func (t *Table) Rows() ([]Row, error) {
	if readOnly.Load() {
		return t.readOnlyRows()
	}
	db, err := t.readable()
	if err != nil {
		return nil, err
	}
	return readRows(db.sql, t.name)
}

// Doc is a Doc table's record; nil when none was saved.
func (t *Table) Doc() ([]byte, error) {
	body, _, err := t.Get("")
	return body, err
}

// SaveDoc writes a Doc table's record.
func (t *Table) SaveDoc(body []byte) error {
	return t.Save([]Row{{Key: "", Body: body}})
}

// Get is one record's JSON; false when the key has none.
func (t *Table) Get(key string) ([]byte, bool, error) {
	if readOnly.Load() {
		rows, err := t.readOnlyRows()
		for _, r := range rows {
			if r.Key == key {
				return r.Body, true, err
			}
		}
		return nil, false, err
	}
	db, err := t.readable()
	if err != nil {
		return nil, false, err
	}
	var body string
	err = db.sql.QueryRow(`SELECT body FROM `+quote(t.name)+` WHERE key = ?`, key).Scan(&body)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed to read %s: %w", t.name, err)
	}
	return []byte(body), true, nil
}

// Keys is every record's key, sorted.
func (t *Table) Keys() ([]string, error) {
	if readOnly.Load() {
		rows, err := t.readOnlyRows()
		keys := make([]string, 0, len(rows))
		for _, r := range rows {
			keys = append(keys, r.Key)
		}
		slices.Sort(keys)
		return keys, err
	}
	db, err := t.readable()
	if err != nil {
		return nil, err
	}
	res, err := db.sql.Query(`SELECT key FROM ` + quote(t.name) + ` ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", t.name, err)
	}
	defer res.Close()
	var out []string
	for res.Next() {
		var k string
		if err := res.Scan(&k); err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", t.name, err)
		}
		out = append(out, k)
	}
	return out, res.Err()
}

// Put writes one record of a Map table.
func (t *Table) Put(key string, body []byte) error {
	db, err := t.ready()
	if err != nil {
		return err
	}
	_, err = db.sql.Exec(`INSERT INTO `+quote(t.name)+` (key, pos, body) VALUES (?, 0, ?)
		ON CONFLICT(key) DO UPDATE SET body = excluded.body`, key, string(body))
	if err != nil {
		return fmt.Errorf("failed to write %s: %w", t.name, err)
	}
	return nil
}

// Delete removes these records, in one transaction.
func (t *Table) Delete(keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	db, err := t.ready()
	if err != nil {
		return err
	}
	tx, err := db.sql.Begin()
	if err != nil {
		return fmt.Errorf("failed to write %s: %w", t.name, err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, k := range keys {
		if _, err := tx.Exec(`DELETE FROM `+quote(t.name)+` WHERE key = ?`, k); err != nil {
			return fmt.Errorf("failed to write %s: %w", t.name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to write %s: %w", t.name, err)
	}
	return nil
}

type storedRow struct {
	pos  int64
	body string
}

// Save makes the table hold exactly rows, in one transaction: a row whose JSON (or, in a List,
// place) changed is written, a row no longer in rows is deleted, every other row is left alone.
// That is the store's old "rewrite the whole file", without rewriting what did not change.
//
// A key that repeats in rows (records from before their ids were unique) gets "#2", "#3"… so no
// record is lost.
func (t *Table) Save(rows []Row) error {
	return SaveTogether(TableRows{Table: t, Rows: rows})
}

// TableRows is one table's part of a SaveTogether.
type TableRows struct {
	Table *Table
	Rows  []Row
}

// SaveTogether is Save for several tables of one database in one transaction: afterwards every
// table holds its rows, or none changed. For records and a mark saying what they are, which must
// never be read apart (the anime-id migration's moved records and its mark, decisions/263).
func SaveTogether(saves ...TableRows) error {
	if len(saves) == 0 {
		return nil
	}
	names := make([]string, len(saves))
	var db *DB
	for i, s := range saves {
		names[i] = s.Table.name
		got, err := s.Table.ready()
		if err != nil {
			return err
		}
		if db != nil && got != db {
			return fmt.Errorf("%s and %s are not in one database", names[0], names[i])
		}
		db = got
	}
	what := strings.Join(names, ", ")
	tx, err := db.sql.Begin()
	if err != nil {
		return fmt.Errorf("failed to write %s: %w", what, err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, s := range saves {
		if err := s.Table.saveIn(tx, s.Rows); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to write %s: %w", what, err)
	}
	return nil
}

// saveIn is Save's work inside tx.
func (t *Table) saveIn(tx *sql.Tx, rows []Row) error {
	rows = uniqueKeys(rows)
	existing, err := t.storedRows(tx)
	if err != nil {
		return err
	}
	upsert, err := tx.Prepare(`INSERT INTO ` + quote(t.name) + ` (key, pos, body) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET pos = excluded.pos, body = excluded.body`)
	if err != nil {
		return fmt.Errorf("failed to write %s: %w", t.name, err)
	}
	defer upsert.Close()

	keep := make(map[string]bool, len(rows))
	last := int64(-1)
	for _, r := range rows {
		keep[r.Key] = true
		cur, had := existing[r.Key]
		pos := int64(0)
		if t.kind == List {
			pos = nextPos(cur.pos, had, last)
			last = pos
		}
		if had && cur.pos == pos && cur.body == string(r.Body) {
			continue
		}
		if _, err := upsert.Exec(r.Key, pos, string(r.Body)); err != nil {
			return fmt.Errorf("failed to write %s: %w", t.name, err)
		}
	}
	for k := range existing {
		if keep[k] {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM `+quote(t.name)+` WHERE key = ?`, k); err != nil {
			return fmt.Errorf("failed to write %s: %w", t.name, err)
		}
	}
	return nil
}

// nextPos is a List row's position: the one it has while that still comes after the previous
// row's, else the next free one. Positions may have gaps, so a removal or an append moves no other
// row; only a reorder renumbers the rows it passes.
func nextPos(cur int64, had bool, last int64) int64 {
	if had && cur > last {
		return cur
	}
	return last + 1
}

func (t *Table) storedRows(tx *sql.Tx) (map[string]storedRow, error) {
	res, err := tx.Query(`SELECT key, pos, body FROM ` + quote(t.name))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", t.name, err)
	}
	defer res.Close()
	out := map[string]storedRow{}
	for res.Next() {
		var k string
		var r storedRow
		if err := res.Scan(&k, &r.pos, &r.body); err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", t.name, err)
		}
		out[k] = r
	}
	return out, res.Err()
}

func uniqueKeys(rows []Row) []Row {
	seen := make(map[string]int, len(rows))
	var out []Row
	for i, r := range rows {
		seen[r.Key]++
		if seen[r.Key] == 1 {
			continue
		}
		if out == nil {
			out = append([]Row(nil), rows...)
		}
		n := seen[r.Key]
		key := fmt.Sprintf("%s#%d", r.Key, n)
		for seen[key] > 0 {
			n++
			key = fmt.Sprintf("%s#%d", r.Key, n)
		}
		seen[key] = 1
		out[i].Key = key
	}
	if out == nil {
		return rows
	}
	return out
}
