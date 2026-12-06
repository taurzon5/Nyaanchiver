package daemon

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// configOnlyFileManager answers LoadConfigs with cfg; the rest is the episodes mock's.
type configOnlyFileManager struct {
	mockFileManagerForEpisodes
	cfg *files.Config
}

func (m *configOnlyFileManager) LoadConfigs() (*files.Config, error) { return m.cfg, nil }

// fakeBookLists answers AniList's reading list for "reader" with title 30013, or fails when fail
// is set; calls counts the requests.
func fakeBookLists(t *testing.T, fail *bool, calls *int) {
	t.Helper()
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		*calls++
		if *fail {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		payload := `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"mediaList":[{"status":"CURRENT","progress":0,"progressVolumes":3,` +
			`"media":{"id":30013,"status":"RELEASING","format":"MANGA","title":{"romaji":"ONE PIECE"},"synonyms":[]}}]}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	t.Cleanup(restore)
	t.Cleanup(func() { lastBookCheck.Store(nil) })
}

// The book check reads the reading lists only with books on, keeps the titles in memory, and a list
// that fails keeps the last check's titles and says so in its own error.
func TestBookVerification(t *testing.T) {
	fail, calls := false, 0
	fakeBookLists(t, &fail, &calls)
	cfg := files.DefaultConfig()
	cfg.AnilistUsernames = []string{"reader"}
	fm := &configOnlyFileManager{cfg: cfg}

	BookVerification(context.Background(), fm, nil)
	if calls != 0 || lastBookCheck.Load() != nil {
		t.Fatalf("books off: %d requests, check %+v; want none", calls, lastBookCheck.Load())
	}

	cfg.BooksEnabled = true
	BookVerification(context.Background(), fm, nil)
	r := lastBookCheck.Load()
	if r == nil || r.Err != "" || len(r.Titles) != 1 || r.Titles[30013].Lists[0].Account != "anilist:reader" || r.Titles[30013].Lists[0].ProgressVolumes != 3 {
		t.Fatalf("check = %+v", r)
	}

	// The cached list serves within its 30 minutes: the next check asks nothing.
	before := calls
	BookVerification(context.Background(), fm, nil)
	if calls != before {
		t.Errorf("a check within the list's TTL made %d requests", calls-before)
	}

	// A failing read (the cache cleared, AniList down) keeps the last titles, with the error.
	anilist.MockAniListDo(nil)()
	fail = true
	fakeBookLists(t, &fail, &calls)
	BookVerification(context.Background(), fm, nil)
	r = lastBookCheck.Load()
	if r == nil || r.Err == "" || len(r.Titles) != 1 {
		t.Fatalf("after a failed read: %+v, want the last titles and an error", r)
	}
}

// When one account's list fails, only that account's titles carry over: a title taken off a list that
// read fine is gone, even while another list failed (decisions/230).
func TestBookVerification_CarriesOverOnlyTheFailedAccount(t *testing.T) {
	round := 1
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		bob := strings.Contains(string(body), `"bob"`)
		if round == 2 && bob {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		entries := ""
		switch {
		case bob:
			entries = `{"status":"CURRENT","progress":0,"progressVolumes":0,"media":{"id":2,"format":"MANGA","title":{"romaji":"Bob's"},"synonyms":[]}}`
		case round == 1:
			entries = `{"status":"CURRENT","progress":0,"progressVolumes":0,"media":{"id":1,"format":"MANGA","title":{"romaji":"Alice's"},"synonyms":[]}}`
		}
		payload := `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"mediaList":[` + entries + `]}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	defer restore()
	defer lastBookCheck.Store(nil)
	cfg := files.DefaultConfig()
	cfg.BooksEnabled = true
	cfg.AnilistUsernames = []string{"alice", "bob"}
	fm := &configOnlyFileManager{cfg: cfg}

	BookVerification(context.Background(), fm, nil)
	if r := lastBookCheck.Load(); len(r.Titles) != 2 {
		t.Fatalf("first check = %+v", r.Titles)
	}
	anilist.MockAniListDo(nil) // keep the transport, drop the 30-minute list cache
	round = 2
	restore2 := anilist.MockAniListDo(nil)
	defer restore2()
	BookVerification(context.Background(), fm, nil)
	r := lastBookCheck.Load()
	if _, ok := r.Titles[1]; ok {
		t.Error("alice took her title off her list, and it stayed because bob's list failed")
	}
	if b, ok := r.Titles[2]; !ok || len(b.Lists) != 1 || b.Lists[0].Account != "anilist:bob" {
		t.Errorf("bob's title = %+v, want kept from the last check", b)
	}
	if r.Err == "" {
		t.Error("bob's failed read left no error")
	}
}
