package main

import (
	"os"
	"path/filepath"
	"testing"
)

// NYAANCHIVER_DATA_DIR wins, so whoever runs the CLI can point it at any daemon's data folder.
func TestLocalDataDir_Env(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NYAANCHIVER_DATA_DIR", dir)
	got, err := localDataDir()
	if err != nil || got != dir {
		t.Fatalf("localDataDir() = %q, %v; want %q", got, err, dir)
	}
}

func TestHasDaemonData(t *testing.T) {
	dir := t.TempDir()
	if hasDaemonData(dir) || hasDaemonData("") {
		t.Fatal("an empty folder is no daemon's")
	}
	if err := os.WriteFile(filepath.Join(dir, "daemon.log"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !hasDaemonData(dir) {
		t.Fatal("a folder with daemon.log is a daemon's")
	}
}
