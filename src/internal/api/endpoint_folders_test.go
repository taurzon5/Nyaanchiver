package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The picker lists a folder's folders, sorted, without files or hidden folders, with its parent and
// whether the daemon can write there; POST creates one in an existing parent.
func TestFolders_ListAndCreate(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"anime", "Backups", ".hidden"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "file.mkv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := handleFolders(nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/folders?path="+url.QueryEscape(root), nil))
	var got struct {
		Data FolderListing `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	l := got.Data
	if l.Path != root || l.Parent != filepath.Dir(root) || !l.Writable || len(l.Folders) != 2 ||
		l.Folders[0].Name != "anime" || l.Folders[1].Name != "Backups" || l.Folders[0].Path != filepath.Join(root, "anime") {
		t.Fatalf("listing = %+v", l)
	}

	for _, bad := range []struct {
		path string
		code int
	}{{"relative/dir", http.StatusBadRequest}, {filepath.Join(root, "missing"), http.StatusNotFound}, {filepath.Join(root, "file.mkv"), http.StatusBadRequest}} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/folders?path="+url.QueryEscape(bad.path), nil))
		if rec.Code != bad.code {
			t.Errorf("%s: status %d, want %d", bad.path, rec.Code, bad.code)
		}
	}

	post := func(p string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/folders", strings.NewReader(`{"path":`+jsonString(p)+`}`)))
		return rec.Code
	}
	if code := post(filepath.Join(root, "anime", "new")); code != http.StatusOK {
		t.Fatalf("create: %d", code)
	}
	if info, err := os.Stat(filepath.Join(root, "anime", "new")); err != nil || !info.IsDir() {
		t.Fatal("folder not created")
	}
	if code := post(filepath.Join(root, "anime", "new")); code != http.StatusConflict {
		t.Errorf("existing: %d, want 409", code)
	}
	if code := post(filepath.Join(root, "nope", "new")); code != http.StatusNotFound {
		t.Errorf("missing parent: %d, want 404", code)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
