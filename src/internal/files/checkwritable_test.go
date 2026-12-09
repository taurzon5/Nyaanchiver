package files

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A library on record that is missing is an unmounted drive or a folder moved away: the check never
// creates it, and its error says so and names the way back (decisions/276).
func TestCheckWritable_NeverCreatesALibraryOnRecord(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "unmounted", "Animes")
	err := CheckWritable(dir, false)
	if !errors.Is(err, ErrLibraryMissing) {
		t.Fatalf("CheckWritable = %v; want ErrLibraryMissing", err)
	}
	for _, want := range []string{dir, "is its drive mounted?", "saving the Library Folder setting again, or creating the folder, brings it back"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error %q does not say %q", err, want)
		}
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("the library folder on record was created: %v", statErr)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CheckWritable(dir, false); err != nil {
		t.Fatalf("the library back in place must pass: %v", err)
	}
}

// A first run (no library on record) creates the missing library, as a fresh install or a Docker
// entrypoint's config.json needs; so does the save of the setting (ProbeWritable).
func TestCheckWritable_CreatesTheLibraryOnTheFirstRun(t *testing.T) {
	for name, check := range map[string]func(string) error{
		"first run check": func(dir string) error { return CheckWritable(dir, true) },
		"config save":     ProbeWritable,
	} {
		dir := filepath.Join(t.TempDir(), "new", "Animes")
		if err := check(dir); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Errorf("%s did not create the library folder: %v", name, err)
		}
	}
}

// A check probes a folder for real the first time and once a day; in between the system's answer
// is enough, and when it says no the real probe gives the error (decisions/225).
func TestCheckWritable_ProbesNowAndThen(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that bind the test's user")
	}
	dir := filepath.Join(t.TempDir(), "library")
	if err := CheckWritable(dir, true); err != nil {
		t.Fatalf("first check: %v", err)
	}
	probedMu.Lock()
	first, ok := probedAt[dir]
	probedMu.Unlock()
	if !ok {
		t.Fatal("the first check must probe for real and remember it")
	}
	if err := CheckWritable(dir, true); err != nil {
		t.Fatal(err)
	}
	probedMu.Lock()
	again := probedAt[dir]
	probedMu.Unlock()
	if !again.Equal(first) {
		t.Fatal("a second check within a day must not probe again")
	}
	if _, err := os.Stat(filepath.Join(dir, ".aad_write_probe")); !os.IsNotExist(err) {
		t.Fatal("the probe file was left behind")
	}

	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := CheckWritable(dir, true); err == nil {
		t.Fatal("a folder made read-only must fail the check")
	}

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	probedMu.Lock()
	probedAt[dir] = time.Now().Add(-reprobeEvery)
	probedMu.Unlock()
	if err := CheckWritable(dir, true); err != nil {
		t.Fatal(err)
	}
	probedMu.Lock()
	renewed := probedAt[dir]
	probedMu.Unlock()
	if time.Since(renewed) > time.Minute {
		t.Fatal("a day-old probe must be done again")
	}
}
