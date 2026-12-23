package daemon

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/kitsu"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// stubKitsuHits answers every Kitsu lookup with hits.
func stubKitsuHits(t *testing.T, hits ...kitsu.Manga) {
	t.Helper()
	search, byID := bookDetailsSearch, bookDetailsByID
	SetBookDetails(func(string) ([]kitsu.Manga, error) { return hits, nil }, func(id int) (*kitsu.Manga, error) {
		for i := range hits {
			if hits[i].ID == "62" && id == 62 {
				return &hits[i], nil
			}
		}
		return nil, nil
	})
	t.Cleanup(func() { SetBookDetails(search, byID) })
}

// noAniList fails the test on any AniList request.
func noAniList(t *testing.T) {
	t.Helper()
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		t.Error("AniList was asked")
		return nil, errors.New("no AniList here")
	})
	t.Cleanup(restore)
}

var akutsu = kitsu.Manga{ID: "62", Canonical: "Kaette Kudasai! Akutsu-san", English: "Please Go Home, Miss Akutsu!",
	Names: []string{"Kaette Kudasai! Akutsu-san", "Please Go Home, Miss Akutsu!", "帰ってください！ 阿久津さん", "Akutsu"}, Abbreviated: []string{"Akutsu"},
	Subtype: "manga", Volumes: 8, Status: "finished"}

