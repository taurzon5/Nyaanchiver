package daemon

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func bookCand(id int, name string, size int64, seeders int) nyaa.BookCandidate {
	return nyaa.BookCandidate{
		Row:     nyaa.Row{Name: name, Size: size, Seeders: fmt.Sprint(seeders), Magnet: fmt.Sprintf("magnet:?xt=urn:btih:%040d", id)},
		NyaaID:  id,
		Release: nyaa.ParseBookRelease(name),
	}
}

func volumeFiles(prefix string, from, to int, size int64) []nyaa.TorrentFile {
	var out []nyaa.TorrentFile
	for v := from; v <= to; v++ {
		out = append(out, nyaa.TorrentFile{Name: fmt.Sprintf("%s v%02d (Digital).cbz", prefix, v), SizeBytes: size})
	}
	return out
}

func finishedManga(volumes int) anilist.BookMedia {
	title := "Drops of God"
	return anilist.BookMedia{Id: 1, Format: anilist.MediaFormatManga, Title: anilist.Title{English: &title}, Volumes: &volumes}
}

// The fixed rule: the release covering the most wanted volumes wins (the pack), its files of volumes
// already owned are skipped, and nothing else is taken once everything is covered.
func TestPickBookReleases_FixedRule(t *testing.T) {
	cfg := files.DefaultConfig()
	media := finishedManga(10)
	want := map[int]bool{}
	for v := 4; v <= 10; v++ {
		want[v] = true
	}
	lists := map[int][]nyaa.TorrentFile{
		11: volumeFiles("Drops of God", 1, 10, 150<<20),
		12: volumeFiles("Drops of God", 4, 6, 150<<20),
		13: volumeFiles("Drops of God", 7, 10, 150<<20),
	}
	cands := []nyaa.BookCandidate{
		bookCand(12, "Drops of God v04-06 (Digital) (Rillant)", 450<<20, 10),
		bookCand(11, "Drops of God v01-10 (Digital) (Rillant)", 1500<<20, 10),
		bookCand(13, "Drops of God v07-10 (Digital) (Rillant)", 600<<20, 10),
		bookCand(14, "Drops of God - Chapter 99 (Digital)", 30<<20, 50),
	}
	picks := pickBookReleases(cfg, media, cands, want, nil, func(id int) ([]nyaa.TorrentFile, error) { return lists[id], nil })
	if len(picks) != 1 || picks[0].cand.NyaaID != 11 {
		t.Fatalf("picks = %+v, want the pack alone", picks)
	}
	if !slices.Equal(picks[0].covers, []int{4, 5, 6, 7, 8, 9, 10}) || len(picks[0].skip) != 3 || len(picks[0].taken) != 7 {
		t.Errorf("pick covers %v, skips %v, takes %d", picks[0].covers, picks[0].skip, len(picks[0].taken))
	}
	if len(want) != 0 {
		t.Errorf("still wanted: %v", want)
	}
}

// What doesn't pass never gets picked: another kind, too few seeders, above the pack ceiling, a bare
// number that isn't volume-sized. A bare number that fits is a volume (decisions/226's caller half).
func TestPickBookReleases_Filters(t *testing.T) {
	cfg := files.DefaultConfig()
	cfg.MinSeeders = 3
	novelTitle := "Liar Liar"
	five := 5
	novel := anilist.BookMedia{Id: 2, Format: anilist.MediaFormatNovel, Title: anilist.Title{English: &novelTitle}, Volumes: &five}
	want := map[int]bool{1: true, 2: true}
	lists := map[int][]nyaa.TorrentFile{
		21: {{Name: "Liar Liar v01.cbz", SizeBytes: 100 << 20}},
		22: {{Name: "Liar Liar v02.epub", SizeBytes: 5 << 20}},
		24: {{Name: "Liar Liar 01.epub", SizeBytes: 5 << 20}},
		25: {{Name: "Liar Liar v01-05.epub", SizeBytes: 5 << 20}},
	}
	cands := []nyaa.BookCandidate{
		bookCand(21, "Liar Liar v01 (Digital) [Manga] cbz", 100<<20, 10),
		bookCand(22, "Liar Liar Vol. 2 [EPUB]", 5<<20, 1),
		bookCand(23, "Liar Liar v01-05 [EPUB]", 3<<30, 10),
		bookCand(24, "[EHJR] Liar Liar 01 (LN) EPUB", 5<<20, 10),
	}
	picks := pickBookReleases(cfg, novel, cands, want, nil, func(id int) ([]nyaa.TorrentFile, error) { return lists[id], nil })
	if len(picks) != 1 || picks[0].cand.NyaaID != 24 || !slices.Equal(picks[0].covers, []int{1}) {
		t.Fatalf("picks = %+v, want only the bare-numbered EPUB as volume 1", picks)
	}
	if !want[2] {
		t.Error("volume 2 came from a release with too few seeders")
	}
}

