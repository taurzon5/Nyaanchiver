// Package datadir answers where the app keeps its config and state. It's a leaf on purpose (it
// imports nothing from the project): logger needs it, and files imports logger, so the function
// can't live in files.
package datadir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
)

const (
	folderName = ".nyaanchiver"
	// oldFolderName is the data folder before the rename to Nyaanchiver. Path moves it to
	// folderName the first time it runs without one (decisions/227).
	oldFolderName = ".autoAnimeDownloader"
)

// readOnly is SetReadOnly: Path then moves and creates nothing.
var readOnly atomic.Bool

// SetReadOnly makes Path answer as Find, moving and creating nothing, for the rest of the process.
// The --debug-anime run sets it: it reads the real data folder beside an installed daemon that may be
// of another version, and promises to change nothing there (decisions/218, decisions/227), like
// state.SetReadOnly.
func SetReadOnly() { readOnly.Store(true) }

// Path returns the data dir, creating it when missing: %APPDATA%\.nyaanchiver on Windows,
// $HOME/.nyaanchiver elsewhere. Not cached: tests point HOME at a temp dir with t.Setenv.
//
// Only the daemon calls it. When the folder doesn't exist and the one from before the rename does
// (.autoAnimeDownloader), it moves that one first, so the daemon starts on the user's data. A move
// that fails is an error: an empty new folder would hide the data and keep it from ever moving.
func Path() (string, error) {
	if readOnly.Load() {
		return Find()
	}
	base, err := base()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, folderName)
	if err := adoptOld(base, dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("failed to create data directory: %w", err)
	}
	return dir, nil
}

// Find returns the data dir without creating or moving anything: the folder from before the
// rename when only that one exists (the daemon hasn't started since the upgrade), the new one
// otherwise. For the CLI, which may run while an older daemon still uses the old folder.
func Find() (string, error) {
	base, err := base()
	if err != nil {
		return "", err
	}
	return In(base), nil
}

// In is the data folder of the user whose home is home, without creating it: the CLI reads the
// system service's from there when run as root (install.sh --system, the LXC). The folder from
// before the rename when only that one exists, as Find.
func In(home string) string {
	dir := filepath.Join(home, folderName)
	if _, err := os.Stat(dir); err != nil {
		if old := filepath.Join(home, oldFolderName); isDir(old) {
			return old
		}
	}
	return dir
}

func base() (string, error) {
	base := os.Getenv("HOME")
	if runtime.GOOS == "windows" {
		base = os.Getenv("APPDATA")
	}
	if base == "" {
		return "", fmt.Errorf("unable to determine home directory")
	}
	return base, nil
}

// adoptOld moves the folder from before the rename to dir when dir doesn't exist. Same parent, so
// a rename on one file system: nothing is copied (decisions/225).
func adoptOld(base, dir string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	old := filepath.Join(base, oldFolderName)
	if !isDir(old) {
		return nil
	}
	if err := os.Rename(old, dir); err != nil {
		return fmt.Errorf("moving the data folder %s to %s (stop any older daemon still running): %w", old, dir, err)
	}
	return nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
