package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	data string
	m    *Manager
	now  time.Time
}

func newFixture(t *testing.T, version string) *fixture {
	t.Helper()
	data := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(data, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(PartConfig, `{"check_interval": 30}`)
	write(PartAuth, `{"username": "owner"}`)
	write(PartState, "records v1")
	f := &fixture{data: data, now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}
	f.m = New(data, version, func(dest string) error {
		body, err := os.ReadFile(filepath.Join(data, PartState))
		if err != nil {
			return err
		}
		return os.WriteFile(dest, body, 0o600)
	})
	f.m.now = func() time.Time { return f.now }
	return f
}

var on = Settings{Enabled: true, IntervalHours: 24, Keep: 3}

// A backup holds the settings, the login and the records, readable by the owner only, in the data
// folder's backups folder by default.
func TestCreateHoldsEveryPart(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	info, err := f.m.Create(on, ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	if info.Folder != filepath.Join(f.data, DefaultFolderName) || !ValidName(info.Name) {
		t.Errorf("backup %s in %s", info.Name, info.Folder)
	}
	for _, part := range Parts {
		if !info.Has(part) {
			t.Errorf("no %s in the backup: %v", part, info.Files)
		}
	}
	if body, err := ReadPart(info.Path(), PartState); err != nil || string(body) != "records v1" {
		t.Errorf("state %q %v", body, err)
	}
	st, err := os.Stat(info.Path())
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v %v", st.Mode().Perm(), err)
	}
	back, err := ReadInfo(info.Path())
	if err != nil || back.Version != "v1.0.0" || back.Reason != ReasonManual {
		t.Errorf("manifest %+v %v", back.Manifest, err)
	}
	if left, _ := filepath.Glob(filepath.Join(info.Folder, ".*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

// A scheduled backup waits for its interval and is skipped while nothing changed: no write for
// nothing (decisions/225).
func TestScheduledWaitsForTheIntervalAndAChange(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	if b, err := f.m.RunScheduled(on); err != nil || b == nil {
		t.Fatalf("first scheduled backup: %v %v", b, err)
	}
	f.now = f.now.Add(2 * time.Hour)
	_ = os.WriteFile(filepath.Join(f.data, PartConfig), []byte(`{"check_interval": 45}`), 0o600)
	if b, _ := f.m.RunScheduled(on); b != nil {
		t.Error("a backup before the interval")
	}
	f.now = f.now.Add(24 * time.Hour)
	if b, _ := f.m.RunScheduled(on); b == nil {
		t.Error("no backup after the interval with a change")
	}
	f.now = f.now.Add(48 * time.Hour)
	if b, _ := f.m.RunScheduled(on); b != nil {
		t.Error("a backup though nothing changed")
	}
	if b, _ := f.m.RunScheduled(Settings{Enabled: false, IntervalHours: 1, Keep: 3}); b != nil {
		t.Error("a backup with backups off")
	}
}

func TestKeepPrunesTheOldest(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	var names []string
	for i := 0; i < 5; i++ {
		f.now = f.now.Add(time.Hour)
		b, err := f.m.Create(on, ReasonManual)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, b.Name)
	}
	list, _ := f.m.List(on)
	if len(list) != 3 || list[0].Name != names[4] || list[2].Name != names[2] {
		t.Errorf("kept %v", list)
	}
}

// A new version backs up once before it first runs; dev builds never do.
func TestBeforeUpgrade(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	if b, _ := f.m.BeforeUpgrade(on); b == nil || b.Reason != ReasonUpgrade {
		t.Fatalf("no upgrade backup: %v", b)
	}
	f.now = f.now.Add(time.Minute)
	if b, _ := f.m.BeforeUpgrade(on); b != nil {
		t.Error("a second upgrade backup for the same version")
	}
	f.m.version = "v1.1.0"
	if b, _ := f.m.BeforeUpgrade(on); b == nil {
		t.Error("no backup before the next version")
	}
	f.m.version = "v1.2.0"
	if b, _ := f.m.BeforeUpgrade(Settings{Enabled: false, Keep: 3}); b == nil {
		t.Error("no upgrade backup with scheduled backups off")
	}
	f.m.version = "dev"
	f.now = f.now.Add(time.Minute)
	if b, _ := f.m.BeforeUpgrade(on); b != nil {
		t.Error("a dev build backed up")
	}
}

// A custom folder is remembered in the data folder, so the recovery page finds its backups with
// config.json unreadable.
func TestCustomFolderIsRemembered(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	other := filepath.Join(t.TempDir(), "elsewhere")
	custom := Settings{Enabled: true, IntervalHours: 24, Keep: 3, Folder: other}
	b, err := f.m.Create(custom, ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	fresh := New(f.data, "v1.0.0", nil)
	list, _ := fresh.List(Settings{})
	if len(list) != 1 || list[0].Name != b.Name || list[0].Folder != other {
		t.Errorf("recovery sees %v", list)
	}
}

// Restoring the settings keeps a copy of the current file and checks the backup's copy reads;
// config.json is replaced in one rename, never missing.
func TestRestoreConfigSetsTheCurrentAside(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	b, _ := f.m.Create(on, ReasonManual)
	_ = os.WriteFile(filepath.Join(f.data, PartConfig), []byte(`{"check_interval": 30,}`), 0o600)
	f.now = f.now.Add(time.Minute)
	if err := f.m.RestoreConfig(b, "broken"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(f.data, PartConfig))
	if string(got) != `{"check_interval": 30}` {
		t.Errorf("config.json %q", got)
	}
	aside, _ := filepath.Glob(filepath.Join(f.data, "config.json.broken-*"))
	if len(aside) != 1 {
		t.Fatalf("broken file not set aside: %v", aside)
	}
	if body, _ := os.ReadFile(aside[0]); string(body) != `{"check_interval": 30,}` {
		t.Errorf("set-aside copy %q", body)
	}
}

// Restoring everything puts each part back and sets aside the database with its WAL.
func TestRestoreOffline(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	b, _ := f.m.Create(on, ReasonManual)
	_ = os.WriteFile(filepath.Join(f.data, PartState), []byte("records v2"), 0o600)
	_ = os.WriteFile(filepath.Join(f.data, PartState+"-wal"), []byte("wal"), 0o600)
	done, err := f.m.RestoreOffline(b, Parts)
	if err != nil || len(done) != 3 {
		t.Fatalf("restored %v, %v", done, err)
	}
	if got, _ := os.ReadFile(filepath.Join(f.data, PartState)); string(got) != "records v1" {
		t.Errorf("state.db %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.data, PartState+"-wal")); !os.IsNotExist(err) {
		t.Error("the old WAL is still next to the restored database")
	}
	if aside, _ := filepath.Glob(filepath.Join(f.data, "state.db-wal.replaced-*")); len(aside) != 1 {
		t.Errorf("WAL not set aside: %v", aside)
	}
}

func TestValidName(t *testing.T) {
	for _, name := range []string{"../config.json", "nyaanchiver-x.zip", "nyaanchiver-20261207-120000-manual.zip/.."} {
		if ValidName(name) {
			t.Errorf("%q accepted", name)
		}
	}
	if !ValidName("nyaanchiver-20261207-120000-2-before-restore.zip") {
		t.Error("a real name refused")
	}
}

// With the records' own sum, a cache rewrite isn't a change; a record is.
func TestFingerprintFollowsTheStateHasher(t *testing.T) {
	f := newFixture(t, "v1.0.0")
	sum := "records-1"
	f.m.SetStateHasher(func() (string, error) { return sum, nil })
	first := f.m.Fingerprint()
	_ = os.WriteFile(filepath.Join(f.data, PartState), []byte("cache rewritten"), 0o600)
	if f.m.Fingerprint() != first {
		t.Error("a database write the hasher ignores changed the fingerprint")
	}
	sum = "records-2"
	if f.m.Fingerprint() == first {
		t.Error("a records change left the fingerprint as it was")
	}
}
