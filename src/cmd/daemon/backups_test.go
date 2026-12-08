package main

import (
	"os"
	"path/filepath"
	"testing"
)

// No config.json with the app's records next to it is a deleted settings file, not a first run: the
// daemon opens the recovery page instead of writing the defaults (decisions/261).
func TestMissingConfigWithRecords(t *testing.T) {
	dir := t.TempDir()
	if missingConfigWithRecords(dir) {
		t.Error("an empty data folder (a first run) counted as a deleted config")
	}
	if err := os.WriteFile(filepath.Join(dir, "state.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !missingConfigWithRecords(dir) {
		t.Error("records without config.json not seen")
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if missingConfigWithRecords(dir) {
		t.Error("a config.json in place counted as missing")
	}
}