// A title followed by its name is Kitsu's when it knows one of exactly that name, with the other names
// its releases go by but the abbreviations; the releases a scan took of it before are its own; and it
// can't be followed twice, by any of its names (decisions/296).
func TestFollowBookByName_Kitsu(t *testing.T) {
	downloads := withBookStores(t)
	noAniList(t)
	stubKitsuHits(t, akutsu)
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all["aa"] = files.BookDownload{Hash: "aa", Name: akutsu.Canonical, Kind: nyaa.BookFileManga, Released: true, Volumes: []nyaa.NumberRange{{From: 1, To: 3}}}
		all["bb"] = files.BookDownload{Hash: "bb", Name: akutsu.Canonical, Kind: nyaa.BookFileLightNovel, Released: true, Volumes: []nyaa.NumberRange{{From: 4, To: 5}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	v, err := FollowBookByName("please go home, miss akutsu", anilist.BookKindManga)
	if err != nil {
		t.Fatal(err)
	}
	if v.MediaID != files.KitsuBookIDBase+62 || v.Name != akutsu.Canonical || !v.ByHand || v.Volumes != 8 {
		t.Errorf("followed %+v, want Kitsu's title", v.BookTitle)
	}
	queries, names := bookTitles(*v.Media)
	if !slices.Equal(queries, []string{akutsu.Canonical, akutsu.English}) || slices.Contains(names, "Akutsu") || len(names) != 3 {
		t.Errorf("searched by %q, matched by %q; want both titles searched and no abbreviation", queries, names)
	}
	got, err := GetBook(torrentsFake(t), v.MediaID)
	if err != nil || len(got.OwnedVolumes) != 1 || got.OwnedVolumes[0].To != 3 {
		t.Errorf("owned %v (%v), want the 1-3 the scan took of the manga, not the novel's", got.OwnedVolumes, err)
	}
	for _, name := range []string{akutsu.Canonical, akutsu.English} {
		if _, err := FollowBookByName(name, anilist.BookKindManga); !errors.Is(err, ErrBookFollowed) {
			t.Errorf("following %q again = %v, want ErrBookFollowed", name, err)
		}
	}
	if _, err := FollowBook(files.KitsuBookIDBase + 62); !errors.Is(err, ErrBookFollowed) {
		t.Errorf("following it again by id = %v, want ErrBookFollowed", err)
	}
	if err := UnfollowBook(v.MediaID); err != nil {
		t.Fatal(err)
	}
	if v, err := FollowBook(files.KitsuBookIDBase + 62); err != nil || v.Name != akutsu.Canonical {
		t.Errorf("followed by its id: %+v, %v", v.BookTitle, err)
	}
}

// With no title on Kitsu, or Kitsu down, the name alone is followed: the same id every time, another
// for the other kind.
func TestFollowBookByName_NameAlone(t *testing.T) {
	withBookStores(t)
	noAniList(t)
	manga, err := FollowBookByName("Some Obscure Doujin", anilist.BookKindManga) // Kitsu refuses (TestMain)
	if err != nil || manga.MediaID < files.NamedBookIDBase {
		t.Fatalf("followed %+v, %v", manga.BookTitle, err)
	}
	stubKitsuHits(t, akutsu)
	novel, err := FollowBookByName("Some Obscure Doujin", anilist.BookKindLightNovel)
	if err != nil || novel.MediaID < files.NamedBookIDBase || novel.MediaID == manga.MediaID || novel.Media.Kind() != anilist.BookKindLightNovel {
		t.Fatalf("the novel: %+v, %v", novel.BookTitle, err)
	}
	if err := UnfollowBook(manga.MediaID); err != nil {
		t.Fatal(err)
	}
	if again, err := FollowBookByName("some obscure doujin!", anilist.BookKindManga); err != nil || again.MediaID != manga.MediaID {
		t.Errorf("followed again: %d (%v), want its id %d", again.MediaID, err, manga.MediaID)
	}
	for _, c := range [][2]string{{"  ", "manga"}, {"!?", "manga"}, {"Title", "comic"}, {"Title", ""}} {
		if _, err := FollowBookByName(c[0], c[1]); !errors.Is(err, ErrBookName) {
			t.Errorf("FollowBookByName(%q, %q) = %v, want ErrBookName", c[0], c[1], err)
		}
	}
}

// A title followed without AniList is matched in the daily sweep and queued for a search like any
// other, with the daily scan off and AniList never asked.
func TestFollowedWithoutAniList_SweepAndSearch(t *testing.T) {
	downloads := withBookStores(t)
	noAniList(t)
	stubKitsuHits(t, akutsu)
	cfg, books := booksConfig(t)
	cfg.BooksEnabled, cfg.BookSweepLiterature, cfg.BookDailyScan = true, true, false
	v, err := FollowBookByName(akutsu.English, anilist.BookKindManga)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sweeps := files.NewSweepStore(filepath.Join(dir, "sweeps"))
	queue := files.NewSearchQueueStore(filepath.Join(dir, files.SearchQueueFileName))
	sweepStore.Store(sweeps)
	searchQueueStore.Store(queue)
	t.Cleanup(func() { sweepStore.Store(nil); searchQueueStore.Store(nil) })
	now := time.Now()
	if err := sweeps.Save(files.SweepRun{ReadAt: now.Add(-time.Hour), Newest: map[string]int64{}, Rows: []nyaa.Row{
		scanRow(7, "Please Go Home, Miss Akutsu! v02 (2026) (Digital) (Ushi)", 150<<20), scanRow(8, "Somebody Else v01 (Digital)", 150<<20),
	}}, 7); err != nil {
		t.Fatal(err)
	}
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{7: volumeFiles("Please Go Home, Miss Akutsu!", 2, 2, 150<<20)}, &searches)

	states := followedBookStates()
	observeBooks(cfg, torrentsFake(t), states, now)
	st, err := queue.Load()
	if err != nil || len(st.Entries) != 1 || st.Entries[0].MediaID != v.MediaID || st.Entries[0].Reason != files.SearchReasonBook {
		t.Errorf("queue = %+v (%v), want its search", st.Entries, err)
	}
	backend := torrentsFake(t)
	matchSweptBooks(cfg, backend, states, now)
	all, _ := downloads.All()
	if len(all) != 1 {
		t.Fatalf("records = %+v, want the followed title's release only", all)
	}
	for hash, rec := range all {
		p, _ := backend.Placement(hash)
		if rec.MediaID != v.MediaID || rec.Origin != files.BookOriginAuto || p.SeriesDir != filepath.Join(books, "Manga", "Kaette Kudasai! Akutsu-san") {
			t.Errorf("record %+v in %q", rec, p.SeriesDir)
		}
	}
}

// The daily scan leaves a followed title's release alone even when AniList can't be read for it: by
// its record's name.
func TestDailyScan_LeavesFollowedTitlesAniListCannotRead(t *testing.T) {
	withBookStores(t)
	if _, err := bookStore.Load().Update(func(all map[int]files.BookTitle) error {
		all[500] = files.BookTitle{MediaID: 500, Name: "Harem Camp", Kind: anilist.BookKindManga, ByHand: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := scanConfig(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{1: volumeFiles("Harem Camp", 1, 1, 130<<20)}, &searches)
	scan, _ := judgeBookScan(cfg, torrentsFake(t), nil, []nyaa.Row{scanRow(1, "Harem Camp v01 (2026) (Digital) (Ushi)", 130<<20)})
	if v := verdicts(scan)[1]; v.Verdict != files.BookScanSkipped || v.Reason != followedScanReason {
		t.Errorf("verdict = %+v, want it left to the followed title", v)
	}
	// Read back, the release says which followed title it is, by id or by name.
	releases := []files.BookScanRelease{{Title: "harem camp", Kind: "manga"}, {MediaID: 500, Title: "x"}, {Title: "Harem Camp", Kind: "light_novel"}}
	followedReleases(releases)
	if releases[0].FollowedID != 500 || releases[1].FollowedID != 500 || releases[2].FollowedID != 0 {
		t.Errorf("followed ids: %+v", releases)
	}
}

// A title followed without AniList that comes up on a reading list too is one title: its volumes are
// downloaded once, for the user's own follow.
func TestFollowedBookStates_OwnFollowOverAList(t *testing.T) {
	withBookStores(t)
	noAniList(t)
	stubKitsuHits(t, akutsu)
	v, err := FollowBookByName(akutsu.Canonical, anilist.BookKindManga)
	if err != nil {
		t.Fatal(err)
	}
	english := akutsu.English
	lastBookCheck.Store(&bookCheckResult{At: time.Now(), Titles: map[int]listedBook{
		900: {Media: anilist.BookMedia{Id: 900, Format: anilist.MediaFormatManga, Title: anilist.Title{English: &english}, Synonyms: []string{"Only The List Says"}}, Lists: []ReadingSource{{Account: "anilist:me", ProgressVolumes: 2}}},
		901: {Media: anilist.BookMedia{Id: 901, Format: anilist.MediaFormatNovel, Title: anilist.Title{English: &english}}},
	}})
	t.Cleanup(func() { lastBookCheck.Store(nil) })
	var ids []int
	for _, s := range followedBookStates() {
		ids = append(ids, s.media.Id)
		if s.media.Id == v.MediaID {
			_, names := bookTitles(s.media)
			if !slices.Contains(names, "Only The List Says") || len(s.lists) != 1 || !slices.Equal(s.twins, []int{900}) {
				t.Errorf("the own follow: names %q, lists %v, twins %v; want the list's too", names, s.lists, s.twins)
			}
		}
	}
	if s, ok := bookStateOf(900); !ok || s.media.Id != v.MediaID {
		t.Error("the list's id isn't searched as the own follow")
	}
	if left := unreadBookStates(followedBookStates()); len(left) != 0 {
		t.Errorf("the scan still sees the twin: %+v", left)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []int{901, v.MediaID}) {
		t.Errorf("followed states %v, want the own follow and the light novel", ids)
	}
}

// The search shows AniList's titles, then Kitsu's that aren't among them, each marked when followed;
// one site down leaves the other's.
func TestSearchBookTitles(t *testing.T) {
	withBookStores(t)
	fakeBookByID(t, 77, akutsu.English)
	other := kitsu.Manga{ID: "63", Canonical: "Only On Kitsu", Names: []string{"Only On Kitsu"}, Subtype: "novel"}
	stubKitsuHits(t, akutsu, other)
	if _, err := FollowBookByName("Only On Kitsu", anilist.BookKindLightNovel); err != nil {
		t.Fatal(err)
	}
	found, err := SearchBookTitles("akutsu both sites")
	if err != nil || len(found) != 2 {
		t.Fatalf("found %+v, %v", found, err)
	}
	if found[0].Source != BookSourceAniList || found[0].Media.Id != 77 || found[0].Followed != 0 {
		t.Errorf("first = %+v, want AniList's", found[0])
	}
	if found[1].Source != BookSourceKitsu || found[1].Media.Id != files.KitsuBookIDBase+63 || found[1].Followed != files.KitsuBookIDBase+63 {
		t.Errorf("second = %+v, want Kitsu's, followed", found[1])
	}
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) { return nil, errors.New("down") })
	defer restore()
	if found, err := SearchBookTitles("akutsu anilist down"); err != nil || len(found) != 2 || found[0].Source != BookSourceKitsu {
		t.Errorf("AniList down: %+v, %v; want Kitsu's two", found, err)
	}
	SetBookDetails(func(string) ([]kitsu.Manga, error) { return nil, errors.New("down") }, bookDetailsByID)
	if _, err := SearchBookTitles("akutsu both down"); err == nil {
		t.Error("both down: no error")
	}
}

// ownState follows a title by name and returns its state.
func ownState(t *testing.T, name string) bookTitleState {
	t.Helper()
	v, err := FollowBookByName(name, anilist.BookKindManga)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := bookStateOf(v.MediaID)
	if !ok {
		t.Fatalf("%s: no state", name)
	}
	return s
}

// What the daily scan leaves to a followed title, the title takes itself: a one-shot with no number, a
// series named without its volumes, bare numbers its files mark. Its release of one chapter it doesn't.
func TestFollowedTitle_TakesWhatItsFilesNumber(t *testing.T) {
	downloads := withBookStores(t)
	noAniList(t)
	stubKitsu := func(m kitsu.Manga) { stubKitsuHits(t, m) }
	cfg, _ := booksConfig(t)
	cfg.BookSweepLiterature = true
	lists := map[int][]nyaa.TorrentFile{
		1: {{Name: "Goodbye, Eri.cbz", SizeBytes: 150 << 20}},
		2: volumeFiles("BLAME!", 1, 6, 150<<20),
		3: volumeFiles("Apothecary", 1, 3, 150<<20),
		4: {{Name: "Lone Title Vol.01 Ch.003.cbz", SizeBytes: 30 << 20}},
	}
	searches := 0
	stubBookScan(t, nil, lists, &searches)
	rows := []nyaa.Row{
		scanRow(1, "Goodbye, Eri (2023) (Digital) (danke-Empire)", 150<<20),
		scanRow(2, "BLAME! Master Edition (Digital)", 900<<20),
		scanRow(3, "Apothecary 01-03 (Digital)", 450<<20),
		scanRow(4, "Lone Title (Digital)", 30<<20),
	}
	stubKitsu(kitsu.Manga{ID: "62", Canonical: "Goodbye, Eri", Names: []string{"Goodbye, Eri"}, Subtype: "oneshot"})
	states := []bookTitleState{ownState(t, "Goodbye, Eri")}
	stubKitsu(kitsu.Manga{})
	states = append(states, ownState(t, "BLAME!"), ownState(t, "Apothecary"), ownState(t, "Lone Title"))
	sweeps := files.NewSweepStore(t.TempDir())
	sweepStore.Store(sweeps)
	t.Cleanup(func() { sweepStore.Store(nil) })
	now := time.Now()
	if err := sweeps.Save(files.SweepRun{ReadAt: now.Add(-time.Hour), Newest: map[string]int64{}, Rows: rows}, 7); err != nil {
		t.Fatal(err)
	}
	matchSweptBooks(cfg, torrentsFake(t), states, now)
	got := map[int]string{}
	all, _ := downloads.All()
	for _, rec := range all {
		got[rec.NyaaID] = fmt.Sprint(rec.Volumes)
	}
	want := map[int]string{1: "[1]", 2: "[1-6]", 3: "[1-3]"}
	if !maps.Equal(got, want) {
		t.Errorf("taken %v, want %v", got, want)
	}
}

// Kitsu's count can be one part's: a followed title that owns them all is still searched (decisions/294).
func TestObserveBooks_KitsuCountIsNoEnd(t *testing.T) {
	downloads := withBookStores(t)
	noAniList(t)
	stubKitsuHits(t, akutsu)
	s := ownState(t, akutsu.Canonical)
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all["aa"] = files.BookDownload{Hash: "aa", MediaID: s.media.Id, Name: akutsu.Canonical, Kind: nyaa.BookFileManga, Released: true, Volumes: []nyaa.NumberRange{{From: 1, To: 8}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	queue := files.NewSearchQueueStore(filepath.Join(t.TempDir(), files.SearchQueueFileName))
	searchQueueStore.Store(queue)
	t.Cleanup(func() { searchQueueStore.Store(nil) })
	cfg, _ := booksConfig(t)
	observeBooks(cfg, torrentsFake(t), []bookTitleState{s}, time.Now())
	if st, err := queue.Load(); err != nil || len(st.Entries) != 1 {
		t.Errorf("queue = %+v (%v), want its search kept", st.Entries, err)
	}
}

// Following a title gives it what was downloaded of it before under another id, by any of its names,
// and its next volume joins that folder; what another followed title has stays there.
func TestFollowBook_AdoptsEarlierDownloads(t *testing.T) {
	withBookStores(t)
	noAniList(t)
	cfg, books := booksConfig(t)
	backend := torrentsFake(t)
	bookFileList = func(int) ([]nyaa.TorrentFile, error) { return nil, errors.New("not read") }
	t.Cleanup(func() { bookFileList = nyaa.TorrentFileList })
	add := func(hash string, id int, name string) {
		t.Helper()
		rec := files.BookDownload{MediaID: id, Name: name, Kind: nyaa.BookFileManga, Release: name, Volumes: []nyaa.NumberRange{{From: 1, To: 2}}, Origin: files.BookOriginAuto}
		if err := addBook(cfg, backend, rec, "magnet:?xt=urn:btih:"+hash, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	add(strings.Repeat("a", 40), 900, akutsu.English) // from a reading list no longer read
	add(strings.Repeat("b", 40), 0, "Somebody Else")
	stubKitsuHits(t, akutsu)
	s := ownState(t, akutsu.Canonical)
	got, err := GetBook(backend, s.media.Id)
	if err != nil || len(got.Downloads) != 1 || len(got.OwnedVolumes) != 1 {
		t.Fatalf("downloads %+v (%v), want the list's", got.Downloads, err)
	}
	_, dir, ok := bookPlacementOf(backend, s.media.Id, s.media.Name(), nyaa.BookFileManga)
	if !ok || dir != filepath.Join("Manga", "Please Go Home, Miss Akutsu!") {
		t.Errorf("its folder %q (%v), want the one it has", dir, ok)
	}
	_ = books
}

// A hand-added AniList title is known by all of AniList's names, not only the one saved.
func TestFollowBookByName_RefusesAnAniListTitlesOtherName(t *testing.T) {
	withBookStores(t)
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		payload := `{"data":{"Page":{"media":[{"id":4242,"status":"RELEASING","format":"MANGA","title":{"english":"English Name","romaji":"Romaji Na"},"synonyms":[]}]}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	t.Cleanup(restore)
	if _, err := FollowBook(4242); err != nil {
		t.Fatal(err)
	}
	if _, err := FollowBookByName("Romaji Na", anilist.BookKindManga); !errors.Is(err, ErrBookFollowed) {
		t.Errorf("followed by its other name = %v, want ErrBookFollowed", err)
	}
	if all, _ := bookStore.Load().All(); !slices.Contains(all[4242].Names, "Romaji Na") {
		t.Errorf("saved names %q, want its romaji too, for when AniList can't be read", all[4242].Names)
	}
}

// The daily scan files a release under a followed title when only Kitsu shows whose it is, or when the
// sweep's own matching is off: nothing else would take it. Its auto-download off is kept to.
func TestDailyScan_FilesWhatTheTitleWouldMiss(t *testing.T) {
	downloads := withBookStores(t)
	noAniList(t)
	short4 := akutsu
	short4.Names, short4.Abbreviated = append(slices.Clone(akutsu.Names), "KKAS"), []string{"KKAS"}
	stubKitsuHits(t, short4)
	s := ownState(t, akutsu.Canonical)
	cfg, _ := scanConfig(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{1: volumeFiles("KKAS", 1, 1, 150<<20), 3: volumeFiles("KKAS", 3, 3, 150<<20), 2: volumeFiles(akutsu.English, 2, 2, 150<<20)}, &searches)
	short := scanRow(1, "KKAS v01 (Digital) (Ushi)", 150<<20)
	named := scanRow(2, akutsu.English+" v02 (Digital) (Ushi)", 150<<20)

	off := s
	no := false
	off.title.AutoDownload = &no
	scan, _ := judgeBookScan(cfg, torrentsFake(t), []bookTitleState{off}, []nyaa.Row{short})
	if v := verdicts(scan)[1]; v.Verdict != files.BookScanSkipped || !strings.Contains(v.Reason, "auto-download is off") {
		t.Errorf("auto-download off: %+v", v)
	}
	scan, _ = judgeBookScan(cfg, torrentsFake(t), []bookTitleState{s}, []nyaa.Row{scanRow(3, "KKAS v03 (Digital) (Ushi)", 150<<20), named})
	if v := verdicts(scan); v[3].Verdict != files.BookScanTaken || v[3].MediaID != s.media.Id || v[2].Reason != followedScanReason {
		t.Errorf("with the sweep's matching on: %+v", v)
	}
	cfg.BookSweepLiterature = false
	scan, _ = judgeBookScan(cfg, torrentsFake(t), []bookTitleState{s}, []nyaa.Row{short, named})
	for id, v := range verdicts(scan) {
		if v.Verdict != files.BookScanTaken || v.MediaID != s.media.Id {
			t.Errorf("release %d: %+v, want it taken for the followed title", id, v)
		}
	}
	if all, _ := downloads.All(); len(all) != 3 {
		t.Errorf("records = %d, want 3", len(all))
	}
}

// A title followed without AniList that a reading list has too is one title in every way in: a release
// picked by hand on the list's page is the own follow's; leaving the list changes nothing; and once the
// user stops following it, the list's title has its volumes.
func TestOwnFollow_AndItsReadingListTwin(t *testing.T) {
	downloads := withBookStores(t)
	fakeBookByID(t, 900, akutsu.English)
	stubKitsuHits(t, akutsu)
	cfg, _ := booksConfig(t)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = cfg.CompletedAnimePath
	s := ownState(t, akutsu.Canonical)
	english := akutsu.English
	listed := map[int]listedBook{900: {Media: anilist.BookMedia{Id: 900, Format: anilist.MediaFormatManga, Title: anilist.Title{English: &english}},
		Lists: []ReadingSource{{Account: "anilist:me", Status: "CURRENT"}}}}
	lastBookCheck.Store(&bookCheckResult{At: time.Now(), Titles: listed})
	t.Cleanup(func() { lastBookCheck.Store(nil) })

	pick := func(id, nyaaID int, vol int) files.BookDownload {
		t.Helper()
		name := fmt.Sprintf("%s v%02d (Digital)", akutsu.English, vol)
		cacheFileList(t, nyaaID, []nyaa.TorrentFile{{Name: name + ".cbz", SizeBytes: 150 << 20}})
		rec, err := DownloadBook(cfg, backend, id, BookDownloadRequest{NyaaID: nyaaID, Magnet: fmt.Sprintf("magnet:?xt=urn:btih:%040d", nyaaID), Name: name, SizeBytes: 150 << 20})
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	if rec := pick(900, 701, 1); rec.MediaID != s.media.Id {
		t.Errorf("picked on the list's page: recorded under %d, want the own follow %d", rec.MediaID, s.media.Id)
	}

	cfg.BookLeftList, cfg.AnilistUsernames, cfg.BookStatuses = files.BookLeftFollow, []string{"me"}, []string{"CURRENT"}
	leftBookTitles(cfg, backend, listed, map[int]listedBook{})
	if all, _ := bookStore.Load().All(); len(all) != 1 {
		t.Errorf("titles after it left the list: %+v, want the own follow alone", all)
	}

	if err := UnfollowBook(s.media.Id); err != nil {
		t.Fatal(err)
	}
	all, _ := downloads.All()
	for _, rec := range all {
		if rec.MediaID != 900 {
			t.Errorf("after unfollowing, %s is %d's, want the list's title", rec.Release, rec.MediaID)
		}
	}
	if owned, _ := ownedBookVolumes(cfg, backend, listed[900].Media, nyaa.BookFileManga); !owned[1] {
		t.Errorf("the list's title owns %v, want volume 1", sortedKeys(owned))
	}
}
