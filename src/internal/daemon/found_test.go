package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func strp(s string) *string { return &s }

func foundAnime(id int, romaji string, episodes int) anilist.MediaList {
	return anilist.MediaList{Media: anilist.Media{Id: id, Title: anilist.Title{Romaji: strp(romaji)}, Episodes: &episodes,
		Format: anilist.MediaFormatTV}}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// withFoundStore sets a found_files.json in a temp folder, no AniList (lookupSeries answers
// nothing) and the search candidates cleared.
func withFoundStore(t *testing.T) *files.FoundStore {
	t.Helper()
	store := files.NewFoundStore(filepath.Join(t.TempDir(), files.FoundFilesFileName))
	SetFoundStore(store)
	restoreAniList := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("no AniList in this test")
	})
	foundSearches.Lock()
	foundSearches.byAnime = nil
	foundSearches.Unlock()
	foundNyaaDownUntil.Store(0)
	t.Cleanup(func() {
		SetFoundStore(nil)
		restoreAniList()
		RememberCheckedAnimes(nil)
		foundNyaaDownUntil.Store(0)
	})
	return store
}

// nyaaAnswering503 makes every Nyaa request fail with 503 and counts them.
func nyaaAnswering503(t *testing.T) *int {
	t.Helper()
	calls := 0
	restore := nyaa.MockNyaaHttpGet(func(string) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	t.Cleanup(restore)
	return &calls
}

// waitingFoundFile scans one file of anime 1 into the store, its anime set by hand.
func waitingFoundFile(t *testing.T, store *files.FoundStore) string {
	t.Helper()
	RememberCheckedAnimes([]anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)})
	path := filepath.Join(t.TempDir(), "Frieren", "ep3.mkv")
	writeFile(t, path, "episode three bytes")
	if _, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, nil, filepath.Dir(filepath.Dir(path)), nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SetFoundAnime(files.FoundFileID(path), 1, false); err != nil {
		t.Fatal(err)
	}
	return path
}

// While Nyaa answers the .torrent files with errors, the found files' work waits instead of taking
// the worker's step every second, which starved the queued searches.
func TestFoundStep_BacksOffWhileNyaaIsDown(t *testing.T) {
	store := withFoundStore(t)
	path := waitingFoundFile(t, store)
	candidatesOf(1).add([]foundCandidate{{nyaaID: 7, name: "x", size: 19}})
	calls := nyaaAnswering503(t)
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}

	busy := 0
	for range 5 {
		if foundStep(context.Background(), p, foundConfig(t), false) {
			busy++
		}
	}

	if busy != 0 {
		t.Errorf("foundStep reported work on %d of 5 steps while Nyaa was down", busy)
	}
	if *calls != 1 {
		t.Errorf("Nyaa was asked %d times; after the first failure the found files wait", *calls)
	}
	if f := foundByPath(t, store, path); f.State != files.FoundWaiting {
		t.Errorf("an outage is no answer about the file: %+v", f)
	}
}

// A torrent the user named that Nyaa didn't serve is not "no file of this size": the file waits.
func TestFoundStep_NamedTorrentStaysWaitingWhileNyaaIsDown(t *testing.T) {
	store := withFoundStore(t)
	path := waitingFoundFile(t, store)
	if _, err := SetFoundTorrent(files.FoundFileID(path), 7); err != nil {
		t.Fatal(err)
	}
	nyaaAnswering503(t)

	foundStep(context.Background(), StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}, foundConfig(t), false)

	if f := foundByPath(t, store, path); f.State != files.FoundWaiting {
		t.Errorf("the named torrent wasn't read, the file must wait: %+v", f)
	}
}

// An online search Nyaa didn't answer leaves the anime's files waiting for another search, never
// unmatched for lack of candidates.
func TestFoundStep_UnansweredSearchMarksNothingUnmatched(t *testing.T) {
	store := withFoundStore(t)
	path := waitingFoundFile(t, store)
	markOfflineTried(store, []files.FoundFile{foundByPath(t, store, path)})
	nyaaAnswering503(t)
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}

	if foundStep(context.Background(), p, foundConfig(t), true) {
		t.Error("a search Nyaa didn't answer is no work done")
	}
	foundNyaaDownUntil.Store(0)
	foundStep(context.Background(), p, foundConfig(t), false)

	if f := foundByPath(t, store, path); f.State != files.FoundWaiting {
		t.Errorf("an unanswered search marked the file: %+v", f)
	}
}

// serveMetafiles answers Nyaa's /download/<id>.torrent with the given files.
func serveMetafiles(t *testing.T, byID map[string][]byte) {
	t.Helper()
	restore := nyaa.MockNyaaHttpGet(func(u string) (*http.Response, error) {
		for id, data := range byID {
			if strings.HasSuffix(u, "/download/"+id+".torrent") {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
			}
		}
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	t.Cleanup(restore)
}

func foundByPath(t *testing.T, store *files.FoundStore, path string) files.FoundFile {
	t.Helper()
	f, err := store.Get(files.FoundFileID(path))
	if err != nil {
		t.Fatalf("no entry for %s: %v", path, err)
	}
	return f
}

// A scan lists the video files the app doesn't own and guesses each one's anime from its own name,
// then its folders', against the followed anime first and AniList's answers next.
func TestScanFoundFolder_GuessesTheAnimeFromTheNames(t *testing.T) {
	store := withFoundStore(t)
	folder := t.TempDir()
	byName := filepath.Join(folder, "renamed", "[Grp] Sousou no Frieren - 03 [1080p].mkv")
	byFolder := filepath.Join(folder, "Dungeon Meshi", "01.mkv")
	unknown := filepath.Join(folder, "misc", "clip.mkv")
	owned := filepath.Join(folder, "owned", "ep.mkv")
	for _, p := range []string{byName, byFolder, unknown} {
		writeFile(t, p, "video")
	}
	writeFile(t, filepath.Join(folder, "renamed", "notes.txt"), "not a video")

	backend := torrents.NewFakeBackend()
	if err := backend.SetPlacement(torrents.PlacementRequest{Hash: "abcd", SeriesDir: "owned", RootPath: folder, Kind: torrents.PlacementPack}); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.PlaceFiles("abcd", []string{"ep.mkv"}); err != nil {
		t.Fatal(err)
	}
	// Written after the plan, as its torrent would: there before, the plan would avoid its name.
	writeFile(t, owned, "video")
	lookups := map[string]int{}
	lookup := func(term string) []anilist.MediaSearchResult {
		lookups[term]++
		if term == "Dungeon Meshi" {
			return []anilist.MediaSearchResult{{Id: 2, Title: anilist.Title{Romaji: strp("Dungeon Meshi")}}}
		}
		return nil
	}
	n, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, backend, folder, []anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)}, lookup, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("listed %d files, want 3 (the owned one and the text file left out)", n)
	}
	if f := foundByPath(t, store, byName); f.AnimeID != 1 || f.State != files.FoundWaiting {
		t.Errorf("by name: %+v", f)
	}
	if f := foundByPath(t, store, byFolder); f.AnimeID != 2 || f.State != files.FoundWaiting {
		t.Errorf("by folder: %+v", f)
	}
	if f := foundByPath(t, store, unknown); f.AnimeID != 0 || f.State != files.FoundNoAnime {
		t.Errorf("unknown: %+v", f)
	}
	if lookups["Dungeon Meshi"] != 1 {
		t.Errorf("AniList searches = %v, want each term once", lookups)
	}
}