// bareFiles names a pack's files with bare numbers, as many Komga-ready packs do.
func bareFiles(prefix string, from, to int, size int64) []nyaa.TorrentFile {
	var out []nyaa.TorrentFile
	for v := from; v <= to; v++ {
		out = append(out, nyaa.TorrentFile{Name: fmt.Sprintf("%s %02d (Digital).cbz", prefix, v), SizeBytes: size})
	}
	return out
}

// A pack whose files carry bare numbers within its volumes: each file is its volume, so the files of
// volumes the title has are skipped, as marked ones are. Numbers past the pack's volumes may be
// chapters: those files are all taken, as the release's name says (decisions/241).
func TestPickBookReleases_BareNumberedFilesSkipOwnedVolumes(t *testing.T) {
	cfg := files.DefaultConfig()
	media := finishedManga(10)
	want := map[int]bool{}
	for v := 4; v <= 10; v++ {
		want[v] = true
	}
	cands := []nyaa.BookCandidate{bookCand(11, "Drops of God v01-10 (Digital) (Rillant)", 1500<<20, 10)}
	files := func(int) ([]nyaa.TorrentFile, error) {
		return append(bareFiles("Drops of God", 1, 10, 150<<20), nyaa.TorrentFile{Name: "Drops of God 10.5 (Digital).cbz", SizeBytes: 60 << 20}), nil
	}
	picks := pickBookReleases(cfg, media, cands, want, nil, files)
	if len(picks) != 1 || len(picks[0].taken) != 8 || len(picks[0].skip) != 3 {
		t.Fatalf("picks = %+v, want volumes 4-10 and 10.5 taken, 1-3 skipped", picks)
	}
	if picks[0].volumes[0] != (nyaa.NumberRange{From: 4, To: 10.5}) {
		t.Errorf("recorded volumes %v, want 4-10.5", picks[0].volumes)
	}

	chapters := func(int) ([]nyaa.TorrentFile, error) { return bareFiles("Drops of God", 1, 25, 30<<20), nil }
	cands = []nyaa.BookCandidate{bookCand(12, "Drops of God v01-03 (Digital)", 750<<20, 10)}
	picks = pickBookReleases(cfg, media, cands, map[int]bool{2: true, 3: true}, nil, chapters)
	if len(picks) != 1 || len(picks[0].taken) != 25 {
		t.Fatalf("picks = %+v, want every file of a pack whose bare numbers aren't its volumes", picks)
	}
}

// A picked pack's side volumes (volume 0, a decimal one) come along, outside AniList's count,
// unless the title has them already (decisions/241).
func TestPickBookReleases_SideVolumesComeAlongUnlessOwned(t *testing.T) {
	cfg := files.DefaultConfig()
	list := append(volumeFiles("Drops of God", 0, 10, 150<<20), nyaa.TorrentFile{Name: "Drops of God v10.5 (Digital).cbz", SizeBytes: 60 << 20})
	cands := []nyaa.BookCandidate{bookCand(11, "Drops of God v00-10.5 (Digital) (Rillant)", 1800<<20, 10)}
	wantAll := func() map[int]bool {
		w := map[int]bool{}
		for v := 1; v <= 10; v++ {
			w[v] = true
		}
		return w
	}
	files := func(int) ([]nyaa.TorrentFile, error) { return list, nil }
	picks := pickBookReleases(cfg, finishedManga(10), cands, wantAll(), nil, files)
	if len(picks) != 1 || len(picks[0].taken) != 12 {
		t.Fatalf("picks = %+v, want volumes 0-10 and 10.5 taken", picks)
	}
	picks = pickBookReleases(cfg, finishedManga(10), cands, wantAll(), map[float64]bool{10.5: true}, files)
	if len(picks) != 1 || len(picks[0].taken) != 11 || !slices.Equal(picks[0].skip, []string{"Drops of God v10.5 (Digital).cbz"}) {
		t.Fatalf("picks = %+v, want the owned volume 10.5 skipped", picks)
	}
}

