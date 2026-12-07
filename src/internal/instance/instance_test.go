package instance

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// One daemon per data folder: a second Lock on the same folder is refused while the first holds it,
// and taken once it is released (decisions/255).
func TestSecondLockOnTheDataFolderIsRefused(t *testing.T) {
	dir := t.TempDir()
	release, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); !errors.Is(err, ErrHeld) {
		t.Fatalf("second Lock = %v, want ErrHeld", err)
	}
	release()
	again, err := Lock(dir)
	if err != nil {
		t.Fatalf("Lock after the release = %v", err)
	}
	again()
	if _, err := Lock(t.TempDir()); err != nil {
		t.Errorf("another data folder's lock = %v", err)
	}
}

// Probe tells a running daemon from a stale PID file: the lock is dropped by the system when the
// daemon ends, a crash included. No lock file at all is a daemon from before the lock, unknown.
func TestProbeTellsARunningDaemonFromAStaleOne(t *testing.T) {
	dir := t.TempDir()
	if got := Probe(dir); got != Unknown {
		t.Errorf("no lock file: Probe = %v, want Unknown", got)
	}
	release, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := Probe(dir); got != Held {
		t.Errorf("locked: Probe = %v, want Held", got)
	}
	// The probe takes nothing: the daemon still holds the folder after it.
	if _, err := Lock(dir); !errors.Is(err, ErrHeld) {
		t.Errorf("Lock after a probe = %v, want ErrHeld", err)
	}
	release()
	if got := Probe(dir); got != Free {
		t.Errorf("released: Probe = %v, want Free", got)
	}
	if _, err := os.Stat(filepath.Join(dir, LockFileName)); err != nil {
		t.Errorf("the lock file should stay, empty, for the next start: %v", err)
	}
}
