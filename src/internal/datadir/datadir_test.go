package datadir

import (
	"os"
	"path/filepath"
	"testing"
)

// The first start after the rename moves the old folder, whole, to the new name (decisions/227).
func TestPath_MovesTheFolderFromBeforeTheRename(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	old := filepath.Join(home, ".autoAnimeDownloader")
	if err := os.MkdirAll(old, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "config.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	if got, err := Find(); err != nil || got != old {
		t.Fatalf("Find before the move = %q, %v; want the old folder, untouched", got, err)
	}
	dir, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(home, ".nyaanchiver") {
		t.Fatalf("Path = %q", dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Errorf("config.json didn't move: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old folder is still there: %v", err)
	}
	if got, _ := Find(); got != dir {
		t.Errorf("Find after the move = %q, want %q", got, dir)
	}
}

// With both folders there, the new one is used and the old one is left alone.
func TestPath_KeepsAnExistingNewFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	for _, d := range []string{".autoAnimeDownloader", ".nyaanchiver"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := Path()
	if err != nil || dir != filepath.Join(home, ".nyaanchiver") {
		t.Fatalf("Path = %q, %v", dir, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".autoAnimeDownloader")); err != nil {
		t.Errorf("the old folder was touched: %v", err)
	}
}

// The debug run reads the folder from before the rename where it is: nothing moves, nothing is created.
func TestPath_ReadOnlyMovesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	old := filepath.Join(home, ".autoAnimeDownloader")
	if err := os.MkdirAll(old, 0755); err != nil {
		t.Fatal(err)
	}
	SetReadOnly()
	t.Cleanup(func() { readOnly.Store(false) })

	dir, err := Path()
	if err != nil || dir != old {
		t.Fatalf("Path = %q, %v; want the old folder, untouched", dir, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".nyaanchiver")); !os.IsNotExist(err) {
		t.Errorf("the new folder was created: %v", err)
	}
}