// A torrent the user named is read alone: its file of exactly the file's length, whose sampled
// pieces hash right, ties to the renamed file, which is adopted where it is: a placement over it,
// the torrent added from its .torrent file, a record written up front (decisions/215).
func TestFoundStep_AdoptsTheTorrentOverTheRenamedFile(t *testing.T) {
	store := withFoundStore(t)
	RememberCheckedAnimes([]anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)})
	folder := t.TempDir()
	renamed := filepath.Join(folder, "Frieren stuff", "third.mkv")
	writeFile(t, renamed, "episode three bytes")
	meta := torrents.MakeMetafile("[Grp] Sousou no Frieren (01-03)", 4, []torrents.MetafileEntry{
		{Path: "[Grp] Sousou no Frieren - 01.mkv", Data: []byte("episode one bytes!!")},
		{Path: "[Grp] Sousou no Frieren - 03.mkv", Data: []byte("episode three bytes")},
	})
	serveMetafiles(t, map[string][]byte{"7": meta})
	if _, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, nil, folder, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	id := files.FoundFileID(renamed)
	if _, err := SetFoundAnime(id, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := SetFoundTorrent(id, 7); err != nil {
		t.Fatal(err)
	}

	fm := &mockFileManagerForEpisodes{}
	backend := torrents.NewFakeBackend()
	if !foundStep(context.Background(), StartLoopPayload{FileManager: fm, Backend: backend}, foundConfig(t), false) {
		t.Fatal("foundStep did nothing")
	}
	f := foundByPath(t, store, renamed)
	if f.State != files.FoundAdopted || len(f.Episodes) != 1 || f.Episodes[0] != 3 || f.TorrentNyaa != 7 {
		t.Fatalf("entry = %+v", f)
	}
	if len(backend.Metafiles) != 1 || backend.Metafiles[0] != f.InfoHash {
		t.Errorf("added from the .torrent file: %v", backend.Metafiles)
	}
	p, ok := backend.Placement(f.InfoHash)
	if !ok || p.RootPath != folder || filepath.Base(p.SeriesDir) != "Frieren stuff" || p.SeriesID != 0 {
		t.Fatalf("placement = %+v", p)
	}
	if got := p.Existing["[Grp] Sousou no Frieren (01-03)/[Grp] Sousou no Frieren - 03.mkv"]; got != "Frieren stuff/third.mkv" {
		t.Errorf("existing = %v", p.Existing)
	}
	if len(fm.savedEpisodes) != 1 {
		t.Fatalf("records = %+v", fm.savedEpisodes)
	}
	rec := fm.savedEpisodes[0]
	if rec.EpisodeNumber != 3 || rec.EpisodeHash != f.InfoHash || !rec.Found || !rec.DirectLibrary || !rec.IsBatch ||
		len(rec.LibraryPaths) != 1 || rec.LibraryPaths[0] != renamed {
		t.Errorf("record = %+v", rec)
	}
	if _, err := os.Stat(renamed); err != nil {
		t.Errorf("the file must stay where it is: %v", err)
	}
}

// A file of the same length with other bytes is not the torrent's: it stays unmatched.
func TestFoundStep_SameSizeOtherBytesIsNoMatch(t *testing.T) {
	store := withFoundStore(t)
	RememberCheckedAnimes([]anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)})
	folder := t.TempDir()
	other := filepath.Join(folder, "x", "Sousou no Frieren - 03.mkv")
	writeFile(t, other, "episode three BYTES")
	meta := torrents.MakeMetafile("[Grp] Sousou no Frieren - 03.mkv", 4, []torrents.MetafileEntry{
		{Path: "[Grp] Sousou no Frieren - 03.mkv", Data: []byte("episode three bytes")},
	})
	serveMetafiles(t, map[string][]byte{"7": meta})
	if _, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, nil, folder, []anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)}, nil, nil); err != nil {
		t.Fatal(err)
	}
	// An online search already made in the one category on, for the file's episode, its one
	// candidate the torrent.
	c := candidatesOf(1)
	c.add([]foundCandidate{{nyaaID: 7, size: int64(len("episode three bytes")), online: true}})
	c.walk([]string{nyaa.CategoryEnglish}, []int{3})
	backend := torrents.NewFakeBackend()
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: backend}
	for range 4 {
		if !foundStep(context.Background(), p, foundConfig(t), false) {
			break
		}
	}
	if f := foundByPath(t, store, other); f.State != files.FoundUnmatched {
		t.Fatalf("entry = %+v", f)
	}
	if len(backend.Metafiles) != 0 {
		t.Error("nothing may be added")
	}
}

