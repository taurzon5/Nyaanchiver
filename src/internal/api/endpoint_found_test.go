package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

func withFoundStore(t *testing.T) *files.FoundStore {
	t.Helper()
	s := files.NewFoundStore(filepath.Join(t.TempDir(), files.FoundFilesFileName))
	daemon.SetFoundStore(s)
	// The scan asks AniList for names it doesn't know: never the real one.
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("no AniList in this test")
	})
	t.Cleanup(func() { daemon.SetFoundStore(nil); daemon.RememberCheckedAnimes(nil); restore() })
	return s
}

func postJSON(t *testing.T, h http.HandlerFunc, path, id string, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	if id != "" {
		req.SetPathValue("id", id)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

// A scan of a folder lists its video files in the background; an anime given by hand queues the
// file, a torrent named takes an id or a view address, and forget drops the entry only.
func TestFoundFiles_ScanAnimeTorrentForget(t *testing.T) {
	store := withFoundStore(t)
	server := &Server{FileManager: &mockFileManager{}}
	folder := t.TempDir()
	path := filepath.Join(folder, "old", "ep.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}

	if rec := postJSON(t, handleFoundScan(server), "/api/v1/found-files/scan", "", FoundScanRequest{Folder: "relative/path"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("relative folder: %d %s", rec.Code, rec.Body.String())
	}
	if rec := postJSON(t, handleFoundScan(server), "/api/v1/found-files/scan", "", FoundScanRequest{Folder: folder}); rec.Code != http.StatusAccepted {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for daemon.FoundScanState().Running && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	rec := httptest.NewRecorder()
	handleFoundFiles(server)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/found-files", nil))
	var list struct {
		Data FoundFilesResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Data.Files) != 1 || list.Data.Scan.Added != 1 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	id := list.Data.Files[0].ID

	if rec := postJSON(t, handleFoundTorrent(server), "/api/v1/found-files/x/torrent", id, FoundTorrentRequest{Nyaa: "123"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a torrent before the anime: %d %s", rec.Code, rec.Body.String())
	}
	title := "Sousou no Frieren"
	daemon.RememberCheckedAnimes([]anilist.MediaList{{Media: anilist.Media{Id: 21, Title: anilist.Title{Romaji: &title}}}})
	if rec := postJSON(t, handleFoundAnime(server), "/api/v1/found-files/x/anime", id, FoundAnimeRequest{AnimeID: 21}); rec.Code != http.StatusOK {
		t.Fatalf("anime: %d %s", rec.Code, rec.Body.String())
	}
	if rec := postJSON(t, handleFoundTorrent(server), "/api/v1/found-files/x/torrent", id, FoundTorrentRequest{Nyaa: "https://nyaa.si/view/123"}); rec.Code != http.StatusOK {
		t.Fatalf("torrent: %d %s", rec.Code, rec.Body.String())
	}
	f, err := store.Get(id)
	if err != nil || f.AnimeID != 21 || f.AnimeName != title || f.NyaaID != 123 || f.State != files.FoundWaiting {
		t.Fatalf("entry = %+v %v", f, err)
	}
	if rec := postJSON(t, handleFoundTorrent(server), "/api/v1/found-files/x/torrent", id, FoundTorrentRequest{Nyaa: "nope"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad nyaa ref: %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/found-files/"+id, nil)
	req.SetPathValue("id", id)
	rec = httptest.NewRecorder()
	handleFoundForget(server)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("forget must never touch the file")
	}
	rec = httptest.NewRecorder()
	handleFoundForget(server)(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("forget twice: %d", rec.Code)
	}
}
