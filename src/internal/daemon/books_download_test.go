package daemon

import (
	"context"
	"errors"
	"io"
	"net/http"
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

const bookMagnet = "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// withBookStores opens both books tables in a temp folder for the test.
func withBookStores(t *testing.T) *files.BookDownloadStore {
	t.Helper()
	dir := t.TempDir()
	SetBookStore(files.NewBookStore(filepath.Join(dir, files.BookTitlesFileName)))
	downloads := files.NewBookDownloadStore(filepath.Join(dir, files.BookDownloadsFileName))
	SetBookDownloadStore(downloads)
	t.Cleanup(func() { SetBookStore(nil); SetBookDownloadStore(nil) })
	return downloads
}

// fakeOnePieceManga answers every AniList books read with the manga One Piece, id 30013.
func fakeOnePieceManga(t *testing.T) {
	t.Helper()
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		payload := `{"data":{"Page":{"media":[{"id":30013,"status":"RELEASING","format":"MANGA","title":{"english":"One Piece"},"synonyms":[]}]}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	t.Cleanup(restore)
}

func booksConfig(t *testing.T) (*files.Config, string) {
	t.Helper()
	cfg := directConfig(t.TempDir())
	books := t.TempDir()
	cfg.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: books, Kind: files.RootKindBooks}}
	return cfg, books
}

// A release picked by hand goes to the books folder in the Komga layout, its cover unticked; the
// title becomes followed; the record is written, and a second add of the same release is refused
// (decisions/231).
func TestDownloadBook_KomgaLayout(t *testing.T) {
	downloads := withBookStores(t)
	fakeOnePieceManga(t)
	cacheFileList(t, 555, []nyaa.TorrentFile{
		{Name: "One Piece v01-02/One Piece v01 (Digital).cbz", SizeBytes: 150 << 20},
		{Name: "One Piece v01-02/One Piece v02 (Digital).cbz", SizeBytes: 150 << 20},
		{Name: "One Piece v01-02/cover.jpg", SizeBytes: 1 << 20},
	})
	cfg, books := booksConfig(t)
	// Books off: a release picked by hand downloads all the same (decisions/240).
	cfg.BooksEnabled = false
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = cfg.CompletedAnimePath

	req := BookDownloadRequest{NyaaID: 555, Magnet: bookMagnet, Name: "One Piece v01-02 (Digital)", SizeBytes: 301 << 20}
	rec, err := DownloadBook(cfg, backend, 30013, req)
	if err != nil {
		t.Fatalf("DownloadBook: %v", err)
	}
	if rec.Kind != nyaa.BookFileManga || len(rec.Files) != 2 || len(rec.Volumes) != 1 || rec.Volumes[0] != (nyaa.NumberRange{From: 1, To: 2}) {
		t.Fatalf("record = %+v", rec)
	}
	p, ok := backend.Placement(rec.Hash)
	if !ok || p.Kind != torrents.PlacementBook || p.RootPath != books || p.SeriesDir != filepath.Join(books, "Manga", "One Piece") {
		t.Fatalf("placement = %+v", p.PlacementRequest)
	}
	if len(p.Skip) != 1 || p.Skip[0] != "One Piece v01-02/cover.jpg" {
		t.Errorf("skip = %v, want the cover only", p.Skip)
	}
	if ids, _ := FollowedBookIDs(); !ids[30013] {
		t.Error("the title wasn't followed")
	}
	if calls := backend.PrioritizeCalls(); len(calls) != 1 || calls[0] != rec.Hash {
		t.Errorf("prioritized %v, want the hand-picked release", calls)
	}
	if all, _ := downloads.All(); all[rec.Hash].MediaID != 30013 {
		t.Errorf("record not saved: %+v", all)
	}
	if _, err := DownloadBook(cfg, backend, 30013, req); !errors.Is(err, ErrBookTaken) {
		t.Errorf("second add = %v, want ErrBookTaken", err)
	}

	// The next release of the title joins its folder, wherever that is (the pin).
	cacheFileList(t, 556, []nyaa.TorrentFile{{Name: "One Piece v03 (Digital).cbz", SizeBytes: 150 << 20}})
	next := BookDownloadRequest{NyaaID: 556, Magnet: "magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "One Piece v03 (Digital)", SizeBytes: 150 << 20}
	rec2, err := DownloadBook(cfg, backend, 30013, next)
	if err != nil {
		t.Fatalf("next release: %v", err)
	}
	if p2, _ := backend.Placement(rec2.Hash); p2.SeriesDir != p.SeriesDir {
		t.Errorf("the next release went to %q, not the series' %q", p2.SeriesDir, p.SeriesDir)
	}
}

// Without a books folder, nothing is added: anime folders never take books (decisions/228).
func TestDownloadBook_NeedsABooksFolder(t *testing.T) {
	withBookStores(t)
	fakeOnePieceManga(t)
	cfg := directConfig(t.TempDir())
	backend := torrents.NewFakeBackend()
	if _, err := DownloadBook(cfg, backend, 30013, BookDownloadRequest{NyaaID: 1, Magnet: bookMagnet}); !errors.Is(err, ErrNoBooksFolder) {
		t.Fatalf("err = %v, want ErrNoBooksFolder", err)
	}
	if len(backend.Placements()) != 0 {
		t.Error("a placement was registered")
	}
}

// A books folder that is set but not there (its drive away) is the same refusal, with a message that
// names the folder instead of asking for one to be added (decisions/284).
func TestDownloadBook_BooksFolderGoneSaysSo(t *testing.T) {
	withBookStores(t)
	fakeOnePieceManga(t)
	cacheFileList(t, 557, []nyaa.TorrentFile{{Name: "One Piece v04 (Digital).cbz", SizeBytes: 150 << 20}})
	cfg, books := booksConfig(t)
	if err := os.Remove(books); err != nil {
		t.Fatal(err)
	}
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = cfg.CompletedAnimePath
	_, err := DownloadBook(cfg, backend, 30013, BookDownloadRequest{NyaaID: 557, Magnet: bookMagnet, Name: "One Piece v04 (Digital)", SizeBytes: 150 << 20})
	if !errors.Is(err, ErrNoBooksFolder) {
		t.Fatalf("err = %v, want ErrNoBooksFolder", err)
	}
	if msg := err.Error(); !strings.Contains(msg, books) || strings.Contains(msg, "add one") {
		t.Errorf("message = %q, want the missing folder named, not a folder asked for", msg)
	}
	if _, statErr := os.Stat(books); !os.IsNotExist(statErr) {
		t.Error("the missing books folder was created")
	}
}

// The hooks: the orphan sweep keeps a recorded book torrent's files once it left qBittorrent, and
// sweeps one nothing records; organize under disable_seeding releases it with its files kept; a
// removal from Downloads forgets its record.
func TestBookDownload_Hooks(t *testing.T) {
	downloads := withBookStores(t)
	backend := torrents.NewFakeBackend()
	lib := t.TempDir()
	backend.LibraryRoot = lib
	for _, h := range []string{"book1", "stray"} {
		if err := backend.SetPlacement(torrents.PlacementRequest{Hash: h, SeriesDir: filepath.Join("Manga", h), Kind: torrents.PlacementBook}); err != nil {
			t.Fatal(err)
		}
	}
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all["book1"] = files.BookDownload{Hash: "book1", MediaID: 30013, Name: "One Piece"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pruneOrphanPlacements(backend, nil, time.Now().Add(24*time.Hour))
	if _, ok := backend.Placement("book1"); !ok {
		t.Error("the orphan sweep took a recorded book torrent")
	}
	if _, ok := backend.Placement("stray"); ok {
		t.Error("an unrecorded placement survived the sweep (the test proves nothing)")
	}

	backend.AddCompleted("book1", lib)
	cfg := directConfig(lib)
	cfg.DisableSeeding = true
	rec, _ := bookDownloadByHash("book1")
	if !organizeBook("book1", backend, cfg, rec) {
		t.Fatal("organize failed")
	}
	if _, in := backend.Get("book1"); in {
		t.Error("disable_seeding: the book torrent is still in qBittorrent")
	}
	if rec, _ := bookDownloadByHash("book1"); !rec.Released {
		t.Error("the released book torrent wasn't marked")
	}

	// Marked released, but the removal never happened (a crash in between): the next organize
	// removes it all the same (decisions/119).
	backend.AddCompleted("book1", lib)
	rec, _ = bookDownloadByHash("book1")
	if !organizeBook("book1", backend, cfg, rec) {
		t.Fatal("second organize failed")
	}
	if _, in := backend.Get("book1"); in {
		t.Error("a released book torrent back in qBittorrent stayed there")
	}

	backend.AddCompleted("book1", lib)
	if err := RemoveTorrentWithEpisodes(&mockFileManagerForEpisodes{}, backend, nil, "book1", RemoveTorrentOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := bookDownloadByHash("book1"); ok {
		t.Error("a removed book torrent kept its record")
	}
}

// With books off and books_hand_downloads off too, nothing of books downloads: neither a release
// picked by hand nor a title's search now (decisions/240). With books on the switch changes nothing.
func TestBooksOff_HandDownloadsOffRefusesEveryDownload(t *testing.T) {
	withBookStores(t)
	cfg, _ := booksConfig(t)
	cfg.BooksEnabled = false
	cfg.BooksHandDownloads = false
	backend := torrents.NewFakeBackend()
	req := BookDownloadRequest{NyaaID: 555, Magnet: bookMagnet, Name: "One Piece v01-02 (Digital)", SizeBytes: 301 << 20}
	if _, err := DownloadBook(cfg, backend, 30013, req); !errors.Is(err, ErrBooksOff) {
		t.Errorf("hand download: %v, want ErrBooksOff", err)
	}
	if _, err := GetBookNow(context.Background(), cfg, backend, 30013); !errors.Is(err, ErrBooksOff) {
		t.Errorf("search now: %v, want ErrBooksOff", err)
	}
	if got := backend.List(); len(got) != 0 {
		t.Errorf("torrents added: %v", got)
	}
	cfg.BooksEnabled = true
	if _, err := DownloadBook(cfg, backend, 30013, req); errors.Is(err, ErrBooksOff) {
		t.Error("books on still refused as off")
	}
}

// A books folder can hold one kind and put its series straight in it: manga go to the manga folder,
// flat; light novels to the novels folder, in Light Novels/; a title's next release joins its flat
// folder; with no folder for a kind, the add says which kind (decisions/295).
func TestDownloadBook_KindFoldersAndLayout(t *testing.T) {
	withBookStores(t)
	fakeOnePieceManga(t)
	cfg := directConfig(t.TempDir())
	manga, novels := t.TempDir(), t.TempDir()
	cfg.DownloadRoots = []files.DownloadRoot{
		{Name: "manga", Path: manga, Kind: files.RootKindBooks, BookKinds: []string{nyaa.BookFileManga}, Layout: files.RootLayoutFlat},
		{Name: "novels", Path: novels, Kind: files.RootKindBooks, BookKinds: []string{nyaa.BookFileLightNovel}},
	}
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = cfg.CompletedAnimePath

	cacheFileList(t, 601, []nyaa.TorrentFile{{Name: "One Piece v01 (Digital).cbz", SizeBytes: 150 << 20}})
	rec, err := DownloadBook(cfg, backend, 30013, BookDownloadRequest{NyaaID: 601, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("1", 40), Name: "One Piece v01 (Digital)", SizeBytes: 150 << 20})
	if err != nil {
		t.Fatalf("manga: %v", err)
	}
	p, _ := backend.Placement(rec.Hash)
	if p.RootPath != manga || p.SeriesDir != filepath.Join(manga, "One Piece") {
		t.Errorf("manga went to %q in %q, want %q flat", p.SeriesDir, p.RootPath, filepath.Join(manga, "One Piece"))
	}
	cacheFileList(t, 602, []nyaa.TorrentFile{{Name: "One Piece v02 (Digital).cbz", SizeBytes: 150 << 20}})
	rec2, err := DownloadBook(cfg, backend, 30013, BookDownloadRequest{NyaaID: 602, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("2", 40), Name: "One Piece v02 (Digital)", SizeBytes: 150 << 20})
	if err != nil {
		t.Fatalf("next manga: %v", err)
	}
	if p2, _ := backend.Placement(rec2.Hash); p2.SeriesDir != p.SeriesDir {
		t.Errorf("the next release went to %q, not the series' flat %q", p2.SeriesDir, p.SeriesDir)
	}
	cacheFileList(t, 603, []nyaa.TorrentFile{{Name: "One Piece Novel v01.epub", SizeBytes: 5 << 20}})
	rec3, err := DownloadBook(cfg, backend, 30013, BookDownloadRequest{NyaaID: 603, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("3", 40), Name: "One Piece Novel v01", SizeBytes: 5 << 20})
	if err != nil {
		t.Fatalf("novel: %v", err)
	}
	if p3, _ := backend.Placement(rec3.Hash); p3.RootPath != novels || p3.SeriesDir != filepath.Join(novels, "Light Novels", "One Piece") {
		t.Errorf("the novel went to %q in %q", p3.SeriesDir, p3.RootPath)
	}

	cfg.DownloadRoots = cfg.DownloadRoots[:1]
	cacheFileList(t, 604, []nyaa.TorrentFile{{Name: "One Piece Novel v02.epub", SizeBytes: 5 << 20}})
	_, err = DownloadBook(cfg, backend, 30013, BookDownloadRequest{NyaaID: 604, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("4", 40), Name: "One Piece Novel v02", SizeBytes: 5 << 20})
	if !errors.Is(err, ErrNoBooksFolder) || !strings.Contains(err.Error(), "light novels") {
		t.Errorf("a novel with a manga folder only = %v, want ErrNoBooksFolder naming light novels", err)
	}
	// Get now is a hand action too: with no folder for the manga, it says so instead of adding
	// nothing in silence.
	cfg.DownloadRoots = []files.DownloadRoot{{Name: "novels", Path: novels, Kind: files.RootKindBooks, BookKinds: []string{nyaa.BookFileLightNovel}}}
	if _, err := GetBookNow(context.Background(), cfg, backend, 30013); !errors.Is(err, ErrNoBooksFolder) || !strings.Contains(err.Error(), "takes manga") {
		t.Errorf("get now with a light-novel folder only = %v, want ErrNoBooksFolder naming manga", err)
	}
}

// A flat folder's series files count as owned, read from that folder.
func TestOwnedBookVolumes_FlatFolder(t *testing.T) {
	withBookStores(t)
	cfg := directConfig(t.TempDir())
	books := t.TempDir()
	cfg.DownloadRoots = []files.DownloadRoot{{Name: "manga", Path: books, Kind: files.RootKindBooks, BookKinds: []string{nyaa.BookFileManga}, Layout: files.RootLayoutFlat}}
	cfg.BookCountExisting = true
	dir := filepath.Join(books, "Drops of God")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Drops of God v01 (Digital).cbz"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	owned, _ := ownedBookVolumes(cfg, torrentsFake(t), finishedManga(10), nyaa.BookFileManga)
	if !owned[1] || len(owned) != 1 {
		t.Errorf("owned = %v, want volume 1 from the flat folder", owned)
	}
}

// Changing a books folder's layout or the kind it takes moves nothing, so a title's volumes still
// count where they were (decisions/295). Straight in a folder nothing tells the kind but the file: a
// same-named title of the other kind doesn't count as this one's volumes.
func TestOwnedBookVolumes_AfterTheFolderChanged(t *testing.T) {
	withBookStores(t)
	manga, novel := nyaa.BookFileManga, nyaa.BookFileLightNovel
	title := "Drops of God"
	ten := 10
	media := map[string]anilist.BookMedia{
		manga: {Id: 1, Format: anilist.MediaFormatManga, Title: anilist.Title{English: &title}, Volumes: &ten},
		novel: {Id: 2, Format: anilist.MediaFormatNovel, Title: anilist.Title{English: &title}, Volumes: &ten},
	}
	const mangaSize, novelSize = 150 << 20, 5 << 20
	for _, tc := range []struct {
		name   string
		root   files.DownloadRoot
		dir    string
		file   string
		size   int64
		kind   string
		counts bool
	}{
		{"subfolders made flat", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Manga/Drops of God", "Drops of God v01.cbz", mangaSize, manga, true},
		{"flat made subfolders", files.DownloadRoot{},
			"Drops of God", "Drops of God v01.cbz", mangaSize, manga, true},
		{"flat made subfolders, a bare number", files.DownloadRoot{},
			"Drops of God", "Drops of God 01.cbz", mangaSize, manga, true},
		{"takes novels only now, subfolders", files.DownloadRoot{BookKinds: []string{novel}},
			"Manga/Drops of God", "Drops of God v01.cbz", mangaSize, manga, true},
		{"takes novels only now, flat", files.DownloadRoot{BookKinds: []string{novel}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.cbz", mangaSize, manga, true},
		{"the manga left in a flat folder is no novel", files.DownloadRoot{BookKinds: []string{novel}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.cbz", mangaSize, novel, false},
		{"the novel left in a flat folder is no manga", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.epub", novelSize, manga, false},
		{"a manga in epub is one", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.epub", mangaSize, manga, true},
		{"a small manga volume is no novel either", files.DownloadRoot{},
			"Drops of God", "Drops of God v01.cbz", 40 << 20, novel, false},
		{"nor is a manga in PDF", files.DownloadRoot{},
			"Drops of God", "Drops of God v01.pdf", mangaSize, novel, false},
		{"nor its cover", files.DownloadRoot{},
			"Drops of God", "Drops of God v01.jpg", 1 << 20, novel, false},
		{"an illustrated novel in the novels folder", files.DownloadRoot{BookKinds: []string{novel}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.epub", 90 << 20, novel, true},
		{"a mid-size novel is no manga", files.DownloadRoot{BookKinds: []string{novel}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.epub", 40 << 20, manga, false},
		{"nor is a large one", files.DownloadRoot{BookKinds: []string{novel}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.epub", 90 << 20, manga, false},
		{"a mid-size manga in PDF is no novel", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.pdf", 40 << 20, novel, false},
		{"the novel left in a manga folder still counts", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01.epub", novelSize, novel, true},
		{"a novel straight in the folder", files.DownloadRoot{},
			"Drops of God", "Drops of God v01.epub", novelSize, novel, true},
		{"a pack goes by the size of each volume", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God v01-03.epub", 3 * 10 << 20, novel, true},
		{"a pack of small bare-numbered files is no manga", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God 01-03.epub", 3 * 10 << 20, manga, false},
		{"a manga chapter in PDF is no novel", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God Vol.01 Ch.003.pdf", 8 << 20, novel, false},
		{"nor is a bare-numbered one", files.DownloadRoot{BookKinds: []string{manga}, Layout: files.RootLayoutFlat},
			"Drops of God", "Drops of God 01.pdf", 8 << 20, novel, false},
		{"the other kind's subfolder", files.DownloadRoot{},
			"Manga/Drops of God", "Drops of God v01.cbz", mangaSize, novel, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := directConfig(t.TempDir())
			cfg.BookCountExisting = true
			tc.root.Name, tc.root.Path, tc.root.Kind = "books", t.TempDir(), files.RootKindBooks
			// The change is what matters, so another folder takes what this one no longer does.
			cfg.DownloadRoots = []files.DownloadRoot{tc.root, {Name: "other", Path: t.TempDir(), Kind: files.RootKindBooks}}
			dir := filepath.Join(tc.root.Path, filepath.FromSlash(tc.dir))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, tc.file)
			if err := os.WriteFile(path, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(path, tc.size); err != nil {
				t.Fatal(err)
			}
			owned, _ := ownedBookVolumes(cfg, torrentsFake(t), media[tc.kind], tc.kind)
			if owned[1] != tc.counts || (!tc.counts && len(owned) > 0) {
				t.Errorf("owned = %v, want volume 1 counted: %v", sortedKeys(owned), tc.counts)
			}
		})
	}
}

// One chapter picked by hand is recorded as that chapter, not as its whole volume, which would then
// never download.
func TestDownloadBook_AChapterIsNotItsVolume(t *testing.T) {
	withBookStores(t)
	fakeOnePieceManga(t)
	cfg, _ := booksConfig(t)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = cfg.CompletedAnimePath
	cacheFileList(t, 611, []nyaa.TorrentFile{{Name: "One Piece Vol.01 Ch.003.cbz", SizeBytes: 30 << 20}})
	rec, err := DownloadBook(cfg, backend, 30013, BookDownloadRequest{NyaaID: 611, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("5", 40), Name: "One Piece Vol.01 Ch.003", SizeBytes: 30 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Volumes) != 0 || len(rec.Chapters) != 1 {
		t.Errorf("recorded volumes %v, chapters %v; want chapter 3 only", rec.Volumes, rec.Chapters)
	}
}