// qBittorrent not seeing the folder fails the file with the reason: adding the torrent would have
// downloaded it all again somewhere else.
func TestFoundStep_FailsWhenQBittorrentDoesNotSeeTheFolder(t *testing.T) {
	store := withFoundStore(t)
	RememberCheckedAnimes([]anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)})
	folder := t.TempDir()
	path := filepath.Join(folder, "x", "a.mkv")
	writeFile(t, path, "episode three bytes")
	meta := torrents.MakeMetafile("[Grp] Sousou no Frieren - 03.mkv", 4, []torrents.MetafileEntry{
		{Path: "[Grp] Sousou no Frieren - 03.mkv", Data: []byte("episode three bytes")},
	})
	serveMetafiles(t, map[string][]byte{"7": meta})
	if _, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, nil, folder, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	id := files.FoundFileID(path)
	if _, err := SetFoundAnime(id, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := SetFoundTorrent(id, 7); err != nil {
		t.Fatal(err)
	}
	backend := torrents.NewFakeBackend()
	backend.Blind = true
	foundStep(context.Background(), StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: backend}, foundConfig(t), false)
	f := foundByPath(t, store, path)
	if f.State != files.FoundFailed || !strings.Contains(f.Reason, "does not see") {
		t.Fatalf("entry = %+v", f)
	}
	if _, ok := backend.Placement(f.InfoHash); ok {
		t.Error("no placement may be left")
	}
}

func TestCandidateScore_SingleFilesFirstThenPacksByCloseness(t *testing.T) {
	targets := []files.FoundFile{{Size: 350 << 20}, {Size: 351 << 20}}
	if s, ok := candidateScore(foundCandidate{size: 350<<20 + 30<<10}, targets); !ok || s != 0 {
		t.Errorf("a size within rounding of one file: %v %v", s, ok)
	}
	near, ok1 := candidateScore(foundCandidate{size: 702 << 20}, targets)
	far, ok2 := candidateScore(foundCandidate{size: 4 << 30}, targets)
	if !ok1 || !ok2 || near >= far {
		t.Errorf("packs: near %v far %v", near, far)
	}
	if _, ok := candidateScore(foundCandidate{size: 100 << 20}, targets); ok {
		t.Error("a torrent smaller than every file holds none of them")
	}
	if got := sizeTolerance(1500 << 20); got < 50<<20 || got > 55<<20 {
		t.Errorf("tolerance of 1.5 GiB = %d", got)
	}
}

// The found files' online search takes the packs over the pack ceiling, and the dead ones: they say
// what to download, and matching files on disk downloads nothing. Judged by them, the walk passed
// over the English category for the raw one's fitting pack, and the big pack never became a
// candidate (decisions/269).
func TestSearchFoundAnime_PacksOverTheCeilingAreCandidates(t *testing.T) {
	t.Cleanup(nyaa.SetRequestDelay(0))
	byCode := map[string][]string{
		"1_2": {
			previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [BD 1080p]", "150.0 GiB", "5", "1"),
			previewListingRow(902, "[Old] Sousou no Frieren (01-28) [720p]", "20.0 GiB", "0", "0"),
		},
		"1_4": {previewListingRow(901, "[Other] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "5", "1")},
	}
	restore := nyaa.MockNyaaHttpGet(func(u string) (*http.Response, error) {
		q, _ := url.Parse(u)
		var rows []string
		if q.Query().Get("p") == "" {
			rows = byCode[q.Query().Get("c")]
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(previewListingHTML(rows...)))}, nil
	})
	t.Cleanup(restore)
	c := files.DefaultConfig()
	c.MaxBatchTorrentSizeGB = 100
	c.MinSeeders = 3
	c.NyaaSections = nyaa.Sections{Categories: []string{nyaa.CategoryEnglish, nyaa.CategoryRaw}}

	got, _, answered := searchFoundAnime(c, foundAnime(1, "Sousou no Frieren", 28), nil, foundCategoriesLeft(c, 1, nil))

	if !answered {
		t.Fatal("Nyaa answered every category")
	}
	ids := map[int]bool{}
	for _, cand := range got {
		ids[cand.nyaaID] = true
	}
	if !ids[900] || !ids[902] {
		t.Errorf("candidates %+v, want the pack over the ceiling (900) and the dead one (902)", got)
	}
}

// The found files' search skips the release ignore list, as it skips the other download limits: a
// file from a release tagged [Raw] or [Dub] (both on the default list) can be one of the user's, and
// its hashes decide. The check's own search still drops them (decisions/288).
func TestSearchFoundAnime_ReleasesOnTheIgnoreListAreCandidates(t *testing.T) {
	t.Cleanup(nyaa.SetRequestDelay(0))
	t.Cleanup(nyaa.SetPriorities(nyaa.DefaultPriorities()))
	serveFoundNyaa(t, func(code, page string) []string {
		if code != "1_4" || page != "" {
			return nil
		}
		return []string{
			previewListingRow(901, "[Raw] Sousou no Frieren (01-28) [1080p]", "30.0 GiB", "2", "0"),
			previewListingRow(902, "[Grp] Sousou no Frieren (01-28) [Dub] [1080p]", "20.0 GiB", "2", "0"),
			previewListingRow(911, "[Raw] Kimi no Na wa. (2016) [1080p]", "4.0 GiB", "2", "0"),
		}
	}, nil)
	c := files.DefaultConfig()
	c.NyaaSections = englishAndRaw
	ids := func(cands []foundCandidate) map[int]bool {
		out := map[int]bool{}
		for _, cand := range cands {
			out[cand.nyaaID] = true
		}
		return out
	}

	anime := foundAnime(1, "Sousou no Frieren", 28)
	got, _, answered := searchFoundAnime(c, anime, nil, foundCategoriesLeft(c, 1, nil))
	if !answered {
		t.Fatal("Nyaa answered every category")
	}
	if found := ids(got); !found[901] || !found[902] {
		t.Errorf("candidates %+v, want the [Raw] pack (901) and the [Dub] one (902)", got)
	}
	movie := anilist.MediaList{Media: anilist.Media{Id: 2, Title: anilist.Title{Romaji: strp("Kimi no Na wa.")},
		Format: anilist.MediaFormatMovie}}
	if got, _, _ := searchFoundAnime(c, movie, nil, foundCategoriesLeft(c, 2, nil)); !ids(got)[911] {
		t.Errorf("movie candidates %+v, want the [Raw] movie (911)", got)
	}

	_, queue := files.QueueOf(loadQueues(), 1)
	if checked := defaultNyaaSearcher(queueFallbackFor(c, queue, nil)).searchAnime(anime.Media, nil); len(checked) != 0 {
		t.Errorf("the check's search kept releases the ignore list drops: %+v", checked)
	}
}

// serveFoundNyaa answers Nyaa's search pages with listing's rows for the page's category code and
// page ("" for page 1), and its /download/<id>.torrent with metafiles (404 for any other id). It
// returns every URL asked, in order.
func serveFoundNyaa(t *testing.T, listing func(code, page string) []string, metafiles map[int][]byte) func() []string {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	restore := nyaa.MockNyaaHttpGet(func(u string) (*http.Response, error) {
		mu.Lock()
		asked = append(asked, u)
		mu.Unlock()
		if strings.Contains(u, "/download/") {
			for id, data := range metafiles {
				if strings.HasSuffix(u, fmt.Sprintf("/download/%d.torrent", id)) {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
				}
			}
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		q, _ := url.Parse(u)
		rows := listing(q.Query().Get("c"), q.Query().Get("p"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(previewListingHTML(rows...)))}, nil
	})
	t.Cleanup(restore)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
}

// countAsked is how many of asked contain every part.
func countAsked(asked []string, parts ...string) int {
	n := 0
	for _, u := range asked {
		if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(u, p) }) {
			n++
		}
	}
	return n
}

