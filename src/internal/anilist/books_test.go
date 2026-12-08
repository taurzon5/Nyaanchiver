package anilist

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A title read through the books side never lands in the anime caches: the anime by-id cache would
// store it as "AniList doesn't know this anime" (decisions/229).
func TestGetBooksByIDs_KeepsOutOfTheAnimeCaches(t *testing.T) {
	restore := MockAniListDo(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(body), "type: MANGA") {
			t.Errorf("a books read asked for something else: %s", body)
		}
		payload := `{"data":{"Page":{"media":[{"id":30013,"status":"FINISHED","format":"MANGA","title":{"romaji":"ONE PIECE"},"synonyms":[],"volumes":111}]}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	defer restore()

	got, err := GetBooksByIDs([]int{30013, 99}, PriorityCritical)
	if err != nil {
		t.Fatal(err)
	}
	if got[30013] == nil || got[30013].Kind() != BookKindManga || got[30013].Volumes == nil || *got[30013].Volumes != 111 {
		t.Fatalf("30013 = %+v", got[30013])
	}
	if v, ok := got[99]; !ok || v != nil {
		t.Fatalf("an unknown id = %v %v, want present and nil", v, ok)
	}
	for _, id := range []int{30013, 99} {
		if _, ok := mediaByIDCache.get(strconv.Itoa(id)); ok {
			t.Errorf("id %d landed in the anime cache", id)
		}
	}
}

func TestBookMedia_KindAndName(t *testing.T) {
	romaji, native := "Kusuriya no Hitorigoto", "薬屋のひとりごと"
	novel := BookMedia{Id: 1, Format: MediaFormatNovel, Title: Title{Romaji: &romaji, Native: &native}}
	if novel.Kind() != BookKindLightNovel || novel.Name() != romaji {
		t.Errorf("novel = %s %q", novel.Kind(), novel.Name())
	}
	oneShot := BookMedia{Id: 2, Format: MediaFormatOneShot, Title: Title{Native: &native}}
	if oneShot.Kind() != BookKindManga || oneShot.Name() != native {
		t.Errorf("one-shot = %s %q", oneShot.Kind(), oneShot.Name())
	}
	if (BookMedia{Id: 3}).Name() != "#3" {
		t.Error("a title with no names")
	}
}

// fakeReadingLists answers AniList's MANGA list for user "reader" (one manga, 3 volumes read), MAL's
// manga list for user "malreader" (MAL manga 1 and 2: reading and dropped) and the id mapping (MAL
// manga 1 is AniList 30001; MAL manga 2 has none). Every request goes into sent.
func fakeReadingLists(t *testing.T, sent *[]string) {
	t.Helper()
	restore := MockAniListDo(func(req *http.Request) (*http.Response, error) {
		var payload string
		if strings.Contains(req.URL.Host, "myanimelist") {
			*sent = append(*sent, req.URL.String())
			payload = `[{"manga_id":1,"status":1,"num_read_volumes":2,"num_read_chapters":15,"is_rereading":0},` +
				`{"manga_id":2,"status":4,"num_read_volumes":0,"num_read_chapters":0,"is_rereading":0}]`
		} else {
			body, _ := io.ReadAll(req.Body)
			*sent = append(*sent, string(body))
			switch {
			case strings.Contains(string(body), "GetReadingList"):
				payload = `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"mediaList":[{"status":"CURRENT","progress":20,"progressVolumes":3,` +
					`"media":{"id":30013,"status":"RELEASING","format":"MANGA","title":{"romaji":"ONE PIECE"},"synonyms":[]}}]}}}`
			case strings.Contains(string(body), "MapMALMangaIDs"):
				payload = `{"data":{"Page":{"media":[{"id":30001,"idMal":1}]}}}`
			default:
				payload = `{"data":{"Page":{"media":[{"id":30001,"status":"FINISHED","format":"NOVEL","title":{"romaji":"Mapped Novel"},"synonyms":[],"volumes":5}]}}}`
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	t.Cleanup(restore)
}

// AniList's reading list is the MANGA list, with the volumes read, and it never touches the anime
// list caches (decisions/229).
func TestGetReadingList(t *testing.T) {
	var sent []string
	fakeReadingLists(t, &sent)
	list, err := GetReadingList("reader", []string{"CURRENT", "PLANNING"})
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if e := list[0]; e.Media.Id != 30013 || e.ProgressVolumes != 3 || e.Progress != 20 || e.Status != MediaListStatusCurrent {
		t.Errorf("entry = %+v", e)
	}
	if !strings.Contains(sent[0], "type: MANGA") {
		t.Errorf("the list query didn't ask for MANGA: %s", sent[0])
	}
	if _, ok := passListCache.getStale(readingListKey("anilist", "reader", []string{"CURRENT", "PLANNING"})); ok {
		t.Error("the reading list landed in the anime list cache")
	}
	// The second read in the TTL is the cache's.
	if _, err := GetReadingList("reader", []string{"CURRENT", "PLANNING"}); err != nil || len(sent) != 1 {
		t.Errorf("second read: %v, %d requests", err, len(sent))
	}
	if list, err := GetReadingList("reader", nil); err != nil || list != nil {
		t.Errorf("no statuses = %v %v, want nothing read", list, err)
	}
}

// MAL's manga list keeps the statuses asked, maps MAL manga ids through their own cache (not the MAL
// anime id map: the two namespaces overlap), and drops what AniList has no counterpart for.
func TestGetMALReadingList(t *testing.T) {
	var sent []string
	fakeReadingLists(t, &sent)
	list, err := GetMALReadingList("malreader", []string{"CURRENT"})
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if e := list[0]; e.Media.Id != 30001 || e.Media.Kind() != BookKindLightNovel || e.ProgressVolumes != 2 || e.Progress != 15 {
		t.Errorf("entry = %+v", e)
	}
	if !strings.Contains(sent[0], "/mangalist/malreader/load.json") {
		t.Errorf("first request = %s, want MAL's manga list", sent[0])
	}
	if _, ok := malIDMapCache.getStale("1"); ok {
		t.Error("a MAL manga id landed in the MAL anime id map")
	}
	// Dropped (MAL manga 2) wasn't asked for: no mapping request for it.
	for _, s := range sent {
		if strings.Contains(s, "MapMALMangaIDs") && strings.Contains(s, "2]") {
			t.Errorf("mapped a title outside the statuses: %s", s)
		}
	}
}

// A MAL manga list that keeps sending full pages stops at the page cap with an error, and the reading
// list falls back to its stale copy, as the anime list does (decisions/118).
func TestGetMALReadingList_EndlessPagesFailAtTheCap(t *testing.T) {
	fullPage := make([]string, malPageSize)
	for i := range fullPage {
		fullPage[i] = `{"manga_id":` + strconv.Itoa(i+1) + `,"status":1,"num_read_volumes":0,"num_read_chapters":0,"is_rereading":0}`
	}
	endless, malCalls := false, 0
	restore := MockAniListDo(func(req *http.Request) (*http.Response, error) {
		var payload string
		var body []byte
		if req.Body != nil {
			body, _ = io.ReadAll(req.Body)
		}
		switch {
		case strings.Contains(req.URL.Host, "myanimelist") && endless:
			malCalls++
			if malCalls > maxMALListPages+5 {
				t.Fatalf("still fetching MAL pages after %d", malCalls)
			}
			payload = "[" + strings.Join(fullPage, ",") + "]"
		case strings.Contains(req.URL.Host, "myanimelist"):
			payload = `[{"manga_id":1,"status":1,"num_read_volumes":2,"num_read_chapters":15,"is_rereading":0}]`
		case endless:
			t.Errorf("the endless list reached AniList: %s", body)
		case strings.Contains(string(body), "MapMALMangaIDs"):
			payload = `{"data":{"Page":{"media":[{"id":30001,"idMal":1}]}}}`
		default:
			payload = `{"data":{"Page":{"media":[{"id":30001,"status":"FINISHED","format":"NOVEL","title":{"romaji":"Mapped Novel"},"synonyms":[],"volumes":5}]}}}`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	t.Cleanup(restore)

	statuses := []string{"CURRENT"}
	if _, err := GetMALReadingList("malreader", statuses); err != nil {
		t.Fatalf("the first read had to succeed: %v", err)
	}
	key := readingListKey("mal", "malreader", statuses)
	stored, _ := readingListCache.getStale(key)
	readingListCache.set(key, stored, -time.Second)
	malMangaListCache.clear()
	endless = true

	list, err := GetMALReadingList("malreader", statuses)
	if !errors.Is(err, ErrFromCache) || len(list) != 1 || list[0].Media.Id != 30001 {
		t.Fatalf("past the cap = %+v, %v; want the stale list and ErrFromCache", list, err)
	}
	if malCalls != maxMALListPages {
		t.Fatalf("want %d MAL pages fetched, got %d", maxMALListPages, malCalls)
	}
	malCalls = 0
	if _, err := GetMALReadingList("fresh", statuses); err == nil || errors.Is(err, ErrFromCache) {
		t.Fatalf("no stale copy: want a plain error at the page cap, got %v", err)
	}
}

// A MAL account with no manga (one kept for anime only) is read every bookListTTL like any list,
// not on every check: its empty list is kept too (decisions/230).
func TestGetMALReadingList_KeepsAnEmptyList(t *testing.T) {
	malReads := 0
	restore := MockAniListDo(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Host, "myanimelist") {
			t.Errorf("an empty MAL list asked AniList: %s", req.URL)
		}
		malReads++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[]`))}, nil
	})
	t.Cleanup(restore)
	for range 2 {
		if list, err := GetMALReadingList("animeonly", []string{"CURRENT"}); !errors.Is(err, ErrMALEmpty) || list != nil {
			t.Fatalf("empty MAL list = %v, %v; want ErrMALEmpty", list, err)
		}
	}
	if malReads != 1 {
		t.Errorf("MAL's manga list was fetched %d times in the TTL, want 1", malReads)
	}
}
