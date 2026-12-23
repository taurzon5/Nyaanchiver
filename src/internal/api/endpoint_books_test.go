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
	"github.com/taurzon5/Nyaanchiver/src/internal/kitsu"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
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
	cfg.DownloadRoots = []files.DownloadRoot{{Name: "ssd", Path: "/mnt/ssd"}, {Name: "manga", Path: "/mnt/manga", Kind: files.RootKindBooks},
		{Name: "novels", Path: "/mnt/novels", Kind: files.RootKindBooks, BookKinds: []string{nyaa.BookFileLightNovel}}}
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
	// A books folder that takes only light novels is no folder for a manga (decisions/295).
	if rec := booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"root":"novels"}`, "30013"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "doesn't take manga") {
		t.Fatalf("a light-novel folder for a manga = %d %s, want 400", rec.Code, rec.Body.String())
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

// A title on a reading list is followed with its lists; it can't be removed here (409 ON_A_LIST),
// its settings give it a record, and back to the defaults the record goes. Added by hand too, removing
// it by hand leaves it followed through the list.
func TestBooks_ListTitles(t *testing.T) {
	var sent []string
	fakeBooksAniList(t, &sent)
	cfg := files.DefaultConfig()
	cfg.BooksEnabled = true
	cfg.AnilistUsernames = []string{"reader"}
	server := booksServer(t, cfg)
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		payload := `{"data":{"Page":{"media":[]}}}`
		if strings.Contains(string(body), "GetReadingList") {
			payload = `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"mediaList":[{"status":"CURRENT","progress":5,"progressVolumes":1,` +
				`"media":{"id":30013,"status":"RELEASING","format":"MANGA","title":{"english":"One Piece"},"synonyms":[]}}]}}}`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	defer restore()
	daemon.BookVerification(t.Context(), server.FileManager, nil)
	defer daemon.BookVerification(t.Context(), &mockFileManager{configs: files.DefaultConfig()}, nil) // books off: clears the check

	rec := booksRequest(t, handleBooks(server), http.MethodGet, "/api/v1/books", "", "")
	var resp struct {
		Data daemon.BooksStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data.Titles) != 1 || resp.Data.ListsReadAt == nil || len(resp.Data.Titles[0].Lists) != 1 || resp.Data.Titles[0].ByHand {
		t.Fatalf("GET /books = %+v", resp.Data)
	}
	if rec := booksRequest(t, handleBook(server), http.MethodDelete, "/api/v1/books/30013", "", "30013"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ON_A_LIST") {
		t.Fatalf("remove a list title = %d %s, want 409 ON_A_LIST", rec.Code, rec.Body.String())
	}
	h := handleBookSettings(server)
	if rec := booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"auto_download":"off"}`, "30013"); rec.Code != http.StatusOK {
		t.Fatalf("settings of a list title = %d %s", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, h, http.MethodPut, "/api/v1/books/30013/settings", `{"auto_download":"default"}`, "30013"); rec.Code != http.StatusOK {
		t.Fatalf("back to default = %d %s", rec.Code, rec.Body.String())
	}
	if ids, _ := daemon.FollowedBookIDs(); !ids[30013] {
		t.Error("the list title stopped being followed")
	}
	// By hand too (its media comes from the list's read), then removed by hand: still followed.
	if rec := booksRequest(t, handleBooks(server), http.MethodPost, "/api/v1/books", `{"media_id":30013}`, ""); rec.Code != http.StatusCreated {
		t.Fatalf("add a list title by hand = %d %s", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, handleBook(server), http.MethodDelete, "/api/v1/books/30013", "", "30013"); rec.Code != http.StatusOK {
		t.Fatalf("remove it by hand = %d %s", rec.Code, rec.Body.String())
	}
	if ids, _ := daemon.FollowedBookIDs(); !ids[30013] {
		t.Error("removed by hand, the list title stopped being followed")
	}
}

// book_statuses: AniList's list statuses only; a body without the field (a tab older than it) keeps
// the saved ones, and an empty list is kept as "read no reading list".
func TestUpdateConfig_BookStatuses(t *testing.T) {
	saved := files.DefaultConfig()
	saved.CompletedAnimePath = t.TempDir()
	saved.BookStatuses = []string{"CURRENT"}
	fm := &mockFileManager{configs: saved}
	server := &Server{State: daemon.NewState(), FileManager: fm}

	c := *saved
	c.BookStatuses = []string{"READING"}
	if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest {
		t.Fatalf("an unknown status = %d, want 400", w.Code)
	}
	c.BookStatuses = nil
	if w := putConfig(t, server, &c); w.Code != http.StatusOK || len(fm.configs.BookStatuses) != 1 || fm.configs.BookStatuses[0] != "CURRENT" {
		t.Fatalf("absent = %d %v, want the saved [CURRENT]", w.Code, fm.configs.BookStatuses)
	}
	c.BookStatuses = []string{}
	if w := putConfig(t, server, &c); w.Code != http.StatusOK || fm.configs.BookStatuses == nil || len(fm.configs.BookStatuses) != 0 {
		t.Fatalf("empty = %d %v, want kept empty", w.Code, fm.configs.BookStatuses)
	}
}

// A download needs a books folder: without one it is 409 NO_BOOKS_FOLDER and nothing is added.
func TestBooks_DownloadNeedsABooksFolder(t *testing.T) {
	var sent []string
	fakeBooksAniList(t, &sent)
	server := booksServer(t, nil)
	daemon.SetBookDownloadStore(files.NewBookDownloadStore(filepath.Join(t.TempDir(), files.BookDownloadsFileName)))
	t.Cleanup(func() { daemon.SetBookDownloadStore(nil) })
	server.Torrents = torrents.NewFakeBackend()
	body := `{"nyaa_id":21,"magnet":"magnet:?xt=urn:btih:` + strings.Repeat("a", 40) + `"}`
	rec := booksRequest(t, handleBookDownload(server), http.MethodPost, "/api/v1/books/30013/download", body, "30013")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "NO_BOOKS_FOLDER") {
		t.Fatalf("download = %d %s, want 409 NO_BOOKS_FOLDER", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, handleBookDownload(server), http.MethodPost, "/api/v1/books/30013/download", `{}`, "30013"); rec.Code != http.StatusBadRequest {
		t.Fatalf("no nyaa_id = %d, want 400", rec.Code)
	}
}

// A body from a page older than the books settings keeps them as saved: books stay on.
func TestUpdateConfig_KeepsBookSettingsAnOldPageDoesNotSend(t *testing.T) {
	saved := files.DefaultConfig()
	saved.CompletedAnimePath = t.TempDir()
	saved.BooksEnabled, saved.BookSearchBudget = true, 20
	saved.BookDailyScan, saved.BookScanMaxMB, saved.BookScanExclude = true, 900, []string{"AVIF"}
	fm := &mockFileManager{configs: saved}
	server := &Server{State: daemon.NewState(), FileManager: fm}

	body, _ := json.Marshal(saved)
	var m map[string]any
	_ = json.Unmarshal(body, &m)
	for k := range m {
		if strings.HasPrefix(k, "book") {
			delete(m, k)
		}
	}
	old, _ := json.Marshal(m)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/config", strings.NewReader(string(old)))
	rec := httptest.NewRecorder()
	handleUpdateConfig(server)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}
	if c := fm.configs; !c.BooksEnabled || c.BookSearchBudget != 20 || !c.BookSearchQueue || !c.BookSweepLiterature || !c.BookReadVolumes || c.BookLeftList != files.BookLeftKeep {
		t.Fatalf("saved = %+v", c)
	}
	if c := fm.configs; !c.BookDailyScan || c.BookScanMaxMB != 900 || len(c.BookScanExclude) != 1 || !c.BookScanUnmatched || len(c.BookScanKinds) != 2 {
		t.Fatalf("daily scan settings = %v %d %v %v %v", c.BookDailyScan, c.BookScanMaxMB, c.BookScanExclude, c.BookScanUnmatched, c.BookScanKinds)
	}
}

