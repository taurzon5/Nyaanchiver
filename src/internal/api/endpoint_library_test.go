package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// POST /library/adopt confirms a held library: 200 with the path, the swap latched for the check it
// starts; 409 LIBRARY_NOT_HELD for the library on record, 409 LIBRARY_UNAVAILABLE for a folder that
// isn't there (decisions/290).
func TestHandleLibraryAdopt(t *testing.T) {
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"Page":{"mediaList":[]}}}`))}, nil
	})
	defer restore()
	setup := func(t *testing.T, library string) (*Server, *torrents.FakeBackend) {
		t.Helper()
		backend := torrents.NewFakeBackend()
		backend.LibraryRecorded = true
		return &Server{
			State: daemon.NewState(),
			FileManager: &mockFileManager{configs: &files.Config{AnilistUsernames: []string{"u"}, CompletedAnimePath: library, CheckInterval: 10,
				DownloadStatuses: []string{"CURRENT"}, DownloadMediaStatuses: []string{"RELEASING"}}},
			Torrents:  backend,
			Librarian: files.NewLibrarian(files.NewOSFileSystem()),
		}, backend
	}
	post := func(server *Server) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handleLibraryAdopt(server)(w, httptest.NewRequest(http.MethodPost, "/api/v1/library/adopt", nil))
		server.waitForChecks()
		return w
	}

	t.Run("held", func(t *testing.T) {
		library := t.TempDir()
		server, backend := setup(t, library)
		backend.LibraryHeld = true
		w := post(server)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", w.Code, w.Body.String())
		}
		var resp struct {
			Data LibraryAdoptResponse `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Data.Path != library {
			t.Fatalf("body = %s (%v); want the adopted path", w.Body.String(), err)
		}
		if len(backend.Adopted) != 1 || backend.Adopted[0] != library {
			t.Fatalf("adopted = %v; want %s", backend.Adopted, library)
		}
	})
	t.Run("already the library", func(t *testing.T) {
		server, _ := setup(t, t.TempDir())
		if w := post(server); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "LIBRARY_NOT_HELD") {
			t.Fatalf("status = %d: %s; want 409 LIBRARY_NOT_HELD", w.Code, w.Body.String())
		}
	})
	t.Run("missing", func(t *testing.T) {
		server, backend := setup(t, filepath.Join(t.TempDir(), "gone"))
		backend.LibraryHeld = true
		if w := post(server); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "LIBRARY_UNAVAILABLE") {
			t.Fatalf("status = %d: %s; want 409 LIBRARY_UNAVAILABLE", w.Code, w.Body.String())
		}
	})
	t.Run("GET is refused", func(t *testing.T) {
		server, _ := setup(t, t.TempDir())
		w := httptest.NewRecorder()
		handleLibraryAdopt(server)(w, httptest.NewRequest(http.MethodGet, "/api/v1/library/adopt", nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d; want 405", w.Code)
		}
	})
}