// scanFoundFrieren scans folder with Frieren as the only followed anime and skips the stored
// sweeps (there are none in the test), so the next step with a slot is the online search.
func scanFoundFrieren(t *testing.T, store *files.FoundStore, folder string) {
	t.Helper()
	anime := foundAnime(1, "Sousou no Frieren", 28)
	RememberCheckedAnimes([]anilist.MediaList{anime})
	if _, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, nil, folder, []anilist.MediaList{anime}, nil, nil); err != nil {
		t.Fatal(err)
	}
	all, err := store.All()
	if err != nil {
		t.Fatal(err)
	}
	markOfflineTried(store, all)
}

// The online search keeps the single-episode releases of the episodes the files' own names give: an
// old single-episode download matches through it, not only through the stored sweeps or a torrent
// named by hand. A single of an episode no file is stays out (decisions/278).
func TestFoundStep_OnlineSearchOffersTheFilesOwnEpisodes(t *testing.T) {
	store := withFoundStore(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	folder := t.TempDir()
	path := filepath.Join(folder, "old", "[Grp] Sousou no Frieren - 03 [1080p].mkv")
	writeFile(t, path, "episode three bytes")
	single := torrents.MakeMetafile("[Grp] Sousou no Frieren - 03 [1080p].mkv", 4, []torrents.MetafileEntry{
		{Path: "[Grp] Sousou no Frieren - 03 [1080p].mkv", Data: []byte("episode three bytes")},
	})
	asked := serveFoundNyaa(t, func(code, page string) []string {
		if code != "1_2" || page != "" {
			return nil
		}
		return []string{
			previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "5", "1"),
			previewListingRow(903, "[Grp] Sousou no Frieren - 03 [1080p]", "1.4 GiB", "5", "1"),
			previewListingRow(905, "[Grp] Sousou no Frieren - 05 [1080p]", "1.4 GiB", "5", "1"),
		}
	}, map[int][]byte{903: single})
	scanFoundFrieren(t, store, folder)
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}

	for range 4 {
		if !foundStep(context.Background(), p, foundConfig(t), true) {
			break
		}
	}

	if f := foundByPath(t, store, path); f.State != files.FoundAdopted || f.TorrentNyaa != 903 {
		t.Fatalf("the episode 3 single holds the file: %+v", f)
	}
	if n := countAsked(asked(), "/download/905.torrent"); n != 0 {
		t.Error("episode 5's single was read: no file is episode 5")
	}
	// One search: page 1, and page 2, which the single pack alone already asked for and which ends
	// the descent empty.
	if n := countAsked(asked(), "q="); n != 2 {
		t.Errorf("%d search requests, want the anime search's two pages: %v", n, asked())
	}
}

