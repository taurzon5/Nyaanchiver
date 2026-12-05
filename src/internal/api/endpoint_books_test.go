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
)

// fakeBooksAniList answers the books queries: id 30013 is a finished manga with 111 volumes, id
// 85470 a light novel; any other id is unknown. sent collects every query, to check its type.
func fakeBooksAniList(t *testing.T, sent *[]string) {
	t.Helper()
	media := map[string]string{
		"30013": `{"id":30013,"status":"FINISHED","format":"MANGA","title":{"english":"One Piece","romaji":"ONE PIECE"},"synonyms":[],"volumes":111,"chapters":1100,"coverImage":{},"startDate":{"year":1997}}`,
		"85470": `{"id":85470,"status":"RELEASING","format":"NOVEL","title":{"english":null,"romaji":"Shuumatsu Nani Shitemasu ka?"},"synonyms":[],"volumes":null,"chapters":null,"coverImage":{},"startDate":{"year":2014}}`,
	}
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		*sent = append(*sent, string(body))
		var found []string
		for id, m := range media {
			if strings.Contains(string(body), id) || strings.Contains(string(body), "SearchBooks") {
				found = append(found, m)
			}
		}
		payload := `{"data":{"Page":{"media":[` + strings.Join(found, ",") + `]}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	t.Cleanup(restore)
}

func booksServer(t *testing.T, cfg *files.Config) *Server {
	t.Helper()
	daemon.SetBookStore(files.NewBookStore(filepath.Join(t.TempDir(), files.BookTitlesFileName)))
	t.Cleanup(func() { daemon.SetBookStore(nil) })
	if cfg == nil {
		cfg = files.DefaultConfig()
	}
	return &Server{State: daemon.NewState(), FileManager: &mockFileManager{configs: cfg}}
}

func booksRequest(t *testing.T, h http.HandlerFunc, method, url, body string, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	if id != "" {
		req.SetPathValue("id", id)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

// Adding by hand: an AniList MANGA id is followed once; a second add is 409, an unknown id 404. The
// list shows it, with its kind from the AniList format, and books stay off until the setting says.
func TestBooks_AddByHandAndList(t *testing.T) {
	var sent []string
	fakeBooksAniList(t, &sent)
	server := booksServer(t, nil)

	if rec := booksRequest(t, handleBooks(server), http.MethodPost, "/api/v1/books", `{"media_id":85470}`, ""); rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, handleBooks(server), http.MethodPost, "/api/v1/books", `{"media_id":85470}`, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ALREADY_FOLLOWED") {
		t.Fatalf("second add = %d %s, want 409 ALREADY_FOLLOWED", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, handleBooks(server), http.MethodPost, "/api/v1/books", `{"media_id":1}`, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id = %d %s, want 404", rec.Code, rec.Body.String())
	}

	rec := booksRequest(t, handleBooks(server), http.MethodGet, "/api/v1/books", "", "")
	var resp struct {
		Data daemon.BooksStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Enabled || len(resp.Data.Titles) != 1 {
		t.Fatalf("GET /books = %+v, want books off and one title", resp.Data)
	}
	got := resp.Data.Titles[0]
	if got.MediaID != 85470 || got.Kind != anilist.BookKindLightNovel || !got.ByHand || !got.AutoDownloads || got.Name != "Shuumatsu Nani Shitemasu ka?" {
		t.Errorf("title = %+v", got)
	}
	for _, q := range sent {
		if strings.Contains(q, "type: ANIME") {
			t.Errorf("a books request asked for anime: %s", q)
		}
	}
}

// The search asks AniList's MANGA media and marks the followed titles.
func TestBooks_SearchMarksFollowed(t *testing.T) {
	var sent []string
	fakeBooksAniList(t, &sent)
	server := booksServer(t, nil)
	booksRequest(t, handleBooks(server), http.MethodPost, "/api/v1/books", `{"media_id":30013}`, "")

	rec := booksRequest(t, handleBookSearch(server), http.MethodGet, "/api/v1/books/search?q=one+piece", "", "")
	var resp struct {
		Data []BookSearchResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("search = %+v", resp.Data)
	}
	for _, r := range resp.Data {
		if r.Followed != (r.Id == 30013) {
			t.Errorf("%d followed = %v", r.Id, r.Followed)
		}
	}
	if !strings.Contains(strings.Join(sent, "\n"), "type: MANGA") {
		t.Error("the search didn't ask for MANGA media")
	}
}

// A title's own settings: auto-download on, off or default; a root that is a books folder, or none.
// An anime folder is no book's folder (decisions/228).
func TestBooks_Settings(t *testing.T) {
	var sent []string
	fakeBooksAniList(t, &sent)
	cfg := files.DefaultConfig()
	cfg.DownloadRoots = []files.DownloadRoot{{Name: "ssd", Path: "/mnt/ssd"}, {Name: "manga", Path: "/mnt/manga", Kind: files.RootKindBooks}}
	server := booksServer(t, cfg)
	h := handleBookSettings(server)

	if rec := booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"auto_download":"off"}`, "30013"); rec.Code != http.StatusNotFound {
		t.Fatalf("settings of an unfollowed title = %d, want 404", rec.Code)
	}
	booksRequest(t, handleBooks(server), http.MethodPost, "/api/v1/books", `{"media_id":30013}`, "")

	var resp struct {
		Data daemon.BookView `json:"data"`
	}
	rec := booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"auto_download":"off","root":"manga"}`, "30013")
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}
	if resp.Data.AutoDownloads || resp.Data.Root == nil || *resp.Data.Root != "manga" {
		t.Fatalf("settings = %+v", resp.Data.BookTitle)
	}
	if rec := booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"root":"ssd"}`, "30013"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "NOT_A_BOOKS_FOLDER") {
		t.Fatalf("an anime folder = %d %s, want 400 NOT_A_BOOKS_FOLDER", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"auto_download":"maybe"}`, "30013"); rec.Code != http.StatusBadRequest {
		t.Fatalf("a bad value = %d, want 400", rec.Code)
	}
	rec = booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"auto_download":"default","root":""}`, "30013")
	var back struct {
		Data daemon.BookView `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &back); err != nil || !back.Data.AutoDownloads || back.Data.Root != nil || back.Data.AutoDownload != nil {
		t.Fatalf("back to defaults = %d %+v", rec.Code, back.Data.BookTitle)
	}
}

// Removing a title added by hand stops following it; a second removal, or one never followed, is
// 404.
func TestBooks_Remove(t *testing.T) {
	var sent []string
	fakeBooksAniList(t, &sent)
	server := booksServer(t, nil)
	booksRequest(t, handleBooks(server), http.MethodPost, "/api/v1/books", `{"media_id":30013}`, "")

	if rec := booksRequest(t, handleBook(server), http.MethodDelete, "/api/v1/books/30013", "", "30013"); rec.Code != http.StatusOK {
		t.Fatalf("remove = %d %s", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, handleBook(server), http.MethodGet, "/api/v1/books/30013", "", "30013"); rec.Code != http.StatusNotFound {
		t.Fatalf("GET after remove = %d, want 404", rec.Code)
	}
	if rec := booksRequest(t, handleBook(server), http.MethodDelete, "/api/v1/books/30013", "", "30013"); rec.Code != http.StatusNotFound {
		t.Fatalf("second remove = %d, want 404", rec.Code)
	}
}
