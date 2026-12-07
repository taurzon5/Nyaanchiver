package daemon

import (
	"errors"
	"fmt"
	"slices"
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
	picks := pickBookReleases(cfg, media, cands, want, func(id int) ([]nyaa.TorrentFile, error) { return lists[id], nil })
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
	picks := pickBookReleases(cfg, novel, cands, want, func(id int) ([]nyaa.TorrentFile, error) { return lists[id], nil })
	if len(picks) != 1 || picks[0].cand.NyaaID != 24 || !slices.Equal(picks[0].covers, []int{1}) {
		t.Fatalf("picks = %+v, want only the bare-numbered EPUB as volume 1", picks)
	}
	if !want[2] {
		t.Error("volume 2 came from a release with too few seeders")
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
