package daemon

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// A later category is searched only when the earlier ones found nothing (decisions/180).
func TestCategoryFallback_OnlyWhenEarlierCategoriesFoundNothing(t *testing.T) {
	all := categoryFallback{sections: nyaa.Sections{Categories: []string{"english", "non-english", "raw"}}}
	found := map[string][]nyaa.TorrentResult{
		nyaa.CategoryNonEnglish: {{Name: "Show - 01 VOSTFR"}},
		nyaa.CategoryRaw:        {{Name: "Show - 01 RAW"}},
	}
	var asked []string
	got := all.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		asked = append(asked, scope.Category)
		return found[scope.Category], true
	})
	if len(got) != 1 || got[0].Name != "Show - 01 VOSTFR" {
		t.Fatalf("got %+v, want the non-English release", got)
	}
	if !slices.Equal(asked, []string{"english", "non-english"}) {
		t.Fatalf("asked %v: raw must wait while non-English has a release", asked)
	}

	found[nyaa.CategoryEnglish] = []nyaa.TorrentResult{{Name: "[SubsPlease] Show - 01"}}
	asked = nil
	got = all.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		asked = append(asked, scope.Category)
		return found[scope.Category], true
	})
	if len(got) != 1 || !slices.Equal(asked, []string{"english"}) {
		t.Fatalf("got %+v after asking %v: an English release ends the search", got, asked)
	}
}

// Nyaa not answering for a category isn't "no release there": the later categories wait, or a raw
// would be taken while an English release may exist.
func TestCategoryFallback_StopsWhenNyaaDidNotAnswer(t *testing.T) {
	var asked []string
	got := fallbackFor(nil, nyaa.Sections{Categories: []string{"english", "raw"}}).run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		asked = append(asked, scope.Category)
		if scope.Category == nyaa.CategoryRaw {
			return []nyaa.TorrentResult{{Name: "raw"}}, true
		}
		return nil, false
	})
	if got != nil || !slices.Equal(asked, []string{"english"}) {
		t.Fatalf("got %+v after asking %v, want nothing after English failed", got, asked)
	}
}

// "Found nothing" is nothing the pass can take: English releases that are all dead or too big send
// the search on to raws, the old-anime case the categories are for. When no category has anything,
// the first rows still come back, so the pass's filters report what they cut.
func TestCategoryFallback_DeadOrOversizedReleasesAreNothing(t *testing.T) {
	f := fallbackFor(&files.Config{MinSeeders: 3, MaxEpisodeTorrentSizeGB: 5, MaxBatchTorrentSizeGB: 100}, nyaa.Sections{Categories: []string{"english", "raw"}})
	english := []nyaa.TorrentResult{
		{Name: "[Old] Show - 01", Seeders: "1", Size: 300 << 20},
		{Name: "[Remux] Show - 01", Seeders: "40", Size: 8 << 30},
	}
	raw := []nyaa.TorrentResult{{Name: "[Raws] Show - 01", Seeders: "12", Size: 500 << 20}}
	var asked []string
	got := f.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		asked = append(asked, scope.Category)
		if scope.Category == nyaa.CategoryRaw {
			return raw, true
		}
		return english, true
	})
	if len(got) != 1 || got[0].Name != raw[0].Name || !slices.Equal(asked, []string{"english", "raw"}) {
		t.Fatalf("got %v after asking %v, want the live raw", got, asked)
	}

	// A pack is held to the pack ceiling, not the episode one.
	pack := []nyaa.TorrentResult{{Name: "[Group] Show (Batch)", Seeders: "20", Size: 40 << 30, IsBatch: true}}
	asked = nil
	got = f.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		asked = append(asked, scope.Category)
		return pack, true
	})
	if len(got) != 1 || !slices.Equal(asked, []string{"english"}) {
		t.Fatalf("got %v after asking %v, want the English pack", got, asked)
	}

	asked = nil
	got = f.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		asked = append(asked, scope.Category)
		if scope.Category == nyaa.CategoryRaw {
			return nil, true
		}
		return english, true
	})
	if len(got) != 2 || got[0].Name != english[0].Name {
		t.Fatalf("got %v, want the English rows back for the filters to report", got)
	}
}