// The singles of the files' episodes don't count toward the search's pagination floor: three of
// them on page 1 would end the descent there, before the pack on page 2 the search read for the
// packs alone (decisions/278).
func TestFoundStep_TheFilesEpisodesKeepTheSearchsPages(t *testing.T) {
	store := withFoundStore(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	folder := t.TempDir()
	path := filepath.Join(folder, "old", "Sousou no Frieren - 03.mkv")
	writeFile(t, path, "episode three bytes")
	pack := torrents.MakeMetafile("[Pack] Sousou no Frieren (01-28)", 4, []torrents.MetafileEntry{
		{Path: "[Pack] Sousou no Frieren - 02.mkv", Data: []byte("episode two bytes!!")},
		{Path: "[Pack] Sousou no Frieren - 03.mkv", Data: []byte("episode three bytes")},
	})
	asked := serveFoundNyaa(t, func(code, page string) []string {
		switch {
		case code != "1_2":
			return nil
		case page == "":
			return []string{
				previewListingRow(903, "[A] Sousou no Frieren - 03 [1080p]", "1.4 GiB", "50", "1"),
				previewListingRow(913, "[B] Sousou no Frieren - 03 [1080p]", "1.4 GiB", "40", "1"),
				previewListingRow(923, "[C] Sousou no Frieren - 03 [720p]", "700.0 MiB", "30", "1"),
			}
		case page == "2":
			return []string{previewListingRow(910, "[Pack] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "5", "1")}
		}
		return nil
	}, map[int][]byte{910: pack})
	scanFoundFrieren(t, store, folder)
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}

	for range 4 {
		if !foundStep(context.Background(), p, foundConfig(t), true) {
			break
		}
	}

	if countAsked(asked(), "q=", "&p=2") != 1 {
		t.Errorf("page 2 was not read: %v", asked())
	}
	if f := foundByPath(t, store, path); f.State != files.FoundAdopted || f.TorrentNyaa != 910 {
		t.Fatalf("the pack on page 2 holds the file: %+v", f)
	}
}

// A category whose only rows are the files' singles is walked past as it was when the search kept
// packs alone: the next category's packs are still read in the same search, and the singles stay
// candidates (decisions/278).
func TestFoundStep_ACategoryWithOnlyTheFilesSinglesIsWalkedPast(t *testing.T) {
	store := withFoundStore(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	folder := t.TempDir()
	path := filepath.Join(folder, "old", "Sousou no Frieren - 03.mkv")
	writeFile(t, path, "episode three bytes")
	single := torrents.MakeMetafile("[Grp] Sousou no Frieren - 03 [1080p].mkv", 4, []torrents.MetafileEntry{
		{Path: "[Grp] Sousou no Frieren - 03 [1080p].mkv", Data: []byte("episode three bytes")},
	})
	asked := serveFoundNyaa(t, func(code, page string) []string {
		switch {
		case page != "":
			return nil
		case code == "1_2":
			return []string{previewListingRow(903, "[Grp] Sousou no Frieren - 03 [1080p]", "1.4 GiB", "5", "1")}
		case code == "1_4":
			return []string{previewListingRow(901, "[Ohys] Sousou no Frieren (01-28) [1080p]", "30.0 GiB", "2", "0")}
		}
		return nil
	}, map[int][]byte{903: single})
	scanFoundFrieren(t, store, folder)
	configs := foundConfig(t)
	configs.NyaaSections = nyaa.Sections{Categories: []string{nyaa.CategoryEnglish, nyaa.CategoryRaw}}
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}

	if !foundStep(context.Background(), p, configs, true) {
		t.Fatal("the online search was the step's work")
	}

	if countAsked(asked(), "q=", "c=1_4") == 0 {
		t.Errorf("the raw category was not searched: English had no pack: %v", asked())
	}
	if f := foundByPath(t, store, path); f.State != files.FoundAdopted || f.TorrentNyaa != 903 {
		t.Fatalf("the English single holds the file: %+v", f)
	}
}

// withSearchQueueStore sets a search queue store in a temp folder and returns how many searches it
// has counted against the budget.
func withSearchQueueStore(t *testing.T) func() int {
	t.Helper()
	sq := files.NewSearchQueueStore(filepath.Join(t.TempDir(), files.SearchQueueFileName))
	SetSearchQueueStore(sq)
	t.Cleanup(func() { SetSearchQueueStore(nil) })
	return func() int {
		t.Helper()
		st, err := sq.Load()
		if err != nil {
			t.Fatal(err)
		}
		return st.Used
	}
}

// frierenPack is a .torrent of a Frieren pack whose files are named by episode and hold data.
func frierenPack(name string, data map[int]string) []byte {
	var entries []torrents.MetafileEntry
	for _, ep := range slices.Sorted(maps.Keys(data)) {
		entries = append(entries, torrents.MetafileEntry{Path: fmt.Sprintf("%s - %02d.mkv", name, ep), Data: []byte(data[ep])})
	}
	return torrents.MakeMetafile(name+" (01-28)", 4, entries)
}

var englishAndRaw = nyaa.Sections{Categories: []string{nyaa.CategoryEnglish, nyaa.CategoryRaw}}

// A category whose torrents match none of the anime's files doesn't end the walk: once they are all
// read, the next category is searched, in a slot of the search queue's own, counted against the
// budget like the first. What was walked is kept, so a restart in between searches English no
// more (decisions/279).
func TestFoundStep_ACategoryWhoseTorrentsMatchNoFileGoesOnToTheNext(t *testing.T) {
	store := withFoundStore(t)
	used := withSearchQueueStore(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	folder := t.TempDir()
	path := filepath.Join(folder, "Sousou no Frieren", "third.mkv")
	writeFile(t, path, "episode three bytes")
	asked := serveFoundNyaa(t, func(code, page string) []string {
		switch {
		case page != "":
			return nil
		case code == "1_2":
			return []string{previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "50", "1")}
		case code == "1_4":
			return []string{previewListingRow(901, "[Ohys] Sousou no Frieren (01-28) [1080p]", "30.0 GiB", "2", "0")}
		}
		return nil
	}, map[int][]byte{
		900: frierenPack("[Grp] Sousou no Frieren", map[int]string{3: "EPISODE THREE BYTES"}),
		901: frierenPack("[Ohys] Sousou no Frieren", map[int]string{3: "episode three bytes"}),
	})
	scanFoundFrieren(t, store, folder)
	configs := foundConfig(t)
	configs.NyaaSections = englishAndRaw
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}
	ctx := context.Background()

	if !foundStep(ctx, p, configs, true) {
		t.Fatal("the English search was the step's work")
	}
	englishSearches := countAsked(asked(), "q=", "c=1_2")
	if englishSearches == 0 || countAsked(asked(), "q=", "c=1_4") != 0 || used() != 1 {
		t.Fatalf("first slot: English searched %d times, raw %d, budget used %d: want English alone, one search",
			englishSearches, countAsked(asked(), "q=", "c=1_4"), used())
	}
	forgetFoundCandidatesInMemory()
	for range 3 {
		if !foundStep(ctx, p, configs, false) {
			break
		}
	}
	if f := foundByPath(t, store, path); f.State != files.FoundWaiting {
		t.Fatalf("English matched nothing and raw is left: the file waits for raw's search: %+v", f)
	}
	if countAsked(asked(), "q=", "c=1_4") != 0 {
		t.Fatal("raw was searched without a slot")
	}

	if !foundStep(ctx, p, configs, true) {
		t.Fatal("the raw search was the slot's work")
	}

	if f := foundByPath(t, store, path); f.State != files.FoundAdopted || f.TorrentNyaa != 901 {
		t.Fatalf("the raw pack holds the file: %+v", f)
	}
	if n := countAsked(asked(), "q=", "c=1_2"); n != englishSearches {
		t.Errorf("English was searched again after the restart: %d requests, want %d", n, englishSearches)
	}
	if used() != 2 {
		t.Errorf("budget used %d, want one search per category walked", used())
	}
}

// The walk stops at the first category whose torrents match a file: the anime's other files are
// unmatched, with what was searched as the reason, and the later categories are never asked, a
// restart included (decisions/279).
func TestFoundStep_TheWalkStopsAtTheFirstCategoryThatMatchesAFile(t *testing.T) {
	store := withFoundStore(t)
	used := withSearchQueueStore(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	folder := t.TempDir()
	third := filepath.Join(folder, "Sousou no Frieren", "third.mkv")
	fourth := filepath.Join(folder, "Sousou no Frieren", "fourth.mkv")
	writeFile(t, third, "episode three bytes")
	writeFile(t, fourth, "episode four bytes!")
	asked := serveFoundNyaa(t, func(code, page string) []string {
		switch {
		case page != "":
			return nil
		case code == "1_2":
			return []string{previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "50", "1")}
		case code == "1_4":
			return []string{previewListingRow(901, "[Ohys] Sousou no Frieren (01-28) [1080p]", "30.0 GiB", "2", "0")}
		}
		return nil
	}, map[int][]byte{
		900: frierenPack("[Grp] Sousou no Frieren", map[int]string{3: "episode three bytes", 4: "EPISODE FOUR BYTES!"}),
		901: frierenPack("[Ohys] Sousou no Frieren", map[int]string{4: "episode four bytes!"}),
	})
	scanFoundFrieren(t, store, folder)
	configs := foundConfig(t)
	configs.NyaaSections = englishAndRaw
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}
	ctx := context.Background()

	if !foundStep(ctx, p, configs, true) {
		t.Fatal("the English search was the step's work")
	}
	if f := foundByPath(t, store, third); f.State != files.FoundAdopted || f.TorrentNyaa != 900 {
		t.Fatalf("the English pack holds the third file: %+v", f)
	}
	forgetFoundCandidatesInMemory()
	for range 4 {
		if !foundStep(ctx, p, configs, true) {
			break
		}
	}

	f := foundByPath(t, store, fourth)
	if f.State != files.FoundUnmatched || !strings.Contains(f.Reason, "english") || strings.Contains(f.Reason, "raw") {
		t.Fatalf("English matched a file, so the walk ends there, and the reason names English alone: %+v", f)
	}
	if n := countAsked(asked(), "c=1_4"); n != 0 {
		t.Errorf("raw was searched %d times after English matched a file", n)
	}
	if used() != 1 {
		t.Errorf("budget used %d, want the one English search", used())
	}
}