// The daily scan's filters: kinds known, formats tidied, sizes in order.
func TestUpdateConfig_BookScanFilters(t *testing.T) {
	saved := files.DefaultConfig()
	saved.CompletedAnimePath = t.TempDir()
	fm := &mockFileManager{configs: saved}
	server := &Server{State: daemon.NewState(), FileManager: fm}

	c := *saved
	c.BookScanKinds = []string{"comic"}
	if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest {
		t.Fatalf("an unknown kind = %d, want 400", w.Code)
	}
	c.BookScanKinds = []string{"manga", "manga"}
	c.BookScanMinMB, c.BookScanMaxMB = 500, 100
	if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest {
		t.Fatalf("min above max = %d, want 400", w.Code)
	}
	c.BookScanMinMB = 0
	c.BookScanFormats = []string{".CBZ", "epub", "cbz"}
	c.BookScanExclude = []string{" AVIF ", ""}
	if w := putConfig(t, server, &c); w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body.String())
	}
	got := fm.configs
	if strings.Join(got.BookScanKinds, ",") != "manga" || strings.Join(got.BookScanFormats, ",") != "cbz,epub" || strings.Join(got.BookScanExclude, ",") != "AVIF" {
		t.Fatalf("saved kinds %v formats %v exclude %v", got.BookScanKinds, got.BookScanFormats, got.BookScanExclude)
	}
	c.BookScanFormats = []string{"c b z"}
	if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest {
		t.Fatalf("a bad format = %d, want 400", w.Code)
	}
}

