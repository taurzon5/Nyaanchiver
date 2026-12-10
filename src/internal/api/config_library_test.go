package api

import (
	"bytes"
	"encoding/json"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A full PUT /config creates the library only when it sets it: a new path, or no library on record
// yet. A save of any other setting while the library on record is missing (its drive away) goes
// through and leaves it missing, where it used to create it on the system disk under the empty
// mount point, read by the next check as a swap. One that is there but can't be written to is still
// refused (decisions/285).
func TestUpdateConfig_CreatesTheLibraryOnlyWhenSettingIt(t *testing.T) {
	put := func(t *testing.T, previous *files.Config, library string, onRecord bool) (*httptest.ResponseRecorder, *mockFileManager) {
		t.Helper()
		fm := &mockFileManager{configs: previous}
		backend := torrents.NewFakeBackend()
		backend.LibraryRecorded = onRecord
		server := &Server{State: daemon.NewState(), FileManager: fm, Torrents: backend}
		body, _ := json.Marshal(files.Config{CompletedAnimePath: library, CheckInterval: 20, MaxEpisodesPerAnime: 12, EpisodeRetryLimit: 3})
		w := httptest.NewRecorder()
		handleUpdateConfig(server)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(body)))
		return w, fm
	}
	saved := func(library string) *files.Config {
		return &files.Config{CompletedAnimePath: library, CheckInterval: 10, MaxEpisodesPerAnime: 12, EpisodeRetryLimit: 3}
	}

	t.Run("unchanged library on record, missing", func(t *testing.T) {
		library := filepath.Join(t.TempDir(), "Animes")
		w, fm := put(t, saved(library), library, true)
		if w.Code != http.StatusOK {
			t.Fatalf("want 200 (an unrelated setting saves with the drive away), got %d: %s", w.Code, w.Body.String())
		}
		if _, err := os.Stat(library); !os.IsNotExist(err) {
			t.Fatalf("the save created the library on record: %v", err)
		}
		if fm.configs.CheckInterval != 20 {
			t.Errorf("the other setting was not saved: check_interval %d", fm.configs.CheckInterval)
		}
	})
	t.Run("unchanged library on record, not writable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes anywhere")
		}
		library := filepath.Join(t.TempDir(), "Animes")
		if err := os.Mkdir(library, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(library, 0o755) })
		if w, _ := put(t, saved(library), library, true); w.Code != http.StatusBadRequest {
			t.Fatalf("want 400 for a library it can't write to, got %d: %s", w.Code, w.Body.String())
		}
	})
	t.Run("unchanged library on record, missing, and one of the download folders", func(t *testing.T) {
		library := filepath.Join(t.TempDir(), "Animes")
		other := t.TempDir()
		previous := saved(library)
		previous.DownloadRoots = []files.DownloadRoot{{Name: "library", Path: library}, {Name: "usb", Path: other}}
		fm := &mockFileManager{configs: previous}
		backend := torrents.NewFakeBackend()
		backend.LibraryRecorded = true
		server := &Server{State: daemon.NewState(), FileManager: fm, Torrents: backend}
		body, _ := json.Marshal(files.Config{CompletedAnimePath: library, CheckInterval: 20, MaxEpisodesPerAnime: 12, EpisodeRetryLimit: 3,
			DownloadRoots: previous.DownloadRoots})
		w := httptest.NewRecorder()
		handleUpdateConfig(server)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("want 200 (the library's own row follows the library's rule), got %d: %s", w.Code, w.Body.String())
		}
		if _, err := os.Stat(library); !os.IsNotExist(err) {
			t.Fatalf("the save created the library on record: %v", err)
		}
	})
	t.Run("a new path is created", func(t *testing.T) {
		library := filepath.Join(t.TempDir(), "New Animes")
		if w, _ := put(t, saved(filepath.Join(t.TempDir(), "Old")), library, true); w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
		if _, err := os.Stat(library); err != nil {
			t.Fatalf("setting a new library must create it: %v", err)
		}
	})
	t.Run("no library on record yet", func(t *testing.T) {
		library := filepath.Join(t.TempDir(), "Animes")
		if w, _ := put(t, saved(library), library, false); w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
		if _, err := os.Stat(library); err != nil {
			t.Fatalf("a first save must create the library: %v", err)
		}
	})
}