// withTorrentFileCache keeps the .torrent files read in a temp nyaa-files folder, as the daemon
// does: a second read of one costs no request.
func withTorrentFileCache(t *testing.T) {
	t.Helper()
	nyaa.SetFileListCacheDir(filepath.Join(t.TempDir(), nyaa.FileListCacheFolder))
	t.Cleanup(func() { nyaa.SetFileListCacheDir("") })
}

// scanLateFrieren scans folder the way the user does, sweeps and all: its files join anime 1 while
// the anime's candidate set is fresh.
func scanLateFrieren(t *testing.T, store *files.FoundStore, folder string) {
	t.Helper()
	if _, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, nil, folder, []anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)}, nil, nil); err != nil {
		t.Fatal(err)
	}
}

// runFoundSteps runs up to n steps of the found files' work, slot or not, until one does nothing.
func runFoundSteps(p StartLoopPayload, configs *files.Config, slot bool, n int) {
	for range n {
		if !foundStep(context.Background(), p, configs, slot) {
			return
		}
	}
}

// A file that joins its anime once the set's candidates are all read (a scan of another folder) is
// read against every one of them, from the kept .torrent files: no request, no search. It used to
// be marked unmatched at once, none of them read for it (decisions/287).
func TestFoundStep_ALateFileIsReadAgainstTheCandidatesAlreadyRead(t *testing.T) {
	store := withFoundStore(t)
	used := withSearchQueueStore(t)
	withTorrentFileCache(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	first, later := t.TempDir(), t.TempDir()
	third := filepath.Join(first, "Sousou no Frieren", "third.mkv")
	fourth := filepath.Join(later, "Sousou no Frieren", "fourth.mkv")
	writeFile(t, third, "episode three bytes")
	writeFile(t, fourth, "episode four bytes!")
	asked := serveFoundNyaa(t, func(code, page string) []string {
		if code != "1_2" || page != "" {
			return nil
		}
		return []string{previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "50", "1")}
	}, map[int][]byte{
		900: frierenPack("[Grp] Sousou no Frieren", map[int]string{3: "EPISODE THREE BYTES", 4: "episode four bytes!"}),
	})
	scanFoundFrieren(t, store, first)
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}
	configs := foundConfig(t)

	runFoundSteps(p, configs, true, 4)
	if f := foundByPath(t, store, third); f.State != files.FoundUnmatched {
		t.Fatalf("the pack holds other bytes for the third file: %+v", f)
	}
	before := len(asked())

	scanLateFrieren(t, store, later)
	runFoundSteps(p, configs, false, 6)

	if f := foundByPath(t, store, fourth); f.State != files.FoundAdopted || f.TorrentNyaa != 900 {
		t.Fatalf("the pack already read holds the late file: %+v", f)
	}
	if extra := asked()[before:]; len(extra) != 0 {
		t.Errorf("the late file cost Nyaa requests: %v", extra)
	}
	if used() != 1 {
		t.Errorf("budget used %d, want the one search", used())
	}
}

// A late file of an episode the set's search never asked for gets that episode's singles searched:
// in a slot of the search queue's own, counted against the budget, one category, never in a step
// without a slot (decisions/287). They used to be never asked for (decisions/278's late-file limit).
func TestFoundStep_ALateFilesEpisodeIsSearchedInASlot(t *testing.T) {
	store := withFoundStore(t)
	used := withSearchQueueStore(t)
	withTorrentFileCache(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	first, later := t.TempDir(), t.TempDir()
	third := filepath.Join(first, "old", "Sousou no Frieren - 03.mkv")
	fifth := filepath.Join(later, "old", "Sousou no Frieren - 05.mkv")
	writeFile(t, third, "episode three bytes")
	writeFile(t, fifth, "episode five bytes!")
	single := func(ep int, data string) []byte {
		name := fmt.Sprintf("[Grp] Sousou no Frieren - %02d [1080p].mkv", ep)
		return torrents.MakeMetafile(name, 4, []torrents.MetafileEntry{{Path: name, Data: []byte(data)}})
	}
	asked := serveFoundNyaa(t, func(code, page string) []string {
		if code != "1_2" || page != "" {
			return nil
		}
		return []string{
			previewListingRow(903, "[Grp] Sousou no Frieren - 03 [1080p]", "1.4 GiB", "5", "1"),
			previewListingRow(905, "[Grp] Sousou no Frieren - 05 [1080p]", "1.4 GiB", "5", "1"),
		}
	}, map[int][]byte{903: single(3, "episode three bytes"), 905: single(5, "episode five bytes!")})
	scanFoundFrieren(t, store, first)
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}
	configs := foundConfig(t)

	runFoundSteps(p, configs, true, 4)
	if f := foundByPath(t, store, third); f.State != files.FoundAdopted || f.TorrentNyaa != 903 {
		t.Fatalf("the episode 3 single holds the third file: %+v", f)
	}
	if n := countAsked(asked(), "/download/905.torrent"); n != 0 {
		t.Fatal("episode 5's single was read before any file was episode 5")
	}
	searches := countAsked(asked(), "q=")

	scanLateFrieren(t, store, later)
	runFoundSteps(p, configs, false, 6)
	if f := foundByPath(t, store, fifth); f.State != files.FoundWaiting {
		t.Fatalf("the late file's episode wasn't searched: it waits for a slot: %+v", f)
	}
	if n := countAsked(asked(), "q="); n != searches {
		t.Fatalf("a search ran without a slot: %d requests, want %d", n, searches)
	}

	runFoundSteps(p, configs, true, 4)

	if f := foundByPath(t, store, fifth); f.State != files.FoundAdopted || f.TorrentNyaa != 905 {
		t.Fatalf("the episode 5 single holds the late file: %+v", f)
	}
	if used() != 2 {
		t.Errorf("budget used %d, want the first search and the late episode's", used())
	}
	if n := countAsked(asked(), "q="); n != 2*searches {
		t.Errorf("%d search requests, want the first search's %d again for the one category", n, searches)
	}
}

