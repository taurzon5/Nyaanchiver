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

// A download folder or the incomplete folder on record that the save leaves at its path may be
// missing, its drive away: the save goes through and creates neither. A new or moved one must still
// exist, and the incomplete folder's place outside the folders is still checked (decisions/285).
func TestUpdateConfig_AKeptFolderMayBeMissing(t *testing.T) {
	put := func(t *testing.T, previous, sent *files.Config) *httptest.ResponseRecorder {
		t.Helper()
		backend := torrents.NewFakeBackend()
		backend.LibraryRecorded = true
		server := &Server{State: daemon.NewState(), FileManager: &mockFileManager{configs: previous}, Torrents: backend}
		body, _ := json.Marshal(sent)
		w := httptest.NewRecorder()
		handleUpdateConfig(server)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(body)))
		return w
	}
	config := func(library string, roots []files.DownloadRoot, incomplete string) *files.Config {
		return &files.Config{CompletedAnimePath: library, CheckInterval: 10, MaxEpisodesPerAnime: 12, EpisodeRetryLimit: 3,
			DownloadRoots: roots, IncompletePath: incomplete}
	}

	t.Run("a download folder left at its path", func(t *testing.T) {
		library, usb := t.TempDir(), filepath.Join(t.TempDir(), "usb")
		roots := []files.DownloadRoot{{Name: "library", Path: library}, {Name: "usb", Path: usb}}
		sent := config(library, roots, "")
		sent.CheckInterval = 20
		if w := put(t, config(library, roots, ""), sent); w.Code != http.StatusOK {
			t.Fatalf("want 200 (an unrelated setting saves with the drive away), got %d: %s", w.Code, w.Body.String())
		}
		if _, err := os.Stat(usb); !os.IsNotExist(err) {
			t.Fatalf("the save created the missing download folder: %v", err)
		}
	})
	t.Run("a new download folder must exist", func(t *testing.T) {
		library, usb := t.TempDir(), filepath.Join(t.TempDir(), "usb")
		previous := config(library, []files.DownloadRoot{{Name: "library", Path: library}}, "")
		sent := config(library, []files.DownloadRoot{{Name: "library", Path: library}, {Name: "usb", Path: usb}}, "")
		if w := put(t, previous, sent); w.Code != http.StatusBadRequest {
			t.Fatalf("want 400 for a new download folder that isn't there, got %d: %s", w.Code, w.Body.String())
		}
	})
	t.Run("the incomplete folder left at its path", func(t *testing.T) {
		library, incomplete := t.TempDir(), filepath.Join(t.TempDir(), "incomplete")
		sent := config(library, nil, incomplete)
		sent.CheckInterval = 20
		if w := put(t, config(library, nil, incomplete), sent); w.Code != http.StatusOK {
			t.Fatalf("want 200 (an unrelated setting saves with the drive away), got %d: %s", w.Code, w.Body.String())
		}
		if _, err := os.Stat(incomplete); !os.IsNotExist(err) {
			t.Fatalf("the save created the missing incomplete folder: %v", err)
		}
	})
	t.Run("a new incomplete folder must exist", func(t *testing.T) {
		library := t.TempDir()
		sent := config(library, nil, filepath.Join(t.TempDir(), "incomplete"))
		if w := put(t, config(library, nil, ""), sent); w.Code != http.StatusBadRequest {
			t.Fatalf("want 400 for a new incomplete folder that isn't there, got %d: %s", w.Code, w.Body.String())
		}
	})
	t.Run("a missing incomplete folder inside the library is still refused", func(t *testing.T) {
		library := t.TempDir()
		incomplete := filepath.Join(library, "incomplete")
		if w := put(t, config(library, nil, incomplete), config(library, nil, incomplete)); w.Code != http.StatusBadRequest {
			t.Fatalf("want 400 for an incomplete folder inside the library, got %d: %s", w.Code, w.Body.String())
		}
	})
}

// A settings save that sets a new library path is the user picking that folder: one that isn't the
// library on record is adopted there, so the path just chosen isn't held as not theirs. One that
// leaves the path as it is adopts nothing (decisions/290).
func TestUpdateConfig_ANewLibraryPathIsAdopted(t *testing.T) {
	save := func(t *testing.T, previous, sent string) *torrents.FakeBackend {
		t.Helper()
		backend := torrents.NewFakeBackend()
		backend.LibraryRecorded = true
		backend.LibraryHeld = true
		server := &Server{State: daemon.NewState(), FileManager: &mockFileManager{configs: &files.Config{CompletedAnimePath: previous,
			CheckInterval: 10, MaxEpisodesPerAnime: 12, EpisodeRetryLimit: 3}}, Torrents: backend}
		body, _ := json.Marshal(files.Config{CompletedAnimePath: sent, CheckInterval: 20, MaxEpisodesPerAnime: 12, EpisodeRetryLimit: 3})
		w := httptest.NewRecorder()
		handleUpdateConfig(server)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("save = %d: %s", w.Code, w.Body.String())
		}
		return backend
	}
	t.Run("new path", func(t *testing.T) {
		library := t.TempDir()
		if b := save(t, t.TempDir(), library); len(b.Adopted) != 1 || b.Adopted[0] != library || !b.RootSwapped {
			t.Fatalf("adopted %v, swap %v; want the new path adopted", b.Adopted, b.RootSwapped)
		}
	})
	t.Run("same path", func(t *testing.T) {
		library := t.TempDir()
		if b := save(t, library, library); len(b.Adopted) != 0 {
			t.Fatalf("adopted %v on a save that leaves the path as it is", b.Adopted)
		}
	})
}
