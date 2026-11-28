package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"

	"AutoAnimeDownloader/src/internal/browser"
	"AutoAnimeDownloader/src/internal/files"
)

func browserServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	return &Server{
		Browser:  browser.NewManager(dir, "http://127.0.0.1:8091", func() browser.Settings { return browser.Settings{Access: browser.AccessRandom} }),
		Gathered: browser.NewStore(filepath.Join(dir, "gathered.json"), func() int { return 30 }),
	}
}

func browserCall(t *testing.T, h http.HandlerFunc, method, target string, body any, pathID string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	if pathID != "" {
		req.SetPathValue("id", pathID)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestBrowserEndpoints_UnavailableWithoutABrowser(t *testing.T) {
	s := &Server{}
	for _, rec := range []*httptest.ResponseRecorder{
		browserCall(t, handleBrowser(s), http.MethodGet, "/api/v1/browser", nil, ""),
		browserCall(t, handleBrowserStart(s), http.MethodPost, "/api/v1/browser/start", nil, ""),
		browserCall(t, handleBrowserPages(s), http.MethodPost, "/api/v1/browser/pages", browser.PagePost{}, ""),
		browserCall(t, handleBrowserGathered(s), http.MethodGet, "/api/v1/browser/gathered", nil, ""),
	} {
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("got %d: %s", rec.Code, rec.Body.String())
		}
	}
}

// Without KasmVNC and Firefox on PATH, a start answers what is missing.
func TestBrowserStart_NotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	rec := browserCall(t, handleBrowserStart(browserServer(t)), http.MethodPost, "/api/v1/browser/start", nil, "")
	want := "BROWSER_NOT_INSTALLED"
	if runtime.GOOS != "linux" {
		want = "BROWSER_UNSUPPORTED"
	}
	if rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte(want)) {
		t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
	}
}

// A page posted by the add-on shows in the list; a release can be starred, marked sent, read and
// removed; DELETE on the list clears it.
func TestBrowserGathered_PostListUpdateRemove(t *testing.T) {
	s := browserServer(t)
	page := browser.PagePost{
		URL: "https://nyaa.si/?q=frieren", Title: "frieren :: Nyaa",
		Links:    []browser.Link{{Href: "https://nyaa.si/view/1960000", Text: "Frieren - 02"}},
		Releases: []browser.ReleasePost{{Name: "Frieren - 02", View: "https://nyaa.si/view/1960000", Magnet: "magnet:?xt=urn:btih:987d4cb4a6e247fd8b44fa619ad8f2274f43f0d7"}},
	}
	if rec := browserCall(t, handleBrowserPages(s), http.MethodPost, "/api/v1/browser/pages", page, ""); rec.Code != http.StatusOK {
		t.Fatalf("post: %d %s", rec.Code, rec.Body.String())
	}
	rec := browserCall(t, handleBrowserGathered(s), http.MethodGet, "/api/v1/browser/gathered?q=frieren", nil, "")
	var list struct {
		Data browser.Gathered `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Data.Releases) != 1 || len(list.Data.Pages) != 1 {
		t.Fatalf("list: %v %s", err, rec.Body.String())
	}
	id := list.Data.Releases[0].ID

	starred := true
	rec = browserCall(t, handleBrowserGatheredRelease(s), http.MethodPatch, "/x", BrowserReleasePatch{Starred: &starred, SentTo: 154587}, id)
	var one struct {
		Data browser.Release `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil || !one.Data.Starred || len(one.Data.SentTo) != 1 {
		t.Fatalf("patch: %v %s", err, rec.Body.String())
	}
	if rec := browserCall(t, handleBrowserGatheredPage(s), http.MethodGet, "/x?url=https%3A%2F%2Fnyaa.si%2F%3Fq%3Dfrieren", nil, ""); rec.Code != http.StatusOK {
		t.Errorf("page: %d %s", rec.Code, rec.Body.String())
	}
	if rec := browserCall(t, handleBrowserGathered(s), http.MethodDelete, "/api/v1/browser/gathered", nil, ""); rec.Code != http.StatusOK {
		t.Errorf("clear: %d", rec.Code)
	}
	if rec := browserCall(t, handleBrowserGatheredRelease(s), http.MethodGet, "/x", nil, id); rec.Code != http.StatusOK {
		t.Errorf("a starred release went with the clear: %d", rec.Code)
	}
	if rec := browserCall(t, handleBrowserGatheredRelease(s), http.MethodDelete, "/x", nil, id); rec.Code != http.StatusOK {
		t.Errorf("remove: %d", rec.Code)
	}
	if rec := browserCall(t, handleBrowserGatheredRelease(s), http.MethodGet, "/x", nil, id); rec.Code != http.StatusNotFound {
		t.Errorf("after remove: %d", rec.Code)
	}
}

func TestValidateBrowser(t *testing.T) {
	for _, tc := range []struct {
		name  string
		c     files.Config
		valid bool
	}{
		{"defaults", files.Config{BrowserAccess: "random"}, true},
		{"empty access is random", files.Config{}, true},
		{"unknown access", files.Config{BrowserAccess: "open"}, false},
		{"password mode needs one", files.Config{BrowserAccess: "password"}, false},
		{"own password", files.Config{BrowserAccess: "password", BrowserPassword: "pw"}, true},
		{"LAN with random", files.Config{BrowserAccess: "random", BrowserLAN: true, BrowserLANPort: 6901}, false},
		{"LAN with none", files.Config{BrowserAccess: "none", BrowserLAN: true, BrowserLANPort: 6901}, false},
		{"LAN with own password", files.Config{BrowserAccess: "password", BrowserPassword: "pw", BrowserLAN: true, BrowserLANPort: 6901}, true},
		{"LAN on a low port", files.Config{BrowserAccess: "password", BrowserPassword: "pw", BrowserLAN: true, BrowserLANPort: 80}, false},
		{"negative idle", files.Config{BrowserAccess: "random", BrowserIdleStopMinutes: -1}, false},
		{"negative days", files.Config{BrowserAccess: "random", BrowserGatheredDays: -1}, false},
		{"lossless", files.Config{BrowserAccess: "random", BrowserQuality: "lossless"}, true},
		{"unknown quality", files.Config{BrowserAccess: "random", BrowserQuality: "ultra"}, false},
	} {
		c := tc.c
		if msg := validateBrowser(&c); (msg == "") != tc.valid {
			t.Errorf("%s: %q", tc.name, msg)
		}
	}
}