// Scanning a folder again retries its failed and unmatched files for real: each is read again
// against the set's candidates, though the set is fresh and they were read for it before. A file
// that failed because qBittorrent didn't see its folder is adopted once it does (decisions/287).
func TestFoundStep_ARescanRetriesAFailedFile(t *testing.T) {
	store := withFoundStore(t)
	withSearchQueueStore(t)
	withTorrentFileCache(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	folder := t.TempDir()
	path := filepath.Join(folder, "Sousou no Frieren", "third.mkv")
	writeFile(t, path, "episode three bytes")
	serveFoundNyaa(t, func(code, page string) []string {
		if code != "1_2" || page != "" {
			return nil
		}
		return []string{previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "50", "1")}
	}, map[int][]byte{900: frierenPack("[Grp] Sousou no Frieren", map[int]string{3: "episode three bytes"})})
	scanFoundFrieren(t, store, folder)
	backend := torrents.NewFakeBackend()
	backend.Blind = true
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: backend}
	configs := foundConfig(t)

	runFoundSteps(p, configs, true, 4)
	if f := foundByPath(t, store, path); f.State != files.FoundFailed {
		t.Fatalf("qBittorrent doesn't see the folder: %+v", f)
	}

	backend.Blind = false
	scanLateFrieren(t, store, folder)
	runFoundSteps(p, configs, false, 6)

	if f := foundByPath(t, store, path); f.State != files.FoundAdopted || f.TorrentNyaa != 900 {
		t.Fatalf("the rescan read the pack again for the file: %+v", f)
	}
}

// forgetFoundCandidatesInMemory is a restart, as far as the candidates go.
func forgetFoundCandidatesInMemory() {
	foundSearches.Lock()
	foundSearches.byAnime = nil
	foundSearches.Unlock()
}

// An anime's online search answers for 12 hours across a restart: its candidates come back from the
// found_candidates table, and the files are matched against them with no second search
// (decisions/271).
func TestFoundCandidates_ARestartDoesNotSearchAgain(t *testing.T) {
	store := withFoundStore(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	path := waitingFoundFile(t, store)
	markOfflineTried(store, []files.FoundFile{foundByPath(t, store, path)})
	searches, metafiles := 0, 0
	restore := nyaa.MockNyaaHttpGet(func(u string) (*http.Response, error) {
		if strings.Contains(u, "/download/") {
			metafiles++
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		searches++
		var rows []string
		if q, _ := url.Parse(u); q.Query().Get("p") == "" {
			rows = []string{previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "5", "1")}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(previewListingHTML(rows...)))}, nil
	})
	t.Cleanup(restore)
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}

	if !foundStep(context.Background(), p, foundConfig(t), true) {
		t.Fatal("the online search was the step's work")
	}
	asked := searches
	if asked == 0 || metafiles != 1 {
		t.Fatalf("searches %d, .torrent files %d: want the search and its one candidate read", searches, metafiles)
	}
	forgetFoundCandidatesInMemory()
	for range 3 {
		if !foundStep(context.Background(), p, foundConfig(t), true) {
			break
		}
	}

	if searches != asked {
		t.Errorf("Nyaa was searched again after the restart (%d requests, want %d)", searches, asked)
	}
	if metafiles != 2 {
		t.Errorf(".torrent requests %d, want the stored candidate read once more", metafiles)
	}
	if f := foundByPath(t, store, path); f.State != files.FoundUnmatched {
		t.Errorf("the stored online search answered for the file: %+v", f)
	}
}

// The row is written when the list or the walk changes, and never for a set that didn't change
// (decisions/225, decisions/279).
func TestFoundCandidates_WrittenOnlyWhenTheListChanges(t *testing.T) {
	store := withFoundStore(t)
	stored := func() (files.FoundCandidates, bool) {
		t.Helper()
		all, err := store.Candidates()
		if err != nil {
			t.Fatal(err)
		}
		c, ok := all[1]
		return c, ok
	}
	c := candidatesOf(1)
	c.persist()
	if _, ok := stored(); ok {
		t.Fatal("an empty new set was written")
	}
	c.add([]foundCandidate{{nyaaID: 7, name: "x", size: 19}})
	c.persist()
	if got, ok := stored(); !ok || len(got.List) != 1 || got.List[0].NyaaID != 7 || len(got.Walked) != 0 {
		t.Fatalf("after a new candidate: %+v %v", got, ok)
	}

	// Gone behind its back: a persist with nothing new must not write it again.
	if err := store.DeleteCandidates(1); err != nil {
		t.Fatal(err)
	}
	c.add([]foundCandidate{{nyaaID: 7, name: "x", size: 19}})
	c.persist()
	if _, ok := stored(); ok {
		t.Fatal("a set that didn't change was written")
	}
	c.walk([]string{nyaa.CategoryEnglish}, []int{3})
	c.persist()
	if got, ok := stored(); !ok || !slices.Equal(got.Walked, []string{nyaa.CategoryEnglish}) ||
		!slices.Equal(got.Asked[nyaa.CategoryEnglish], []int{3}) {
		t.Fatalf("after the online search: %+v %v", got, ok)
	}
	if err := store.DeleteCandidates(1); err != nil {
		t.Fatal(err)
	}
	c.walk([]string{nyaa.CategoryEnglish}, []int{3})
	c.noteMatch(foundCandidate{nyaaID: 7})
	c.persist()
	if _, ok := stored(); ok {
		t.Fatal("the same walk, and a match of a sweep's row, are no change")
	}
	c.noteMatch(foundCandidate{nyaaID: 7, online: true})
	c.persist()
	if got, ok := stored(); !ok || !got.Matched {
		t.Fatalf("after a match of the online search's torrent: %+v %v", got, ok)
	}
	// A late file's episode asked for in a category walked already (decisions/287).
	c.walk([]string{nyaa.CategoryEnglish}, []int{5})
	c.persist()
	if got, ok := stored(); !ok || !slices.Equal(got.Asked[nyaa.CategoryEnglish], []int{3, 5}) {
		t.Fatalf("after a late episode's search: %+v %v", got, ok)
	}
}