// An episode's category counts as answered only when every query in it was: an empty offset query
// says nothing about the episode's own number when that one errored, so raws wait.
func TestSearchSingleEpisode_FailedPrimaryQueryHoldsTheLaterCategories(t *testing.T) {
	var asked []string
	empty := previewListingHTML()
	defer nyaa.MockNyaaHttpGet(func(raw string) (*http.Response, error) {
		u, _ := url.Parse(raw)
		q := u.Query()
		asked = append(asked, q.Get("c")+" "+q.Get("q"))
		if q.Get("c") == "1_2" && strings.HasSuffix(q.Get("q"), " 1") {
			return nil, io.ErrUnexpectedEOF
		}
		body := empty
		if q.Get("c") == "1_4" {
			body = stoneOceanRows()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})()
	titles, relations := stoneOceanMedia()
	f := categoryFallback{sections: nyaa.Sections{Categories: []string{"english", "raw"}}}
	results := searchNyaaForSingleEpisode(f, anilist.AiringNode{Episode: 1}, anilist.Media{Title: titles, Relations: relations, Format: anilist.MediaFormatONA}, nil, 26)
	if len(results) != 0 {
		t.Fatalf("got %v, want nothing while English's own query failed", torrentNames(results))
	}
	for _, a := range asked {
		if strings.HasPrefix(a, "1_4 ") {
			t.Fatalf("raw searched after English failed: %v", asked)
		}
	}
	if !slices.ContainsFunc(asked, func(a string) bool { return strings.HasPrefix(a, "1_2 ") && strings.HasSuffix(a, " 13") }) {
		t.Fatalf("the offset query didn't run, so the test proves nothing: %v", asked)
	}
}

// A queue with its own categories searches them; the others (the default queue included) follow
// config.json's.
func TestSearchSections_QueueOwnOrGlobal(t *testing.T) {
	cfg := &files.Config{NyaaSections: nyaa.Sections{Categories: []string{"english", "non-english"}}}
	raws := nyaa.Sections{Categories: []string{"raw"}, TrustedOnly: true}
	if got := searchSections(cfg, files.DownloadQueue{ID: "raws", NyaaSections: &raws}); !slices.Equal(got.Categories, raws.Categories) || !got.TrustedOnly {
		t.Fatalf("queue's own = %+v, want %+v", got, raws)
	}
	if got := searchSections(cfg, files.DownloadQueue{ID: files.DefaultQueueID}); !slices.Equal(got.Categories, cfg.NyaaSections.Categories) {
		t.Fatalf("default queue = %+v, want the global %+v", got, cfg.NyaaSections)
	}
	if got := searchSections(nil, files.DownloadQueue{}); !slices.Equal(got.Scopes(), []nyaa.Scope{nyaa.EnglishScope}) {
		t.Fatalf("no config = %+v, want English only", got)
	}
}

// The pass's searcher asks Nyaa in the queue's categories, in order, until one has a release.
func TestQueueSearcher_SearchesTheQueuesCategoriesInOrder(t *testing.T) {
	var asked []string
	empty := previewListingHTML()
	raw := previewListingHTML(previewListingRow(7, "[Ohys-Raws] Show - 03 (BS11 1280x720 x264 AAC).mp4", "300 MiB", "40", "1"))
	defer nyaa.MockNyaaHttpGet(func(raw0 string) (*http.Response, error) {
		u, _ := url.Parse(raw0)
		asked = append(asked, u.Query().Get("c")+" f="+u.Query().Get("f"))
		body := empty
		if u.Query().Get("c") == "1_4" && u.Query().Get("p") == "" {
			body = raw
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})()
	raws := nyaa.Sections{Categories: []string{"raw", "english"}, TrustedOnly: true}
	searcher := queueSearcherFor(&files.Config{}, files.DownloadQueue{ID: "raws", NyaaSections: &raws}, anilist.MediaList{})
	results := searcher.searchAnime(anilist.Media{Title: anilist.Title{Romaji: strPtr("Show")}}, []int{3})
	if len(results) != 1 || results[0].Category != nyaa.CategoryRaw {
		t.Fatalf("results %+v, want the raw episode", results)
	}
	if len(asked) == 0 || asked[0] != "1_2 f=2" || asked[len(asked)-1] != "1_4 f=2" || slices.Contains(asked, "1_3 f=2") {
		t.Fatalf("requests %v: want English first, then raw, trusted only, never non-English", asked)
	}
}

// A hand pick ignores the limits (decisions/160): its walk stops at English releases the limits
// cut, instead of replacing them with raws.
func TestCategoryFallback_HandPickCountsAnyRow(t *testing.T) {
	f := fallbackFor(&files.Config{MinSeeders: 3}, nyaa.Sections{Categories: []string{"english", "raw"}}).anyRow()
	var asked []string
	got := f.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		asked = append(asked, scope.Category)
		return []nyaa.TorrentResult{{Name: scope.Category, Seeders: "1"}}, true
	})
	if len(got) != 1 || got[0].Name != "english" || !slices.Equal(asked, []string{"english"}) {
		t.Fatalf("got %v after asking %v, want the dead English release", got, asked)
	}
}
