package daemon

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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
		if foundStep(context.Background(), p, &files.Config{}, false) {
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

	foundStep(context.Background(), StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: torrents.NewFakeBackend()}, &files.Config{}, false)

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

	if foundStep(context.Background(), p, &files.Config{}, true) {
		t.Error("a search Nyaa didn't answer is no work done")
	}
	foundNyaaDownUntil.Store(0)
	foundStep(context.Background(), p, &files.Config{}, false)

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
	if !foundStep(context.Background(), StartLoopPayload{FileManager: fm, Backend: backend}, &files.Config{}, false) {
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
	// An online search already made, its one candidate the torrent.
	c := candidatesOf(1)
	c.add([]foundCandidate{{nyaaID: 7, size: int64(len("episode three bytes"))}})
	c.online = true
	backend := torrents.NewFakeBackend()
	p := StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: backend}
	for range 4 {
		if !foundStep(context.Background(), p, &files.Config{}, false) {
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
	foundStep(context.Background(), StartLoopPayload{FileManager: &mockFileManagerForEpisodes{}, Backend: backend}, &files.Config{}, false)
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

	got, answered := searchFoundAnime(c, foundAnime(1, "Sousou no Frieren", 28))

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

	if !foundStep(context.Background(), p, &files.Config{}, true) {
		t.Fatal("the online search was the step's work")
	}
	asked := searches
	if asked == 0 || metafiles != 1 {
		t.Fatalf("searches %d, .torrent files %d: want the search and its one candidate read", searches, metafiles)
	}
	forgetFoundCandidatesInMemory()
	for range 3 {
		if !foundStep(context.Background(), p, &files.Config{}, true) {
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

// The row is written when the list or the online mark changes, and never for a set that didn't
// change (decisions/225).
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
	if got, ok := stored(); !ok || len(got.List) != 1 || got.List[0].NyaaID != 7 || got.Online {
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
	c.searchedOnline()
	c.persist()
	if got, ok := stored(); !ok || !got.Online {
		t.Fatalf("after the online search: %+v %v", got, ok)
	}
}

// A stored set older than 12 hours is dropped at the first use after a start, its row too: the
// same freshness rule as in memory.
func TestFoundCandidates_AStaleSetIsDroppedAtLoad(t *testing.T) {
	store := withFoundStore(t)
	old := files.FoundCandidates{AnimeID: 1, List: []files.FoundCandidate{{NyaaID: 7}}, Online: true,
		SearchedAt: time.Now().Add(-foundSearchFresh - time.Minute)}
	fresh := files.FoundCandidates{AnimeID: 2, List: []files.FoundCandidate{{NyaaID: 8}}, SearchedAt: time.Now()}
	for _, c := range []files.FoundCandidates{old, fresh} {
		if err := store.PutCandidates(c); err != nil {
			t.Fatal(err)
		}
	}

	if c := candidatesOf(1); len(c.list) != 0 || c.online {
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