// A stored set older than 12 hours is dropped at the first use after a start, its row too: the
// same freshness rule as in memory.
func TestFoundCandidates_AStaleSetIsDroppedAtLoad(t *testing.T) {
	store := withFoundStore(t)
	old := files.FoundCandidates{AnimeID: 1, List: []files.FoundCandidate{{NyaaID: 7}}, Walked: []string{nyaa.CategoryEnglish},
		SearchedAt: time.Now().Add(-foundSearchFresh - time.Minute)}
	fresh := files.FoundCandidates{AnimeID: 2, List: []files.FoundCandidate{{NyaaID: 8}}, SearchedAt: time.Now()}
	for _, c := range []files.FoundCandidates{old, fresh} {
		if err := store.PutCandidates(c); err != nil {
			t.Fatal(err)
		}
	}

	if c := candidatesOf(1); len(c.list) != 0 || len(c.walked) != 0 {
		t.Errorf("the stale set came back: %+v", c)
	}
	if c := candidatesOf(2); len(c.list) != 1 || c.list[0].nyaaID != 8 {
		t.Errorf("the fresh set: %+v", c)
	}
	all, err := store.Candidates()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := all[1]; ok {
		t.Error("the stale row is still stored")
	}
}

// Retry asks for a new search: the stored set goes too, or a restart would bring it back.
func TestRetryFound_DropsTheStoredCandidates(t *testing.T) {
	store := withFoundStore(t)
	path := waitingFoundFile(t, store)
	c := candidatesOf(1)
	c.add([]foundCandidate{{nyaaID: 7, size: 19}})
	c.persist()
	setFoundState(store, []files.FoundFile{foundByPath(t, store, path)}, files.FoundUnmatched, "x")

	if _, err := RetryFound(files.FoundFileID(path)); err != nil {
		t.Fatal(err)
	}
	all, err := store.Candidates()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := all[1]; ok {
		t.Error("the stored candidates outlived the retry")
	}
}

// A found folder right inside the library keeps the library implicit, like every library
// placement, so a moved library keeps it (decisions/154).
func TestFoundStep_InsideTheLibraryLeavesTheRootImplicit(t *testing.T) {
	store := withFoundStore(t)
	RememberCheckedAnimes([]anilist.MediaList{foundAnime(1, "Sousou no Frieren", 28)})
	library := t.TempDir()
	path := filepath.Join(library, "Frieren stuff", "third.mkv")
	writeFile(t, path, "episode three bytes")
	meta := torrents.MakeMetafile("[Grp] Sousou no Frieren - 03.mkv", 4, []torrents.MetafileEntry{
		{Path: "[Grp] Sousou no Frieren - 03.mkv", Data: []byte("episode three bytes")},
	})
	serveMetafiles(t, map[string][]byte{"7": meta})
	if _, err := scanFoundFolder(store, &mockFileManagerForEpisodes{}, nil, library, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	id := files.FoundFileID(path)
	if _, err := SetFoundAnime(id, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := SetFoundTorrent(id, 7); err != nil {
		t.Fatal(err)
	}
	backend := torrents.NewFakeBackend()
	foundStep(context.Background(), StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: backend}, &files.Config{CompletedAnimePath: library}, false)
	f := foundByPath(t, store, path)
	p, ok := backend.Placement(f.InfoHash)
	if f.State != files.FoundAdopted || !ok || p.RootPath != "" {
		t.Fatalf("entry %+v, placement %+v", f, p)
	}
}

// foundConfig is a config with a library that passes the library gate: an adoption runs it after
// its wait for a check (decisions/284).
func foundConfig(t *testing.T) *files.Config {
	t.Helper()
	return &files.Config{CompletedAnimePath: t.TempDir()}
}

// An adoption whose wait for a check outlasted the library writes nothing: the file stays waiting
// and the same candidate adopts it once the library is back (decisions/284). The worker's look found
// the library; the gate after the lock is what holds this one.
func TestFoundStep_AnAdoptionWaitsWhileTheLibraryIsMissing(t *testing.T) {
	store := withFoundStore(t)
	withSearchQueueStore(t)
	withTorrentFileCache(t)
	t.Cleanup(nyaa.SetRequestDelay(0))
	folder := t.TempDir()
	third := filepath.Join(folder, "Sousou no Frieren", "third.mkv")
	writeFile(t, third, "episode three bytes")
	serveFoundNyaa(t, func(code, page string) []string {
		if code != "1_2" || page != "" {
			return nil
		}
		return []string{previewListingRow(900, "[Grp] Sousou no Frieren (01-28) [1080p]", "20.0 GiB", "50", "1")}
	}, map[int][]byte{
		900: frierenPack("[Grp] Sousou no Frieren", map[int]string{3: "episode three bytes"}),
	})
	scanFoundFrieren(t, store, folder)
	backend := torrents.NewFakeBackend()
	backend.LibraryRecorded = true
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: backend}
	library := filepath.Join(t.TempDir(), "Animes") // on record, its drive away
	configs := &files.Config{CompletedAnimePath: library}

	runFoundSteps(p, configs, true, 4)
	if f := foundByPath(t, store, third); f.State != files.FoundWaiting {
		t.Fatalf("an adoption ran with the library missing: %+v", f)
	}
	if _, err := os.Stat(library); !os.IsNotExist(err) {
		t.Fatalf("the adoption created the library: %v", err)
	}

	if err := os.MkdirAll(library, 0o755); err != nil {
		t.Fatal(err)
	}
	runFoundSteps(p, configs, false, 4)
	if f := foundByPath(t, store, third); f.State != files.FoundAdopted || f.TorrentNyaa != 900 {
		t.Fatalf("the library is back, the candidate should adopt the file: %+v", f)
	}
}
