package files

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A check probes a folder for real the first time and once a day; in between the system's answer
// is enough, and when it says no the real probe gives the error (decisions/225).
func TestCheckWritable_ProbesNowAndThen(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that bind the test's user")
	}
	dir := filepath.Join(t.TempDir(), "library")
	if err := CheckWritable(dir); err != nil {
		t.Fatalf("first check: %v", err)
	}
	probedMu.Lock()
	first, ok := probedAt[dir]
	probedMu.Unlock()
	if !ok {
		t.Fatal("the first check must probe for real and remember it")
	}
	if err := CheckWritable(dir); err != nil {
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
	if err := CheckWritable(dir); err == nil {
		t.Fatal("a folder made read-only must fail the check")
	}

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	probedMu.Lock()
	probedAt[dir] = time.Now().Add(-reprobeEvery)
	probedMu.Unlock()
	if err := CheckWritable(dir); err != nil {
		t.Fatal(err)
	}
	probedMu.Lock()
	renewed := probedAt[dir]
	probedMu.Unlock()
	if time.Since(renewed) > time.Minute {
		t.Fatal("a day-old probe must be done again")
	}
}
