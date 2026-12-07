// Package instance keeps one daemon per data folder. The daemon holds an exclusive lock on
// <data dir>/daemon.lock for as long as it runs, and the system drops the lock when the process ends,
// a crash included. That makes the lock, not daemon.pid, the answer to "is a daemon running here":
// a PID file outlives a crash, and its number can be reused by another process (decisions/255).
package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// LockFileName is the data folder's lock. It stays on disk, empty: removing it on exit would let a
// daemon starting at that moment lock a file no other start can see.
const LockFileName = "daemon.lock"

// ErrHeld is Lock's answer when another process holds the data folder.
var ErrHeld = errors.New("another daemon is running on this data folder")

// Lock takes dir's lock for this process until release; ErrHeld when another process has it.
func Lock(dir string) (release func(), err error) {
	path := filepath.Join(dir, LockFileName)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", path, err)
	}
	locked, err := tryLock(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("failed to lock %s: %w", path, err)
	}
	if !locked {
		f.Close()
		return nil, ErrHeld
	}
	return func() {
		_ = unlock(f)
		_ = f.Close()
	}, nil
}

// State is what Probe found.
type State int

const (
	// Unknown: no lock file, or one that can't be read. No daemon of a version with the lock has run
	// on this folder yet, so only the PID file can tell.
	Unknown State = iota
	// Free: a lock file no process holds. No daemon is running, whatever daemon.pid says.
	Free
	// Held: a daemon is running.
	Held
)

func (s State) String() string {
	switch s {
	case Free:
		return "free"
	case Held:
		return "held"
	}
	return "unknown"
}

// Probe says whether a daemon holds dir's lock, without keeping it: it takes the lock for an instant
// when it is free, so a daemon starting at that instant is refused as if one were running.
func Probe(dir string) State {
	f, err := os.Open(filepath.Join(dir, LockFileName))
	if err != nil {
		return Unknown
	}
	defer f.Close()
	locked, err := tryLock(f)
	if err != nil {
		return Unknown
	}
	if !locked {
		return Held
	}
	_ = unlock(f)
	return Free
}
