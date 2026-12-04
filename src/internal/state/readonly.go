package state

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

var readOnly atomic.Bool

var errReadOnly = errors.New("the app state is read-only in this run")

// SetReadOnly makes every table of the process read without writing anything: no state.db is
// created, no import runs and no JSON file is renamed. A table already imported is read from the
// existing state.db; one that is not, from its old JSON file, in memory. A write fails. For the
// debug run (--debug-anime), which reads the real data folder and may run beside a daemon of
// another version: importing there would move the JSON files out from under an older daemon
// (decisions/218).
func SetReadOnly() { readOnly.Store(true) }

// ReadOnly reports SetReadOnly: a store that writes as a side effect of a read (a fix-up of old
// records) skips that write.
func ReadOnly() bool { return readOnly.Load() }

var (
	readOnlyMu  sync.Mutex
	readOnlyDBs = map[string]*sql.DB{}
)

// openQueryOnly opens dir's existing state.db for reading; nil when there is none.
func openQueryOnly(dir string) (*sql.DB, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	readOnlyMu.Lock()
	defer readOnlyMu.Unlock()
	if db, ok := readOnlyDBs[abs]; ok {
		return db, nil
	}
	path := filepath.Join(abs, FileName)
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", FileName, err)
	}
	db.SetMaxOpenConns(1)
	if testing.Testing() {
		db.SetMaxIdleConns(0) // as in Open: Windows can't remove a t.TempDir() with an open file
	}
	readOnlyDBs[abs] = db
	return db, nil
}

// readOnlyRows is what the table holds, read without writing: its rows in state.db once imported,
// else its old JSON file parsed in memory.
func (t *Table) readOnlyRows() ([]Row, error) {
	db, err := openQueryOnly(t.dir)
	if err != nil {
		return nil, err
	}
	if db != nil {
		done, err := imported(db, t.name)
		if err != nil {
			return nil, err
		}
		if done {
			return readRows(db, t.name)
		}
	}
	var rows []Row
	if t.src.folder {
		rows, _, err = t.readFolder()
	} else {
		rows, _, err = t.readFile()
	}
	if err != nil {
		return nil, err
	}
	rows = uniqueKeys(rows)
	if t.kind == Map {
		slices.SortFunc(rows, func(a, b Row) int { return strings.Compare(a.Key, b.Key) })
	}
	return rows, nil
}
