package state

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestOpenSharesOneDatabasePerFolder(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	dbA, err := Open(a)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Open(filepath.Join(a, "sub", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if dbA != again {
		t.Error("the same folder opened twice gave two databases")
	}
	dbB, err := Open(b)
	if err != nil {
		t.Fatal(err)
	}
	if dbA == dbB {
		t.Error("two folders share a database")
	}
	if _, err := os.Stat(filepath.Join(a, FileName)); err != nil {
		t.Errorf("state.db not created: %v", err)
	}
	var mode string
	if err := dbA.sql.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal_mode = %q, %v; want wal", mode, err)
	}
	var version int
	if err := dbA.sql.QueryRow(`SELECT version FROM schema_version`).Scan(&version); err != nil || version != schemaVersion {
		t.Errorf("schema version = %d, %v", version, err)
	}
}

func TestExistingDoesNotCreateADatabase(t *testing.T) {
	dir := t.TempDir()
	if _, ok, err := Existing(dir); ok || err != nil {
		t.Fatalf("Existing on an empty folder = %v, %v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); !os.IsNotExist(err) {
		t.Fatalf("Existing created state.db: %v", err)
	}
	tbl := ForFile(filepath.Join(dir, "things.json"), Map, nil)
	if err := tbl.Put("a", []byte(`1`)); err != nil {
		t.Fatal(err)
	}
	db, ok, err := Existing(dir)
	if !ok || err != nil {
		t.Fatalf("Existing = %v, %v", ok, err)
	}
	rows, found, err := db.Rows("things")
	if err != nil || !found || len(rows) != 1 {
		t.Errorf("Rows(things) = %v, %v, %v", rows, found, err)
	}
	if _, found, _ := db.Rows("nothing"); found {
		t.Error("Rows of a table never created reports found")
	}
}

// writes counts the inserts and updates the table receives, through triggers: what Save left
// alone was not rewritten.
func writes(t *testing.T, tbl *Table) func() int {
	t.Helper()
	db, err := tbl.ready()
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS writes (n INTEGER NOT NULL)`,
		`INSERT INTO writes (n) VALUES (0)`,
		`CREATE TRIGGER ` + tbl.name + `_ins AFTER INSERT ON ` + quote(tbl.name) + ` BEGIN UPDATE writes SET n = n + 1; END`,
		`CREATE TRIGGER ` + tbl.name + `_upd AFTER UPDATE ON ` + quote(tbl.name) + ` BEGIN UPDATE writes SET n = n + 1; END`,
	}
	for _, s := range stmts {
		if _, err := db.sql.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return func() int {
		var n int
		if err := db.sql.QueryRow(`SELECT n FROM writes`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		_, _ = db.sql.Exec(`UPDATE writes SET n = 0`)
		return n
	}
}

func rowsOf(pairs ...string) []Row {
	var out []Row
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, Row{Key: pairs[i], Body: []byte(pairs[i+1])})
	}
	return out
}

func keysOf(rows []Row) string {
	var ks []string
	for _, r := range rows {
		ks = append(ks, r.Key+"="+string(r.Body))
	}
	return strings.Join(ks, " ")
}

func TestSaveWritesOnlyWhatChanged(t *testing.T) {
	tbl := ForFile(filepath.Join(t.TempDir(), "map.json"), Map, nil)
	count := writes(t, tbl)
	if err := tbl.Save(rowsOf("a", `1`, "b", `2`, "c", `3`)); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 3 {
		t.Errorf("first save wrote %d rows, want 3", n)
	}
	if err := tbl.Save(rowsOf("a", `1`, "b", `20`, "d", `4`)); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Errorf("second save wrote %d rows, want 2 (b changed, d new)", n)
	}
	got, err := tbl.Rows()
	if err != nil {
		t.Fatal(err)
	}
	if keysOf(got) != "a=1 b=20 d=4" {
		t.Errorf("rows = %s", keysOf(got))
	}
}

func TestListKeepsOrderAndMovesNoRowOnRemoveOrAppend(t *testing.T) {
	tbl := ForFile(filepath.Join(t.TempDir(), "list.json"), List, nil)
	count := writes(t, tbl)
	if err := tbl.Save(rowsOf("z", `1`, "a", `2`, "m", `3`)); err != nil {
		t.Fatal(err)
	}
	count()
	if err := tbl.Save(rowsOf("a", `2`, "m", `3`, "b", `4`)); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Errorf("removing the first row and appending one wrote %d rows, want 1", n)
	}
	got, _ := tbl.Rows()
	if keysOf(got) != "a=2 m=3 b=4" {
		t.Errorf("rows = %s", keysOf(got))
	}
	if err := tbl.Save(rowsOf("b", `4`, "a", `2`, "m", `3`)); err != nil {
		t.Fatal(err)
	}
	got, _ = tbl.Rows()
	if keysOf(got) != "b=4 a=2 m=3" {
		t.Errorf("reordered rows = %s", keysOf(got))
	}
}

func TestSaveIsOneTransaction(t *testing.T) {
	tbl := ForFile(filepath.Join(t.TempDir(), "atomic.json"), Map, nil)
	if err := tbl.Save(rowsOf("a", `1`, "b", `2`)); err != nil {
		t.Fatal(err)
	}
	db, _ := tbl.ready()
	if _, err := db.sql.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON atomic WHEN NEW.body = '"bad"'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	err := tbl.Save(rowsOf("a", `10`, "c", `"bad"`))
	if err == nil {
		t.Fatal("Save with a refused row succeeded")
	}
	got, _ := tbl.Rows()
	if keysOf(got) != "a=1 b=2" {
		t.Errorf("a failed save left %s; want the table unchanged", keysOf(got))
	}
}

// Two tables saved together change together: a row the second refuses leaves the first as it was
// (decisions/263).
func TestSaveTogetherIsOneTransaction(t *testing.T) {
	dir := t.TempDir()
	records := ForFile(filepath.Join(dir, "records.json"), Map, nil)
	mark := ForFile(filepath.Join(dir, "mark.json"), Doc, nil)
	if err := SaveTogether(TableRows{records, rowsOf("a", `1`)}, TableRows{mark, rowsOf("", `{"n":1}`)}); err != nil {
		t.Fatal(err)
	}
	db, _ := mark.ready()
	if _, err := db.sql.Exec(`CREATE TRIGGER refuse_mark BEFORE UPDATE ON mark WHEN NEW.body = '"bad"'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	if err := SaveTogether(TableRows{records, rowsOf("a", `2`, "b", `3`)}, TableRows{mark, rowsOf("", `"bad"`)}); err == nil {
		t.Fatal("a save the second table refused succeeded")
	}
	if got, _ := records.Rows(); keysOf(got) != "a=1" {
		t.Errorf("the first table after a refused save together = %s; want a=1", keysOf(got))
	}
	if body, _ := mark.Doc(); string(body) != `{"n":1}` {
		t.Errorf("the mark after a refused save together = %s", body)
	}

	elsewhere := ForFile(filepath.Join(t.TempDir(), "other.json"), Map, nil)
	if err := SaveTogether(TableRows{records, rowsOf("a", `5`)}, TableRows{elsewhere, rowsOf("x", `1`)}); err == nil {
		t.Error("tables of two databases were saved together")
	}
	if got, _ := records.Rows(); keysOf(got) != "a=1" {
		t.Errorf("a save together across two databases wrote %s", keysOf(got))
	}
}

func TestDocIsOneRow(t *testing.T) {
	tbl := ForFile(filepath.Join(t.TempDir(), "doc.json"), Doc, nil)
	if body, err := tbl.Doc(); body != nil || err != nil {
		t.Fatalf("empty doc = %q, %v", body, err)
	}
	for _, v := range []string{`{"a":1}`, `{"a":2}`} {
		if err := tbl.SaveDoc([]byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	rows, _ := tbl.Rows()
	if len(rows) != 1 || rows[0].Key != "" || string(rows[0].Body) != `{"a":2}` {
		t.Errorf("doc rows = %v", keysOf(rows))
	}
}

func TestRepeatedKeysAreKept(t *testing.T) {
	tbl := ForFile(filepath.Join(t.TempDir(), "dups.json"), List, nil)
	if err := tbl.Save(rowsOf("a", `1`, "a", `2`, "a#2", `3`)); err != nil {
		t.Fatal(err)
	}
	rows, _ := tbl.Rows()
	if len(rows) != 3 || string(rows[0].Body) != `1` || string(rows[1].Body) != `2` || string(rows[2].Body) != `3` {
		t.Errorf("rows = %s", keysOf(rows))
	}
}

func TestPutGetDeleteKeys(t *testing.T) {
	tbl := ForFile(filepath.Join(t.TempDir(), "kv.json"), Map, nil)
	for i := 3; i >= 1; i-- {
		if err := tbl.Put(strconv.Itoa(i), []byte(strconv.Itoa(i*10))); err != nil {
			t.Fatal(err)
		}
	}
	if err := tbl.Put("2", []byte(`21`)); err != nil {
		t.Fatal(err)
	}
	if body, ok, err := tbl.Get("2"); !ok || err != nil || string(body) != "21" {
		t.Errorf("Get(2) = %q, %v, %v", body, ok, err)
	}
	if err := tbl.Delete("1", "3"); err != nil {
		t.Fatal(err)
	}
	keys, _ := tbl.Keys()
	if strings.Join(keys, ",") != "2" {
		t.Errorf("keys = %v", keys)
	}
	if _, ok, _ := tbl.Get("1"); ok {
		t.Error("deleted key still there")
	}
}

func parseNumbers(data []byte) ([]Row, error) {
	return ParseList(IndexKey[int])(data)
}

func TestImportRunsOnceAndKeepsTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "numbers.json")
	if err := os.WriteFile(path, []byte(`[5, 6, 7]`), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, err := ForFile(path, List, parseNumbers).Rows()
	if err != nil {
		t.Fatal(err)
	}
	if keysOf(rows) != "0=5 1=6 2=7" {
		t.Errorf("imported rows = %s", keysOf(rows))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the imported file is still there: %v", err)
	}
	if data, err := os.ReadFile(path + MigratedSuffix); err != nil || string(data) != `[5, 6, 7]` {
		t.Errorf("backup = %q, %v", data, err)
	}

	// Emptied, then a JSON file shows up again (an older version ran): not imported a second time.
	tbl := ForFile(path, List, parseNumbers)
	if err := tbl.Save(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`[1]`), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, err = ForFile(path, List, parseNumbers).Rows()
	if err != nil || len(rows) != 0 {
		t.Errorf("rows after a second file = %s, %v; want none", keysOf(rows), err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the file written after the import was touched: %v", err)
	}
}

func TestImportOfAMissingFileMarksTheTable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fresh.json")
	if rows, err := ForFile(path, List, parseNumbers).Rows(); err != nil || len(rows) != 0 {
		t.Fatalf("fresh table = %v, %v", rows, err)
	}
	db, _ := Open(dir)
	if done, _ := imported(db.sql, "fresh"); !done {
		t.Error("a table with no old file is not marked imported")
	}
}

func TestCorruptFileIsLeftInPlaceAndNotMarked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(path, []byte(`[1, 2`), 0o644); err != nil {
		t.Fatal(err)
	}
	tbl := ForFile(path, List, parseNumbers)
	if _, err := tbl.Rows(); err == nil || !strings.Contains(err.Error(), "parse broken.json") {
		t.Errorf("Rows of a corrupt import = %v; want the parse error", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the corrupt file was moved: %v", err)
	}
	if _, err := os.Stat(path + MigratedSuffix); !os.IsNotExist(err) {
		t.Errorf("a corrupt file got a backup: %v", err)
	}
	db, _ := Open(dir)
	if done, _ := imported(db.sql, "broken"); done {
		t.Error("a failed import marked the table")
	}

	// Fixed by hand: the next start imports it.
	if err := os.WriteFile(path, []byte(`[1, 2]`), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, err := ForFile(path, List, parseNumbers).Rows()
	if err != nil || keysOf(rows) != "0=1 1=2" {
		t.Errorf("rows after the fix = %s, %v", keysOf(rows), err)
	}
}

func TestImportFailureIsNotSilent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unreadable.json")
	tbl := ForFile(path, List, parseNumbers).ReadingWith(
		func(string) ([]byte, error) { return nil, errors.New("disk on fire") },
		os.Rename)
	if _, err := tbl.Rows(); err == nil || !strings.Contains(err.Error(), "disk on fire") {
		t.Errorf("Rows = %v; want the read error", err)
	}
	// Writing still works: a store that starts empty on a bad file keeps saving.
	if err := tbl.Save(rowsOf("0", `1`)); err != nil {
		t.Errorf("Save after a failed import = %v", err)
	}
}

func TestImportOfAFolder(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "per-record")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"1.json":    `{"n":1}`,
		"2.json":    `{"n":2}`,
		"3.json":    `{"n":`, // damaged: skipped, left in place
		"1.torrent": `binary`,
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keyOf := func(name string) (string, bool) {
		id, ok := strings.CutSuffix(name, ".json")
		return id, ok
	}
	body := func(data []byte) ([]byte, error) {
		rows, err := ParseDoc[map[string]int]()(data)
		if err != nil {
			return nil, err
		}
		return rows[0].Body, nil
	}
	tbl := ForFolder(folder, keyOf, body)
	if tbl.Name() != "per_record" {
		t.Errorf("table name = %q", tbl.Name())
	}
	rows, err := tbl.Rows()
	if err != nil {
		t.Fatal(err)
	}
	if keysOf(rows) != `1={"n":1} 2={"n":2}` {
		t.Errorf("rows = %s", keysOf(rows))
	}
	for name, want := range map[string]bool{"1.json.migrated": true, "2.json.migrated": true, "3.json": true, "1.torrent": true, "1.json": false} {
		_, err := os.Stat(filepath.Join(folder, name))
		if (err == nil) != want {
			t.Errorf("%s exists = %v, want %v", name, err == nil, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Errorf("the folder's table is not in its parent's database: %v", err)
	}
}

// The debug run reads the real data folder beside a daemon that may be of another version: it
// must neither create state.db nor import (and rename) a JSON file.
func TestReadOnlyNeverWrites(t *testing.T) {
	importedDir, freshDir := t.TempDir(), t.TempDir()
	if err := ForFile(filepath.Join(importedDir, "numbers.json"), List, parseNumbers).Save(rowsOf("a", `1`)); err != nil {
		t.Fatal(err)
	}
	freshPath := filepath.Join(freshDir, "numbers.json")
	if err := os.WriteFile(freshPath, []byte(`[3, 4]`), 0o644); err != nil {
		t.Fatal(err)
	}

	readOnly.Store(true)
	defer readOnly.Store(false)

	rows, err := ForFile(filepath.Join(importedDir, "numbers.json"), List, parseNumbers).Rows()
	if err != nil || keysOf(rows) != "a=1" {
		t.Errorf("imported table read-only = %s, %v", keysOf(rows), err)
	}
	fresh := ForFile(freshPath, List, parseNumbers)
	rows, err = fresh.Rows()
	if err != nil || keysOf(rows) != "0=3 1=4" {
		t.Errorf("not-imported table read-only = %s, %v; want the JSON file's records", keysOf(rows), err)
	}
	if body, ok, err := fresh.Get("1"); !ok || err != nil || string(body) != "4" {
		t.Errorf("Get read-only = %q, %v, %v", body, ok, err)
	}
	if err := fresh.Save(rowsOf("0", `9`)); err == nil {
		t.Error("a write in read-only mode succeeded")
	}
	if _, err := os.Stat(filepath.Join(freshDir, FileName)); !os.IsNotExist(err) {
		t.Errorf("read-only created state.db: %v", err)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Errorf("read-only moved the JSON file: %v", err)
	}
}

func TestCodecRoundTrips(t *testing.T) {
	m := map[int]string{3: "c", 1: "a"}
	rows, err := EncodeMap(m, IntKey)
	if err != nil {
		t.Fatal(err)
	}
	if keysOf(rows) != `1="a" 3="c"` {
		t.Errorf("rows = %s", keysOf(rows))
	}
	back, err := DecodeMap[int, string](rows, ParseIntKey)
	if err != nil || len(back) != 2 || back[3] != "c" {
		t.Errorf("DecodeMap = %v, %v", back, err)
	}
	list, err := Decode[string](rows)
	if err != nil || strings.Join(list, ",") != "a,c" {
		t.Errorf("Decode = %v, %v", list, err)
	}
}

// A snapshot holds what was written, WAL included, and leaves the live database as it was.
func TestSnapshotTo(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.Exec(`CREATE TABLE things (name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.Exec(`INSERT INTO things VALUES ('kept')`); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "copy.db")
	if err := db.SnapshotTo(dest); err != nil {
		t.Fatal(err)
	}
	copyDB, err := sql.Open("sqlite", dest)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var name string
	if err := copyDB.QueryRow(`SELECT name FROM things`).Scan(&name); err != nil || name != "kept" {
		t.Errorf("snapshot row %q, err %v", name, err)
	}
	if err := db.SnapshotTo(dest); err == nil {
		t.Error("a snapshot over an existing file was written")
	}
}

// The content hash changes with a store's rows, not with a skipped cache's.
func TestContentHash(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"records", "cache"} {
		if _, err := db.sql.Exec(`CREATE TABLE ` + table + ` (key TEXT PRIMARY KEY, pos INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL)`); err != nil {
			t.Fatal(err)
		}
	}
	first, err := db.ContentHash([]string{"cache"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.sql.Exec(`INSERT INTO cache VALUES ('a', 0, 'x')`)
	if again, _ := db.ContentHash([]string{"cache"}); again != first {
		t.Error("a skipped cache changed the hash")
	}
	_, _ = db.sql.Exec(`INSERT INTO records VALUES ('a', 0, 'x')`)
	if changed, _ := db.ContentHash([]string{"cache"}); changed == first {
		t.Error("a new record left the hash as it was")
	}
	if err := Close(dir); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(dir); err != nil || reopened == db {
		t.Errorf("Close didn't forget the database: %v", err)
	}
}