// The side volumes a title has are read file by file from its book torrents' records: their merged
// volume ranges fold 10.5 into 10 (decisions/241).
func TestOwnedBookVolumes_SideVolumesFromTheRecordsFiles(t *testing.T) {
	downloads := withBookStores(t)
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all["aa"] = files.BookDownload{Hash: "aa", MediaID: 1, Released: true, Volumes: []nyaa.NumberRange{{From: 0, To: 10.5}},
			Files: []string{"Pack/Drops of God v00.cbz", "Pack/Drops of God v10 (Digital).cbz", "Pack/Drops of God v10.5 (Digital).cbz"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cfg := files.DefaultConfig()
	cfg.BookCountExisting = false
	owned, side := ownedBookVolumes(cfg, torrentsFake(t), finishedManga(10), nyaa.BookFileManga)
	if !owned[10] || !owned[0] || !side[0] || !side[10.5] || side[10] {
		t.Errorf("owned %v, side %v; want side volumes 0 and 10.5 only", sortedKeys(owned), side)
	}

	// A bare-numbered pack's files are read as its pick read them: within the record's volumes, its
	// 10.5 is a side volume; a chapter pack's 000 and 15.5 are not.
	bare := files.BookDownload{Hash: "bb", Volumes: []nyaa.NumberRange{{From: 1, To: 10.5}}, Files: []string{"Drops of God 01.cbz", "Drops of God 10.5.cbz"}}
	chapters := files.BookDownload{Hash: "cc", Volumes: []nyaa.NumberRange{{From: 1, To: 3}}, Files: []string{"Drops of God 000.cbz", "Drops of God 015.5.cbz", "Drops of God 025.cbz"}}
	side = map[float64]bool{}
	addRecordSideVolumes(side, bare)
	addRecordSideVolumes(side, chapters)
	if !side[10.5] || side[0] || side[15.5] {
		t.Errorf("side = %v, want 10.5 only", side)
	}
}

// seriesFolderWith puts sparse files of size bytes in the title's series folder under books.
func seriesFolderWith(t *testing.T, books, name string, size int64, fileNames ...string) {
	t.Helper()
	dir := filepath.Join(books, bookSeriesDir(files.DownloadRoot{Kind: files.RootKindBooks}, nyaa.BookFileManga, name))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range fileNames {
		f, err := os.Create(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

// With book_count_existing, a series folder's bare-numbered files (Title 01.cbz) count as the
// volumes they number when every bare number fits AniList's volume count and each file is
// volume-sized; otherwise the numbers may be chapters, and none counts (decisions/265).
func TestOwnedBookVolumes_BareNumberedFilesInTheSeriesFolder(t *testing.T) {
	withBookStores(t)
	cfg, books := booksConfig(t)
	cfg.BookCountExisting = true
	backend := torrentsFake(t)
	named := func(name string, volumes *int) anilist.BookMedia {
		return anilist.BookMedia{Id: 1, Format: anilist.MediaFormatManga, Title: anilist.Title{English: &name}, Volumes: volumes}
	}
	twelve := 12

	seriesFolderWith(t, books, "Volumes Title", 150<<20, "Volumes Title 01.cbz", "Volumes Title 02 (Digital).cbz", "Volumes Title 03.cbz")
	seriesFolderWith(t, books, "Volumes Title", 150<<20, "Volumes Title v04 (Digital).cbz")
	owned, _ := ownedBookVolumes(cfg, backend, named("Volumes Title", &twelve), nyaa.BookFileManga)
	if got := sortedKeys(owned); !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Errorf("volumes named by bare numbers = %v, want 1 2 3 and the marked 4", got)
	}

	var chapters []string
	for c := 1; c <= 30; c++ {
		chapters = append(chapters, fmt.Sprintf("Chapters Title %03d.cbz", c))
	}
	seriesFolderWith(t, books, "Chapters Title", 30<<20, chapters...)
	if owned, _ := ownedBookVolumes(cfg, backend, named("Chapters Title", &twelve), nyaa.BookFileManga); len(owned) != 0 {
		t.Errorf("chapters 1-30 of a 12-volume title = %v, want none counted", sortedKeys(owned))
	}

	seriesFolderWith(t, books, "Small Title", 5<<20, "Small Title 01.cbz", "Small Title 02.cbz")
	if owned, _ := ownedBookVolumes(cfg, backend, named("Small Title", &twelve), nyaa.BookFileManga); len(owned) != 0 {
		t.Errorf("chapter-sized files = %v, want none counted", sortedKeys(owned))
	}

	seriesFolderWith(t, books, "Running Title", 150<<20, "Running Title 01.cbz")
	if owned, _ := ownedBookVolumes(cfg, backend, named("Running Title", nil), nyaa.BookFileManga); len(owned) != 0 {
		t.Errorf("no volume count on AniList = %v, want none counted", sortedKeys(owned))
	}
}

// Without book_read_volumes, the volumes read on every list are not wanted; a running title wants
// what its releases offer.
func TestWantedBookVolumes(t *testing.T) {
	cfg := files.DefaultConfig()
	cfg.BookReadVolumes = false
	lists := []ReadingSource{{ProgressVolumes: 3}, {ProgressVolumes: 5}}
	got := wantedBookVolumes(cfg, finishedManga(6), lists, map[int]bool{6: true}, nil)
	if keys := sortedKeys(got); !slices.Equal(keys, []int{4, 5}) {
		t.Errorf("finished = %v, want 4 5 (3 read by the slowest reader, 6 owned)", keys)
	}
	running := anilist.BookMedia{Id: 3, Format: anilist.MediaFormatManga}
	cfg.BookReadVolumes = true
	got = wantedBookVolumes(cfg, running, nil, map[int]bool{1: true}, map[int]bool{1: true, 2: true, 3: true})
	if keys := sortedKeys(got); !slices.Equal(keys, []int{2, 3}) {
		t.Errorf("running = %v, want 2 3", keys)
	}
}

// The search queue keeps book entries the anime check never sees, and runs them after the anime
// entries and before the OP/ED ones (decisions/232).
func TestSearchQueue_BookEntries(t *testing.T) {
	SetBookStore(files.NewBookStore(t.TempDir() + "/" + files.BookTitlesFileName))
	t.Cleanup(func() { SetBookStore(nil) })
	if _, err := bookStore.Load().Update(func(all map[int]files.BookTitle) error {
		all[500] = files.BookTitle{MediaID: 500, Name: "A book", ByHand: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	st := files.SearchQueueState{Entries: []files.SearchQueueEntry{
		{MediaID: 500, Reason: files.SearchReasonBook, JoinedAt: now.Add(-3 * time.Hour)},
		{MediaID: 9, Reason: files.SearchReasonOPED, JoinedAt: now.Add(-4 * time.Hour)},
		{MediaID: 501, Reason: files.SearchReasonBook, JoinedAt: now.Add(-5 * time.Hour)}, // not followed
	}}
	rememberSnapshotForTest(t, 9)
	if e, _ := dueEntry(st, nil, now); e == nil || e.MediaID != 500 {
		t.Fatalf("due = %+v, want the followed book title before the OP/ED entry", e)
	}
	// The books worker skips the older entry of a title not followed now, as the shared one does.
	if e, _ := dueBookEntry(st, map[int]bool{500: true}, now); e == nil || e.MediaID != 500 {
		t.Fatalf("books worker due = %+v, want the followed title's entry", e)
	}
}

// aniListDown answers every AniList request with a 500, as when AniList is down.
func aniListDown(t *testing.T) {
	t.Helper()
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	t.Cleanup(restore)
	lastBookCheck.Store(nil)
	t.Cleanup(func() { lastBookCheck.Store(nil) })
}

// followByHand follows the titles by hand, as `books add` does.
func followByHand(t *testing.T, ids ...int) {
	t.Helper()
	if _, err := bookStore.Load().Update(func(all map[int]files.BookTitle) error {
		for _, id := range ids {
			all[id] = files.BookTitle{MediaID: id, Name: fmt.Sprint("Title ", id), ByHand: true}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func bookEntries(t *testing.T, sq *files.SearchQueueStore) map[int]files.SearchQueueEntry {
	t.Helper()
	st, err := sq.Load()
	if err != nil {
		t.Fatal(err)
	}
	out := map[int]files.SearchQueueEntry{}
	for _, e := range st.Entries {
		if e.Reason == files.SearchReasonBook {
			out[e.MediaID] = e
		}
	}
	return out
}

// AniList down at start: the titles' media can't be read and the reading lists weren't read. Their
// book entries keep their schedules, instead of being dropped and all searched at once when AniList
// is back. Once every list was read, a title on none of them and not followed by hand loses its entry
// (decisions/239).
func TestObserveBooks_KeepsTheSchedulesWhileAniListIsDown(t *testing.T) {
	_, sq := withSweepStores(t)
	withBookStores(t)
	aniListDown(t)
	followByHand(t, 500)
	now := time.Now()
	week := now.Add(5 * 24 * time.Hour)
	if _, err := sq.Update(func(st *files.SearchQueueState) {
		st.Entries = []files.SearchQueueEntry{
			{MediaID: 500, Reason: files.SearchReasonBook, JoinedAt: now.Add(-48 * time.Hour), RetryAt: week},
			{MediaID: 600, Reason: files.SearchReasonBook, JoinedAt: now.Add(-48 * time.Hour), RetryAt: week}, // a list title
		}
	}); err != nil {
		t.Fatal(err)
	}
	cfg := files.DefaultConfig()
	observeBooks(cfg, nil, followedBookStates(), now)
	got := bookEntries(t, sq)
	for _, id := range []int{500, 600} {
		if e, ok := got[id]; !ok || !e.RetryAt.Equal(week) {
			t.Errorf("title %d's entry = %+v (kept %v), want it kept with its schedule", id, e, ok)
		}
	}

	lastBookCheck.Store(&bookCheckResult{At: now, Titles: map[int]listedBook{}})
	observeBooks(cfg, nil, followedBookStates(), now)
	got = bookEntries(t, sq)
	if _, ok := got[600]; ok {
		t.Error("every list read and the title on none: its entry stayed")
	}
	if _, ok := got[500]; !ok {
		t.Error("a title followed by hand lost its entry while AniList is down")
	}
}

// A queued book search whose title AniList can't read now keeps the entry, waits queueErrorWait and
// costs no budget (decisions/239).
func TestRunQueuedBookSearch_WaitsWhileAniListIsDown(t *testing.T) {
	_, sq := withSweepStores(t)
	withBookStores(t)
	aniListDown(t)
	followByHand(t, 500)
	entry := files.SearchQueueEntry{MediaID: 500, Reason: files.SearchReasonBook, JoinedAt: time.Now().Add(-time.Hour)}
	if _, err := sq.Update(func(st *files.SearchQueueState) { st.Entries = []files.SearchQueueEntry{entry} }); err != nil {
		t.Fatal(err)
	}
	cfg := files.DefaultConfig()
	runQueuedBookSearch(t.Context(), StartLoopPayload{Backend: torrentsFake(t)}, cfg, entry, true)
	st, _ := sq.Load()
	got, ok := bookEntries(t, sq)[500]
	if !ok {
		t.Fatal("the entry of a followed title was dropped while AniList is down")
	}
	if wait := time.Until(got.RetryAt); wait < queueErrorWait-time.Minute || wait > queueErrorWait {
		t.Errorf("retry in %v, want about %v", wait, queueErrorWait)
	}
	if st.Used != 0 || st.BookUsed != 0 {
		t.Errorf("budgets charged: shared %d, books %d", st.Used, st.BookUsed)
	}
}

// Both workers can pick the same due entry. The one that waited for the lock finds it already run
// (its next search a week on) and searches nothing, charging neither budget (decisions/232).
func TestRunQueuedBookSearch_SkipsAnEntryTheOtherWorkerRan(t *testing.T) {
	_, sq := withSweepStores(t)
	withBookStores(t)
	followByHand(t, 1)
	media := finishedManga(10)
	lastBookCheck.Store(&bookCheckResult{At: time.Now(), Titles: map[int]listedBook{1: {Media: media}}})
	t.Cleanup(func() { lastBookCheck.Store(nil) })
	nyaaCalls := 0
	t.Cleanup(nyaa.MockNyaaHttpGet(func(string) (*http.Response, error) {
		nyaaCalls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))
	stale := files.SearchQueueEntry{MediaID: 1, Reason: files.SearchReasonBook, JoinedAt: time.Now().Add(-time.Hour)}
	ran := stale
	ran.LastSearchAt, ran.RetryAt = time.Now(), time.Now().Add(bookSearchEvery)
	if _, err := sq.Update(func(st *files.SearchQueueState) { st.Entries = []files.SearchQueueEntry{ran} }); err != nil {
		t.Fatal(err)
	}
	cfg := files.DefaultConfig()
	runQueuedBookSearch(t.Context(), StartLoopPayload{Backend: torrentsFake(t)}, cfg, stale, false)
	if nyaaCalls != 0 {
		t.Errorf("searched Nyaa %d times for an entry the other worker just ran", nyaaCalls)
	}
	if st, _ := sq.Load(); st.Used != 0 || st.BookUsed != 0 {
		t.Errorf("budgets charged: shared %d, books %d", st.Used, st.BookUsed)
	}
}

// The sweep reads English Literature only with books and book_sweep_literature on.
func TestSweepCategories_Literature(t *testing.T) {
	cfg := files.DefaultConfig()
	if slices.Contains(sweepCategories(cfg, nil), nyaa.LiteratureEnglish) {
		t.Error("books off: the sweep read Literature")
	}
	cfg.BooksEnabled = true
	if !slices.Contains(sweepCategories(cfg, nil), nyaa.LiteratureEnglish) {
		t.Error("books on: the sweep didn't read Literature")
	}
	cfg.BookSweepLiterature = false
	if slices.Contains(sweepCategories(cfg, nil), nyaa.LiteratureEnglish) {
		t.Error("book_sweep_literature off: the sweep read Literature")
	}
}

// leftTitle is title 7, on alice's AniList reading list as CURRENT at the last book check; cfg
// still reads that list.
func leftTitle(cfg *files.Config) map[int]listedBook {
	cfg.AnilistUsernames = []string{"alice"}
	name := "Gone"
	return map[int]listedBook{7: {
		Media: anilist.BookMedia{Id: 7, Format: anilist.MediaFormatManga, Title: anilist.Title{English: &name}},
		Lists: []ReadingSource{{Account: "anilist:alice", Status: "CURRENT"}},
	}}
}

// book_left_list follow marks a title that left the lists as added by hand; keep leaves it be.
func TestLeftBookTitles(t *testing.T) {
	withBookStores(t)
	cfg := files.DefaultConfig()
	prev := leftTitle(cfg)
	leftBookTitles(cfg, nil, prev, map[int]listedBook{})
	if all, _ := bookStore.Load().All(); all[7].ByHand {
		t.Fatal("keep: the title was followed again")
	}
	cfg.BookLeftList = files.BookLeftFollow
	leftBookTitles(cfg, nil, prev, map[int]listedBook{})
	if all, _ := bookStore.Load().All(); !all[7].ByHand {
		t.Fatal("follow: the title wasn't kept followed")
	}
	if _, err := GetBookNow(t.Context(), cfg, nil, 12345); !errors.Is(err, ErrBookNotFollowed) {
		t.Errorf("get-now on an unfollowed title = %v", err)
	}
}

// rememberSnapshotForTest makes the anime ids part of the last check's snapshot, as a check leaves it.
func rememberSnapshotForTest(t *testing.T, ids ...int) {
	t.Helper()
	var list []anilist.MediaList
	for _, id := range ids {
		list = append(list, anilist.MediaList{Media: anilist.Media{Id: id}})
	}
	RememberCheckedAnimes(list)
	t.Cleanup(func() { RememberCheckedAnimes(nil) })
}

// book_left_list delete removes the automatic book torrents of a title that left the lists, never a
// release picked by hand, and nothing at all under keep forever (decisions/121, 137).
func TestLeftBookTitles_DeleteSparesHandPicks(t *testing.T) {
	downloads := withBookStores(t)
	backend := torrentsFake(t)
	for _, h := range []string{"auto1", "hand1"} {
		backend.AddCompleted(h, t.TempDir())
	}
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all["auto1"] = files.BookDownload{Hash: "auto1", MediaID: 7, Origin: files.BookOriginAuto}
		all["hand1"] = files.BookDownload{Hash: "hand1", MediaID: 7, Origin: files.BookOriginHand}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cfg := files.DefaultConfig()
	cfg.BookLeftList = files.BookLeftDelete
	prev := leftTitle(cfg)

	cfg.AutoDeleteDownloads = false
	leftBookTitles(cfg, backend, prev, map[int]listedBook{})
	if _, in := backend.Get("auto1"); !in {
		t.Fatal("keep forever: an automatic book torrent was deleted")
	}
	cfg.AutoDeleteDownloads = true
	leftBookTitles(cfg, backend, prev, map[int]listedBook{})
	if _, in := backend.Get("auto1"); in {
		t.Error("the automatic book torrent stayed")
	}
	if _, in := backend.Get("hand1"); !in {
		t.Error("a release picked by hand was deleted")
	}
	if _, ok := bookDownloadByHash("hand1"); !ok {
		t.Error("the hand pick's record went")
	}
}

// A title gone from the lists only because the settings stopped reading them (a status taken out
// of book_statuses, a username removed) left no list: book_left_list delete and follow leave it be
// (decisions/238).
func TestLeftBookTitles_SettingsChangeIsNoDeparture(t *testing.T) {
	downloads := withBookStores(t)
	backend := torrentsFake(t)
	backend.AddCompleted("auto1", t.TempDir())
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all["auto1"] = files.BookDownload{Hash: "auto1", MediaID: 7, Origin: files.BookOriginAuto}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*files.Config){
		"status no longer read":  func(c *files.Config) { c.BookStatuses = []string{"PLANNING"} },
		"username removed":       func(c *files.Config) { c.AnilistUsernames = []string{"bob"} },
		"no reading list at all": func(c *files.Config) { c.BookStatuses = nil },
	} {
		for _, left := range []string{files.BookLeftDelete, files.BookLeftFollow} {
			cfg := files.DefaultConfig()
			cfg.AutoDeleteDownloads = true
			cfg.BookLeftList = left
			prev := leftTitle(cfg)
			change(cfg)
			leftBookTitles(cfg, backend, prev, map[int]listedBook{})
			if _, in := backend.Get("auto1"); !in {
				t.Fatalf("%s, %s: the title's book torrent was deleted", name, left)
			}
			if all, _ := bookStore.Load().All(); all[7].ByHand {
				t.Fatalf("%s, %s: the title was followed by hand", name, left)
			}
		}
	}
	// Taken off a list still read: a departure.
	cfg := files.DefaultConfig()
	cfg.AutoDeleteDownloads = true
	cfg.BookLeftList = files.BookLeftDelete
	leftBookTitles(cfg, backend, leftTitle(cfg), map[int]listedBook{})
	if _, in := backend.Get("auto1"); in {
		t.Error("a title taken off a list still read kept its book torrent")
	}
}

// The anime pools never hold Literature rows (decisions/194's window, decisions/232).
func TestAnimeRows_LeaveLiteratureOut(t *testing.T) {
	rows := []nyaa.Row{{Name: "a", Category: nyaa.CategoryEnglish}, {Name: "b", Category: nyaa.LiteratureEnglish}}
	if got := animeRows(rows); len(got) != 1 || got[0].Name != "a" {
		t.Fatalf("animeRows = %+v", got)
	}
}

// The rows an anime set to wait for the full first-day set judges hold no Literature row either:
// an older Literature upload would move the pool's window back (decisions/194).
func TestWaitRows_LeaveLiteratureOut(t *testing.T) {
	store, _ := withSweepStores(t)
	now := time.Now()
	anime := nyaa.Row{ID: 1, Name: "[A] Show - 01 (1080p)", Category: nyaa.CategoryEnglish, Date: now.Add(-2 * time.Hour)}
	book := nyaa.Row{ID: 2, Name: "Drops of God v01 (Digital)", Category: nyaa.LiteratureEnglish, Date: now.Add(-20 * 24 * time.Hour)}
	if err := store.Save(files.SweepRun{ReadAt: now.Add(-time.Hour), Rows: []nyaa.Row{anime, book}}, 30); err != nil {
		t.Fatal(err)
	}
	got := (&checkRows{now: now}).waitRows(6 * time.Hour)
	if len(got.rows) != 1 || got.rows[0].ID != 1 {
		t.Fatalf("waitRows = %+v, want the anime row only", got.rows)
	}
	if !got.from.Equal(anime.Date) {
		t.Errorf("from = %v, want the anime row's %v", got.from, anime.Date)
	}
}

func torrentsFake(t *testing.T) *torrents.FakeBackend {
	t.Helper()
	b := torrents.NewFakeBackend()
	b.LibraryRoot = t.TempDir()
	return b
}

// One chapter of a volume in the series folder doesn't make the volume owned, or it would never
// download (decisions/265); a volume's file that lists its chapters does.
func TestOwnedBookVolumes_AChapterIsNotItsVolume(t *testing.T) {
	withBookStores(t)
	cfg, books := booksConfig(t)
	cfg.BookCountExisting = true
	seriesFolderWith(t, books, "Drops of God", 30<<20,
		"Drops of God Vol.01 Ch.003.cbz", "Drops of God - c009 (v02).cbz", "Drops of God v03 (c017-024).cbz", "Drops of God v04 (Digital).cbz",
		"Drops of God v10.5 c090.cbz")
	owned, side := ownedBookVolumes(cfg, torrentsFake(t), finishedManga(10), nyaa.BookFileManga)
	if got := sortedKeys(owned); !slices.Equal(got, []int{3, 4}) || len(side) != 0 {
		t.Errorf("owned = %v, side = %v; want 3 and 4 only", got, side)
	}
}

// A release of one chapter is never picked for its volume.
func TestPickBookReleases_AChapterIsNotItsVolume(t *testing.T) {
	want := map[int]bool{1: true}
	cands := []nyaa.BookCandidate{bookCand(21, "Drops of God Vol.01 Ch.003 (Digital)", 30<<20, 50)}
	picks := pickBookReleases(files.DefaultConfig(), finishedManga(10), cands, want, nil, func(int) ([]nyaa.TorrentFile, error) {
		return []nyaa.TorrentFile{{Name: "Drops of God Vol.01 Ch.003.cbz", SizeBytes: 30 << 20}}, nil
	})
	if len(picks) != 0 || !want[1] {
		t.Errorf("picks = %+v, still wanted %v; want nothing picked", picks, want)
	}
}

// Nor is one whose name doesn't say it is a chapter, once its only file does: its bare 003 fits the
// title's volumes, and "v01" holds one chapter of it.
func TestPickBookReleases_AChapterByItsFile(t *testing.T) {
	for name, file := range map[string]string{
		"Drops of God 003 (Digital)": "Drops of God Vol.01 Ch.003.cbz",
		"Drops of God v01 (Digital)": "Drops of God v01 c001.cbz",
		"Drops of God 003 (CBZ)":     "Drops of God Chapter 3.cbz",
		"Drops of God v01 (CBZ)":     "Drops of God c001.cbz",
	} {
		want := map[int]bool{1: true, 3: true}
		picks := pickBookReleases(files.DefaultConfig(), finishedManga(10), []nyaa.BookCandidate{bookCand(22, name, 30<<20, 50)}, want, nil,
			func(int) ([]nyaa.TorrentFile, error) {
				return []nyaa.TorrentFile{{Name: file, SizeBytes: 30 << 20}}, nil
			})
		if len(picks) != 0 || len(want) != 2 {
			t.Errorf("%s: picks %+v, still wanted %v; want nothing picked", name, picks, want)
		}
	}
	// A volume cut into chapter files is picked, and recorded as the volume; so is one whose files
	// name chapters only, but for one with a volume of its own.
	want := map[int]bool{1: true, 2: true}
	picks := pickBookReleases(files.DefaultConfig(), finishedManga(10), []nyaa.BookCandidate{bookCand(24, "Drops of God v01 (Digital)", 60<<20, 50)}, want, nil,
		func(int) ([]nyaa.TorrentFile, error) {
			return []nyaa.TorrentFile{{Name: "Drops of God c001.cbz", SizeBytes: 30 << 20}, {Name: "Drops of God c003 (v2).cbz", SizeBytes: 30 << 20}}, nil
		})
	if len(picks) != 1 || len(picks[0].taken) != 2 || len(picks[0].volumes) != 1 || picks[0].volumes[0].From != 1 {
		t.Errorf("a volume in unmarked chapter files: picks %+v, want it whole as volume 1", picks)
	}
	// A one-shot is one chapter.
	title, oneShot := "Goodbye, Eri", nyaa.BookCandidate{}
	oneShot = bookCand(25, "Goodbye, Eri (Digital)", 60<<20, 50)
	oneShot.Release.Volumes = []nyaa.NumberRange{{From: 1, To: 1}} // as the scans set it
	for _, file := range []string{"Goodbye, Eri v01 c001.cbz", "Goodbye, Eri c001.cbz"} {
		picks = pickBookReleases(files.DefaultConfig(), anilist.BookMedia{Id: 9, Format: anilist.MediaFormatOneShot, Title: anilist.Title{English: &title}},
			[]nyaa.BookCandidate{oneShot}, map[int]bool{1: true}, nil,
			func(int) ([]nyaa.TorrentFile, error) {
				return []nyaa.TorrentFile{{Name: file, SizeBytes: 60 << 20}}, nil
			})
		if len(picks) != 1 || len(picks[0].volumes) != 1 {
			t.Errorf("a one-shot in %s: picks %+v, want it as volume 1", file, picks)
		}
	}
	want = map[int]bool{1: true}
	picks = pickBookReleases(files.DefaultConfig(), finishedManga(10), []nyaa.BookCandidate{bookCand(23, "Drops of God v01 (Digital)", 60<<20, 50)}, want, nil,
		func(int) ([]nyaa.TorrentFile, error) {
			return []nyaa.TorrentFile{{Name: "Drops of God v01 c001.cbz", SizeBytes: 30 << 20}, {Name: "Drops of God v01 c002.cbz", SizeBytes: 30 << 20}}, nil
		})
	if len(picks) != 1 || len(picks[0].taken) != 2 || len(picks[0].volumes) != 1 {
		t.Errorf("a volume in chapter files: picks %+v, want it whole", picks)
	}
}

// A side volume's chapter in a record is no side volume, as on disk (decisions/241).
func TestAddRecordSideVolumes_AChapterIsNoSideVolume(t *testing.T) {
	side := map[float64]bool{}
	addRecordSideVolumes(side, files.BookDownload{Hash: "cc", Files: []string{"Drops of God v10.5 c090.cbz"}})
	if len(side) != 0 {
		t.Errorf("side = %v, want none", side)
	}
}

// heldVolumes: chapter files are the volume when the release is the volume cut into chapters, not
// when the release is chapters by its name or that one file.
func TestHeldVolumes(t *testing.T) {
	list := func(names ...string) []nyaa.BookFile {
		in := make([]nyaa.TorrentFile, len(names))
		for i, n := range names {
			in[i] = nyaa.TorrentFile{Name: n, SizeBytes: 10 << 20}
		}
		out, _ := nyaa.BookFiles(in, nil)
		return out
	}
	one, two := "Drops of God v01 c001.cbz", "Drops of God v01 c002.cbz"
	for _, tc := range []struct {
		name  string
		files []nyaa.BookFile
		want  int
	}{
		{"Drops of God v01 (Digital)", list(one, two), 1},
		// A series all in chapters: its last volume may be unfinished.
		{"Drops of God (Digital)", list(one, two), 0},
		{"Drops of God (Digital)", list(one, two, "Drops of God v02 c009.cbz", "Drops of God v02 c010.cbz", "Drops of God v03 c017.cbz", "Drops of God v03 c018.cbz"), 1},
		{"Drops of God (Digital)", list(one), 0},
		{"Drops of God Ch.1-2 (Digital)", list(one, two), 0},
		{"Drops of God Vol.01 Ch.001", list(one), 0},
		{"Drops of God (Digital)", list("Drops of God v01.cbz"), 1},
		// Chapters past the pack's volumes aren't the volume they come from.
		{"Drops of God v01-03 + 015-018", list("Drops of God c015 (v04).cbz", "Drops of God c016 (v04).cbz"), 0},
		// A new chapter beside the whole volumes, or alone of its volume, is only that.
		{"Drops of God (Digital)", list("Drops of God v01.cbz", "Drops of God v02.cbz", "Drops of God c015 (v04).cbz", "Drops of God c016 (v04).cbz"), 1},
		{"Drops of God v01-04 (Digital)", list("Drops of God v01.cbz", "Drops of God v02.cbz", "Drops of God c015 (v04).cbz"), 1},
		{"Drops of God v01 (Digital)", list("Drops of God c001 (v01).cbz", "Drops of God c003 (v01) [v2].cbz"), 1},
		// A bare number may be the chapters'.
		{"Drops of God 001-002 (Digital)", list(one, two), 0},
	} {
		got := heldVolumes(nyaa.ParseBookRelease(tc.name), tc.files, nil, false)
		if len(got) != tc.want || (len(got) > 0 && got[len(got)-1].To > 2) {
			t.Errorf("%s with %d files: volumes %v, want %d range, none past 2", tc.name, len(tc.files), got, tc.want)
		}
	}
	v01 := nyaa.ParseBookRelease("Drops of God v01 (Digital)")
	if got := heldVolumes(v01, list(one, two), list("Drops of God v01 c003.cbz"), false); len(got) != 0 {
		t.Errorf("a chapter of the volume left out: volumes %v, want none", got)
	}
	if got := heldVolumes(nyaa.ParseBookRelease("Goodbye, Eri (Digital)"), list("Goodbye, Eri v01 c001.cbz"), nil, true); len(got) != 1 {
		t.Errorf("a one-shot's only chapter: volumes %v, want volume 1", got)
	}
}