// The past scan's endpoints: nothing run yet, a bad request is 400, no books folder 409, and stop
// with nothing running says so (decisions/292).
func TestBooks_PastScanEndpoints(t *testing.T) {
	cfg := files.DefaultConfig()
	cfg.BooksEnabled = true
	server := booksServer(t, cfg)
	daemon.SetBookDownloadStore(files.NewBookDownloadStore(filepath.Join(t.TempDir(), files.BookDownloadsFileName)))
	t.Cleanup(func() { daemon.SetBookDownloadStore(nil) })
	server.Torrents = torrents.NewFakeBackend()

	rec := booksRequest(t, handleBookPastScan(server), http.MethodGet, "/api/v1/books/past-scan", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"running":false`) {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, handleBookPastScan(server), http.MethodPost, "/api/v1/books/past-scan", `{"pages":101}`, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "NO_BOOKS_FOLDER") {
		t.Fatalf("no books folder = %d %s, want 409 NO_BOOKS_FOLDER", rec.Code, rec.Body.String())
	}
	cfg.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: t.TempDir(), Kind: files.RootKindBooks}}
	if rec := booksRequest(t, handleBookPastScan(server), http.MethodPost, "/api/v1/books/past-scan", `{"pages":101}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("101 pages = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if rec := booksRequest(t, handleBookPastScan(server), http.MethodPost, "/api/v1/books/past-scan", `{bad`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body = %d, want 400", rec.Code)
	}
	if rec := booksRequest(t, handleBookPastScanStop(server), http.MethodPost, "/api/v1/books/past-scan/stop", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"stopped":false`) {
		t.Fatalf("stop = %d %s", rec.Code, rec.Body.String())
	}
}

// A books folder's book_kinds and layout: known values only, on books folders only; both kinds saves
// as none listed (decisions/295).
func TestUpdateConfig_BookFolderKindsAndLayout(t *testing.T) {
	saved := files.DefaultConfig()
	saved.CompletedAnimePath = t.TempDir()
	fm := &mockFileManager{configs: saved}
	server := &Server{State: daemon.NewState(), FileManager: fm}
	books := t.TempDir()

	c := *saved
	c.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: books, Kind: files.RootKindBooks, BookKinds: []string{"comics"}}}
	if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest {
		t.Fatalf("an unknown book kind = %d, want 400", w.Code)
	}
	c.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: books, Kind: files.RootKindBooks, Layout: "nested"}}
	if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest {
		t.Fatalf("an unknown layout = %d, want 400", w.Code)
	}
	c.DownloadRoots = []files.DownloadRoot{{Name: "anime", Path: t.TempDir(), Layout: files.RootLayoutFlat}}
	if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest {
		t.Fatalf("a layout on an anime folder = %d, want 400", w.Code)
	}
	// Flat takes one kind: a manga and a light novel of one name would share a series folder.
	for _, kinds := range [][]string{nil, {"light_novel", "manga"}} {
		c.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: books, Kind: files.RootKindBooks, Layout: files.RootLayoutFlat, BookKinds: kinds}}
		if w := putConfig(t, server, &c); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "takes one kind") {
			t.Fatalf("a flat folder taking %v = %d %s, want 400", kinds, w.Code, w.Body.String())
		}
	}
	c.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: books, Kind: files.RootKindBooks, BookKinds: []string{"light_novel", "manga"}}}
	if w := putConfig(t, server, &c); w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body.String())
	}
	if r := fm.configs.DownloadRoots[0]; r.BookKinds != nil || r.Layout != files.RootLayoutKindFolders {
		t.Errorf("saved %+v, want both kinds as none listed", r)
	}
	c.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: books, Kind: files.RootKindBooks, Layout: files.RootLayoutFlat, BookKinds: []string{"manga"}}}
	if w := putConfig(t, server, &c); w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body.String())
	}
	if r := fm.configs.DownloadRoots[0]; len(r.BookKinds) != 1 || r.Layout != files.RootLayoutFlat {
		t.Errorf("saved %+v, want manga only and the flat layout", r)
	}
}

// Any series is followed by its name and kind, with no AniList request; the body is an id or a name,
// never both; the search marks it followed under its own id (decisions/296).
func TestBooks_FollowByName(t *testing.T) {
	var sent []string
	fakeBooksAniList(t, &sent)
	server := booksServer(t, nil)
	h := handleBooks(server)
	for body, want := range map[string]int{
		`{}`:                                  http.StatusBadRequest,
		`{"media_id":1,"name":"Title"}`:       http.StatusBadRequest,
		`{"media_id":-4}`:                     http.StatusBadRequest,
		`{"name":"Title"}`:                    http.StatusBadRequest,
		`{"name":"Title","kind":"comic"}`:     http.StatusBadRequest,
		`{"name":"!!!","kind":"manga"}`:       http.StatusBadRequest,
		`{"name":"My Series","kind":"manga"}`: http.StatusCreated,
		`{"media_id":2000000005}`:             http.StatusNotFound,
	} {
		if rec := booksRequest(t, h, http.MethodPost, "/api/v1/books", body, ""); rec.Code != want {
			t.Errorf("POST %s = %d %s, want %d", body, rec.Code, rec.Body, want)
		}
	}
	if rec := booksRequest(t, h, http.MethodPost, "/api/v1/books", `{"name":"my series!","kind":"manga"}`, ""); rec.Code != http.StatusConflict {
		t.Errorf("followed twice = %d, want 409", rec.Code)
	}
	if len(sent) != 0 {
		t.Errorf("AniList was asked %d times", len(sent))
	}

	daemon.SetBookDetails(func(string) ([]kitsu.Manga, error) {
		return []kitsu.Manga{{ID: "9", Canonical: "My Series", Names: []string{"My Series"}, Subtype: "manga"}}, nil
	}, nil)
	t.Cleanup(noKitsu)
	rec := booksRequest(t, handleBookSearch(server), http.MethodGet, "/api/v1/books/search?q=my+series", "", "")
	var resp struct {
		Data []BookSearchResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	last := resp.Data[len(resp.Data)-1]
	if last.Source != daemon.BookSourceKitsu || last.Id != files.KitsuBookIDBase+9 || !last.Followed || last.FollowedID < files.NamedBookIDBase {
		t.Errorf("Kitsu's title in the search = %+v, want it followed under the name's id", last)
	}
}
