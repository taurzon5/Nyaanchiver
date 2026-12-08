package daemon

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// withOPEDStores points op_ed.json and search_queue.json at a temp folder.
func withOPEDStores(t *testing.T) (*files.OPEDStore, *files.SearchQueueStore) {
	t.Helper()
	dir := t.TempDir()
	op := files.NewOPEDStore(filepath.Join(dir, files.OPEDFileName))
	sq := files.NewSearchQueueStore(filepath.Join(dir, files.SearchQueueFileName))
	SetOPEDStore(op)
	SetSearchQueueStore(sq)
	t.Cleanup(func() { SetOPEDStore(nil); SetSearchQueueStore(nil) })
	return op, sq
}

// opedNyaa swaps the OP/ED search's Nyaa reads: results per title, file lists per Nyaa id. The
// returned counter is how many file lists were fetched (not read from the cache).
func opedNyaa(t *testing.T, results []nyaa.TorrentResult, lists map[int][]nyaa.TorrentFile, cached ...int) *int {
	t.Helper()
	fetched := 0
	prevScrap, prevCached, prevFetch := scrapOPED, opedCachedFileList, opedFetchFileList
	scrapOPED = func(string, bool) ([]nyaa.TorrentResult, error) { return results, nil }
	opedCachedFileList = func(id int) ([]nyaa.TorrentFile, bool) {
		if slices.Contains(cached, id) {
			return lists[id], true
		}
		return nil, false
	}
	opedFetchFileList = func(id int) ([]nyaa.TorrentFile, error) {
		fetched++
		l, ok := lists[id]
		if !ok {
			return nil, errors.New("no such torrent")
		}
		return l, nil
	}
	t.Cleanup(func() { scrapOPED, opedCachedFileList, opedFetchFileList = prevScrap, prevCached, prevFetch })
	// lookupSeries asks AniList for the chain: it doesn't know the anime, so the folder is its title.
	t.Cleanup(anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{}}`)), Header: make(http.Header)}, nil
	}))
	return &fetched
}

func opedAnime(id int, title string) anilist.MediaList {
	t := title
	return anilist.MediaList{Media: anilist.Media{Id: id, Status: anilist.MediaStatusFinished, Title: anilist.Title{Romaji: &t}}}
}

func opedRelease(n int, name string, seeders string) nyaa.TorrentResult {
	return nyaa.TorrentResult{Name: name, MagnetLink: fakeMagnet(n), Seeders: seeders, DetailURL: "https://nyaa.si/view/" + strconv.Itoa(n)}
}

func opedConfig(t *testing.T) *files.Config {
	c := files.DefaultConfig()
	c.CompletedAnimePath = t.TempDir()
	c.MinSeeders = 1
	c.MinFreeDiskGB = 0
	return c
}

func TestWantsOPED_AnimeOverQueueOverGlobal(t *testing.T) {
	on, off := true, false
	c := &files.Config{DownloadOPED: true}
	if got, from := wantsOPED(c, files.DownloadQueue{}, files.AnimeSettings{}); !got || from != OPEDFromGlobal {
		t.Fatalf("global: %v %s", got, from)
	}
	if got, from := wantsOPED(c, files.DownloadQueue{OPED: &off}, files.AnimeSettings{}); got || from != OPEDFromQueue {
		t.Fatalf("queue: %v %s", got, from)
	}
	if got, from := wantsOPED(&files.Config{}, files.DownloadQueue{OPED: &off}, files.AnimeSettings{OPED: &on}); !got || from != OPEDFromAnime {
		t.Fatalf("anime: %v %s", got, from)
	}
}

// The search picks the release with both an opening and an ending, adds it with every other file
// skipped into Extras, and records it.
func TestSearchOPED_TakesOnlyTheCreditlessFiles(t *testing.T) {
	store, _ := withOPEDStores(t)
	batch := []nyaa.TorrentFile{
		{Name: "[Grp] Show BD/Show - 01.mkv", SizeBytes: 1 << 30},
		{Name: "[Grp] Show BD/Extras/Show - NCOP.mkv", SizeBytes: 100 << 20},
		{Name: "[Grp] Show BD/Extras/Show - Menu.mkv", SizeBytes: 10 << 20},
	}
	creditless := []nyaa.TorrentFile{
		{Name: "[Grp] Show NC/Show - NCOP1.mkv", SizeBytes: 100 << 20},
		{Name: "[Grp] Show NC/Show - NCED1.mkv", SizeBytes: 100 << 20},
		{Name: "[Grp] Show NC/Show - PV1.mkv", SizeBytes: 50 << 20},
	}
	fetched := opedNyaa(t, []nyaa.TorrentResult{
		opedRelease(1, "[Grp] Show (BD 1080p)", "90"),
		opedRelease(2, "[Grp] Show - Creditless OP & ED", "5"),
		opedRelease(3, "[Grp] Show - NCOP (dead)", "0"),
	}, map[int][]nyaa.TorrentFile{1: batch, 2: creditless})
	backend := torrents.NewFakeBackend()
	fm := &mockFileManagerForEpisodes{savedEpisodes: []files.EpisodeStruct{{AnimeID: 7, EpisodeNumber: 1, EpisodeHash: "aa", LibraryPaths: []string{"/x"}}}}

	result, err := searchOPED(fm, backend, opedConfig(t), opedAnime(7, "Show"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Found || result.Release != "[Grp] Show - Creditless OP & ED" {
		t.Fatalf("result %+v, want the creditless release", result)
	}
	if want := []string{"[Grp] Show NC/Show - NCOP1.mkv", "[Grp] Show NC/Show - NCED1.mkv"}; !slices.Equal(result.Files, want) {
		t.Fatalf("files %v, want %v", result.Files, want)
	}
	// The named release is read first and has both: the batch's list is never fetched; the dead one
	// never reaches the reading.
	if *fetched != 1 || result.Candidates != 2 {
		t.Fatalf("fetched %d lists of %d candidates, want 1 of 2", *fetched, result.Candidates)
	}
	p, ok := backend.Placement(result.Hash)
	if !ok || p.Kind != torrents.PlacementExtras || !slices.Equal(p.Skip, []string{"[Grp] Show NC/Show - PV1.mkv"}) {
		t.Fatalf("placement %+v", p.PlacementRequest)
	}
	if _, in := backend.Get(result.Hash); !in || len(backend.PrioritizeCalls()) != 0 {
		t.Fatalf("the torrent must be added and left in its turn")
	}
	st, _ := store.Load()
	rec, ok := st.ByMedia(7)
	if !ok || rec.Hash != result.Hash || !rec.FollowsEpisodes || len(rec.Files) != 2 {
		t.Fatalf("record %+v", rec)
	}
}

// A release with only one side is taken when nothing better is found, and the file lists Nyaa is
// asked for stop at the cap; the kept ones are always read.
func TestSearchOPED_CapsTheFileListsItFetches(t *testing.T) {
	withOPEDStores(t)
	var results []nyaa.TorrentResult
	lists := map[int][]nyaa.TorrentFile{}
	for i := 1; i <= 6; i++ {
		results = append(results, opedRelease(i, "[Grp] Show (BD)", "10"))
		lists[i] = []nyaa.TorrentFile{{Name: "Show/Show - 01.mkv"}}
	}
	results = append(results, opedRelease(9, "[Grp] Show (BD) old", "1"))
	lists[9] = []nyaa.TorrentFile{{Name: "Show/Show - 01.mkv"}, {Name: "Show/NCED.mkv"}}
	fetched := opedNyaa(t, results, lists, 9)
	result, err := searchOPED(&mockFileManagerForEpisodes{}, torrents.NewFakeBackend(), opedConfig(t), opedAnime(7, "Show"), false)
	if err != nil {
		t.Fatal(err)
	}
	if *fetched != opedMaxFileListReads || result.Checked != opedMaxFileListReads+1 {
		t.Fatalf("fetched %d, checked %d", *fetched, result.Checked)
	}
	if !result.Found || !slices.Equal(result.Files, []string{"Show/NCED.mkv"}) {
		t.Fatalf("result %+v, want the kept list's ending", result)
	}
}

func TestSearchOPED_NothingFoundRecordsNothing(t *testing.T) {
	store, _ := withOPEDStores(t)
	opedNyaa(t, []nyaa.TorrentResult{opedRelease(1, "[Grp] Show (BD)", "10")}, map[int][]nyaa.TorrentFile{1: {{Name: "Show/Show - 01.mkv"}}})
	result, err := searchOPED(&mockFileManagerForEpisodes{}, torrents.NewFakeBackend(), opedConfig(t), opedAnime(7, "Show"), false)
	if err != nil || result.Found {
		t.Fatalf("result %+v err %v", result, err)
	}
	if st, _ := store.Load(); len(st.Records) != 0 {
		t.Fatalf("records %+v", st.Records)
	}
}

func TestSearchOPED_FailedAddTakesTheRecordBack(t *testing.T) {
	store, _ := withOPEDStores(t)
	opedNyaa(t, []nyaa.TorrentResult{opedRelease(1, "[Grp] Show NCOP", "10")}, map[int][]nyaa.TorrentFile{1: {{Name: "Show/NCOP.mkv"}}})
	backend := torrents.NewFakeBackend()
	backend.AddErr = errors.New("qBittorrent is down")
	if _, err := searchOPED(&mockFileManagerForEpisodes{}, backend, opedConfig(t), opedAnime(7, "Show"), false); err == nil {
		t.Fatal("want the add's error")
	}
	if st, _ := store.Load(); len(st.Records) != 0 {
		t.Fatalf("records %+v", st.Records)
	}
}

// observeOPED queues a finished anime whose episodes are all in the library, and nothing else; it
// never touches the episode entries.
func TestObserveOPED_QueuesTheDueAnimeOnly(t *testing.T) {
	store, sq := withOPEDStores(t)
	on := true
	c := &files.Config{}
	inLib := func(id int, hash string) files.EpisodeStruct {
		return files.EpisodeStruct{AnimeID: id, EpisodeNumber: 1, EpisodeHash: hash, LibraryPaths: []string{"/l"}}
	}
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = t.TempDir()
	// Anime 5's pack brought an NCOP.
	if err := backend.SetPlacement(torrents.PlacementRequest{Hash: "e5", SeriesDir: "Five", Kind: torrents.PlacementPack}); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.PlaceFiles("e5", []string{"Five BD/Five - 01.mkv", "Five BD/NC/NCOP.mkv"}); err != nil {
		t.Fatal(err)
	}
	saved := []files.EpisodeStruct{
		inLib(1, "e1"), inLib(2, "e2"), inLib(4, "e4"), inLib(5, "e5"),
		{AnimeID: 3, EpisodeNumber: 1, EpisodeHash: "e3"}, // still downloading
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = append(st.Records, files.OPEDRecord{MediaID: 4, Hash: "op4"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sq.Update(func(st *files.SearchQueueState) {
		st.Entries = []files.SearchQueueEntry{
			{MediaID: 1, Reason: files.SearchReasonMissing, Episodes: []int{2}},
			{MediaID: 6, Reason: files.SearchReasonOPED},
		}
	}); err != nil {
		t.Fatal(err)
	}
	airing := opedAnime(2, "Airing")
	airing.Media.Status = anilist.MediaStatusReleasing
	obs := func(a anilist.MediaList, missing ...int) opedObservation {
		return opedObservation{anime: a, missing: missing, settings: files.AnimeSettings{OPED: &on}}
	}
	observeOPED(c, backend, []opedObservation{
		obs(opedAnime(1, "One")), obs(airing), obs(opedAnime(3, "Three")),
		obs(opedAnime(4, "Four")), obs(opedAnime(5, "Five")),
		{anime: opedAnime(8, "Off"), settings: files.AnimeSettings{}},
		obs(opedAnime(9, "Missing one"), 3),
	}, true, append(saved, inLib(8, "e8"), inLib(9, "e9")), time.Now())

	st, _ := sq.Load()
	var got []string
	for _, e := range st.Entries {
		got = append(got, e.Reason+":"+strconv.Itoa(e.MediaID))
	}
	// 6 left: the check no longer follows it.
	if want := []string{"missing:1", "op_ed:1"}; !slices.Equal(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
}

// A check that couldn't read every list keeps the OP/ED entry of an anime it didn't see: a failed
// account's anime are missing from it, not gone (decisions/043).
func TestObserveOPED_IncompleteCheckKeepsAnUnseenAnimesEntry(t *testing.T) {
	_, sq := withOPEDStores(t)
	if _, err := sq.Update(func(st *files.SearchQueueState) {
		st.Entries = []files.SearchQueueEntry{{MediaID: 6, Reason: files.SearchReasonOPED}}
	}); err != nil {
		t.Fatal(err)
	}
	backend := torrents.NewFakeBackend()
	observeOPED(&files.Config{}, backend, nil, false, nil, time.Now())
	st, _ := sq.Load()
	if len(st.Entries) != 1 || st.Entries[0].MediaID != 6 {
		t.Errorf("entries after an incomplete check: %+v; want anime 6 kept", st.Entries)
	}
	observeOPED(&files.Config{}, backend, nil, true, nil, time.Now())
	st, _ = sq.Load()
	if len(st.Entries) != 0 {
		t.Errorf("entries after a complete check: %+v; want anime 6 gone", st.Entries)
	}
}

// The check's own observation of an anime with nothing missing drops its episode entry only.
func TestObserveQueue_LeavesTheOPEDEntryAlone(t *testing.T) {
	_, sq := withOPEDStores(t)
	if _, err := sq.Update(func(st *files.SearchQueueState) {
		st.Entries = []files.SearchQueueEntry{
			{MediaID: 1, Reason: files.SearchReasonMissing, Episodes: []int{2}},
			{MediaID: 1, Reason: files.SearchReasonOPED},
		}
	}); err != nil {
		t.Fatal(err)
	}
	observeQueue(&files.Config{SearchQueueAfterHours: 24}, []queueObservation{{anime: opedAnime(1, "One")}}, true, time.Now())
	st, _ := sq.Load()
	if len(st.Entries) != 1 || st.Entries[0].Reason != files.SearchReasonOPED {
		t.Fatalf("entries %+v", st.Entries)
	}
}

func TestDueEntry_PutsOPEDAfterTheEpisodes(t *testing.T) {
	RememberCheckedAnimes([]anilist.MediaList{opedAnime(1, "One"), opedAnime(2, "Two")})
	t.Cleanup(func() { RememberCheckedAnimes(nil) })
	now := time.Now()
	st := files.SearchQueueState{Entries: []files.SearchQueueEntry{
		{MediaID: 1, Reason: files.SearchReasonOPED, JoinedAt: now.Add(-time.Hour)},
		{MediaID: 2, Reason: files.SearchReasonMissing, JoinedAt: now},
	}}
	if e, _ := dueEntry(st, nil, now); e == nil || e.MediaID != 2 {
		t.Fatalf("due %+v, want the episode search first", e)
	}
}

func TestApplyOPEDResult(t *testing.T) {
	c := &files.Config{SearchQueuePeriod: "day", SearchQueueBudget: 10}
	now := time.Now()
	entries := func() []files.SearchQueueEntry {
		return []files.SearchQueueEntry{
			{MediaID: 1, Reason: files.SearchReasonMissing, Episodes: []int{3}},
			{MediaID: 1, Reason: files.SearchReasonOPED},
		}
	}
	st := files.SearchQueueState{Entries: entries()}
	applyOPEDResult(&st, c, 1, false, nil, now)
	if st.Used != 1 || len(st.Entries) != 2 || !st.Entries[1].RetryAt.Equal(now.Add(opedRetryWait)) || st.Entries[0].Misses != 0 {
		t.Fatalf("nothing found: %+v", st)
	}
	applyOPEDResult(&st, c, 1, true, nil, now)
	if st.Used != 2 || len(st.Entries) != 1 || st.Entries[0].Reason != files.SearchReasonMissing {
		t.Fatalf("found: %+v", st)
	}
	st = files.SearchQueueState{Entries: entries()}
	applyOPEDResult(&st, c, 1, false, errors.New("down"), now)
	if st.Used != 0 || !st.Entries[1].RetryAt.Equal(now.Add(queueErrorWait)) {
		t.Fatalf("error: %+v", st)
	}
}

// An OP/ED torrent goes, through the torrent, when the last episode of its anime goes; one taken by
// hand for an anime with no episode stays; the orphan sweep leaves every one alone.
func TestPruneOPED_FollowsTheAnimesEpisodes(t *testing.T) {
	store, _ := withOPEDStores(t)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = t.TempDir()
	for _, h := range []string{"op1", "op2", "op3"} {
		backend.AddCompleted(h, "/d")
		if err := backend.SetPlacement(torrents.PlacementRequest{Hash: h, SeriesDir: "S" + h, Kind: torrents.PlacementExtras}); err != nil {
			t.Fatal(err)
		}
		backend.AgePlacement(h, 2*orphanPlacementGrace)
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{
			{MediaID: 1, Hash: "op1", FollowsEpisodes: true},
			{MediaID: 2, Hash: "op2", FollowsEpisodes: true},
			{MediaID: 3, Hash: "op3"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saved := []files.EpisodeStruct{{AnimeID: 2, EpisodeNumber: 1, EpisodeHash: "e2"}}
	pruneOPED(backend, saved)
	if _, in := backend.Get("op1"); in {
		t.Fatal("anime 1 left the library: its OP/ED torrent must go")
	}
	if keep, asked := backend.RemovedKeepData["op1"]; !asked || keep {
		t.Fatalf("removed with keepData=%v, want false: the app deletes the files", keep)
	}
	st, _ := store.Load()
	if len(st.Records) != 2 {
		t.Fatalf("records %+v", st.Records)
	}
	// Out of the session, a recorded OP/ED torrent is not abandoned.
	for _, h := range []string{"op2", "op3"} {
		_ = backend.Remove(h, true)
	}
	pruneOrphanPlacements(backend, saved, time.Now())
	if _, ok := backend.Placement("op2"); !ok {
		t.Fatal("the orphan sweep took a recorded OP/ED torrent")
	}
}

// Organize gives an OP/ED torrent's files their names and, under disable_seeding, releases it with
// its files kept, marked first.
func TestOrganizeTorrent_ReleasesAnOPEDTorrent(t *testing.T) {
	store, _ := withOPEDStores(t)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = t.TempDir()
	backend.AddCompleted("op1", "/d")
	if err := backend.SetPlacement(torrents.PlacementRequest{Hash: "op1", SeriesDir: "S", Kind: torrents.PlacementExtras}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{{MediaID: 1, Hash: "op1"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c := &files.Config{DisableSeeding: true}
	if !organizeTorrent("op1", backend, nil, &mockFileManagerForEpisodes{}, c, false) {
		t.Fatal("organize must be done")
	}
	if p, _ := backend.Placement("op1"); !p.Completed {
		t.Fatal("the placement must be finalized")
	}
	if keep, asked := backend.RemovedKeepData["op1"]; !asked || !keep {
		t.Fatal("disable_seeding must release the torrent with its files")
	}
	if st, _ := store.Load(); !st.Records[0].Released {
		t.Fatal("the record must say released")
	}

	// Flagged released, but the removal never happened (a crash in between): the next organize
	// removes it all the same (decisions/119).
	delete(backend.RemovedKeepData, "op1")
	backend.AddCompleted("op1", "/d")
	if !organizeTorrent("op1", backend, nil, &mockFileManagerForEpisodes{}, c, false) {
		t.Fatal("the second organize must be done")
	}
	if keep, asked := backend.RemovedKeepData["op1"]; !asked || !keep {
		t.Fatal("a flagged OP/ED torrent back in qBittorrent stayed there")
	}
	// Out of qBittorrent, nothing is removed again.
	delete(backend.RemovedKeepData, "op1")
	if !organizeTorrent("op1", backend, nil, &mockFileManagerForEpisodes{}, c, false) {
		t.Fatal("organize of a released torrent must be done")
	}
	if _, asked := backend.RemovedKeepData["op1"]; asked {
		t.Fatal("a torrent already out of qBittorrent was removed again")
	}
}

func TestGetOPEDNow_Refusals(t *testing.T) {
	store, _ := withOPEDStores(t)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = t.TempDir()
	backend.AddCompleted("op1", "/d")
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{{MediaID: 1, Hash: "op1"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := GetOPEDNow(&mockFileManagerForEpisodes{}, backend, opedConfig(t), 1); !errors.Is(err, ErrOPEDTaken) {
		t.Fatalf("taken: %v", err)
	}
	if err := backend.SetPlacement(torrents.PlacementRequest{Hash: "p2", SeriesDir: "Two", Kind: torrents.PlacementPack}); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.PlaceFiles("p2", []string{"Two/Two - 01.mkv", "Two/Two - NCED.mkv"}); err != nil {
		t.Fatal(err)
	}
	fm := &mockFileManagerForEpisodes{savedEpisodes: []files.EpisodeStruct{{AnimeID: 2, EpisodeNumber: 1, EpisodeHash: "p2"}}}
	if _, err := GetOPEDNow(fm, backend, opedConfig(t), 2); !errors.Is(err, ErrOPEDInPack) {
		t.Fatalf("in pack: %v", err)
	}
}

// The blacklist pauses the anime's OP/ED torrent while it downloads (decisions/155).
func TestUnfinishedTorrentsOnlyOf_IncludesTheOPEDTorrent(t *testing.T) {
	store, _ := withOPEDStores(t)
	backend := torrents.NewFakeBackend()
	hash, err := backend.Add(fakeMagnet(5))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{{MediaID: 1, Hash: hash}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := unfinishedTorrentsOnlyOf(backend, nil, 1); !slices.Equal(got, []string{hash}) {
		t.Fatalf("got %v", got)
	}
}

// A failed OP/ED torrent loses its record, and the anime's search waits a week. One that had
// finished keeps it (decisions/247).
func TestHandleTorrentFailure_ForgetsAFailedOPEDTorrent(t *testing.T) {
	store, sq := withOPEDStores(t)
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{{MediaID: 1, Name: "One", Hash: "op1"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	backend := torrents.NewFakeBackend()
	backend.AddPaused("op1", "OP/ED", 300, 1000, false)
	before := time.Now()
	HandleTorrentFailure("op1", errors.New("stalled"), backend, &mockFileManagerForEpisodes{})
	if st, _ := store.Load(); len(st.Records) != 0 {
		t.Fatalf("records %+v", st.Records)
	}
	q, _ := sq.Load()
	if len(q.Entries) != 1 || q.Entries[0].Reason != files.SearchReasonOPED || q.Entries[0].RetryAt.Before(before.Add(opedRetryWait)) {
		t.Fatalf("entries %+v", q.Entries)
	}
}
