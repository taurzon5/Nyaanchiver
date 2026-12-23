package daemon

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// Book downloads (the books spec, build step 3, slice 4): a release picked from a title's Nyaa
// candidates goes to a books download folder in the Komga layout. A book torrent has no episode
// record, so it follows the creditless OP/ED pattern (decisions/211): its book_downloads record is
// written before the add, and organize, the orphan sweep, the failure path and the removal each read
// it (decisions/231).

// bookDownloadStore is the book_downloads table, set once at start. Unset (tests, debug): no book
// torrent is known and none can be added.
var bookDownloadStore atomic.Pointer[files.BookDownloadStore]

// SetBookDownloadStore is called once by the daemon's main.
func SetBookDownloadStore(s *files.BookDownloadStore) { bookDownloadStore.Store(s) }

var (
	ErrNoBooksFolder   = errors.New("no download folder takes books: add one of kind books to download_roots")
	ErrBookTaken       = errors.New("this release was already taken")
	ErrNotABookRelease = errors.New("this release holds no manga or light novel files")
	ErrBookNoCandidate = errors.New("this release is not among the title's recent candidates: list them again, or give its magnet")
	ErrNoBookDownloads = errors.New("book downloads are not available in this run")
	ErrBooksOff        = errors.New("books are off and so are hand downloads: turn books_enabled or books_hand_downloads on")
)

// booksFoldersGone is ErrNoBooksFolder when books folders are set but none is there (an unmounted
// drive): the same 409 NO_BOOKS_FOLDER, with a message that names the folders instead of asking for
// one to be added (decisions/284).
type booksFoldersGone []string

func (e booksFoldersGone) Error() string {
	return fmt.Sprintf("no books folder is there (is its drive mounted?): %s", strings.Join(e, ", "))
}

func (booksFoldersGone) Is(target error) bool { return target == ErrNoBooksFolder }

// noBooksFolder is the error of an add with no books folder to go to: none set, or none there.
func noBooksFolder(configs *files.Config) error {
	var paths []string
	for _, r := range configs.BookRoots() {
		paths = append(paths, r.Path)
	}
	if len(paths) == 0 {
		return ErrNoBooksFolder
	}
	return booksFoldersGone(paths)
}

// noBooksFolderFor is noBooksFolder for one kind of book: books folders that don't take it don't
// count (decisions/295).
func noBooksFolderFor(configs *files.Config, kind string) error {
	if len(configs.BookRoots()) > 0 && len(configs.BookRootsFor(kind)) == 0 {
		return fmt.Errorf("%w: no books folder takes %s", ErrNoBooksFolder, bookKindWords(kind))
	}
	var paths []string
	for _, r := range configs.BookRootsFor(kind) {
		paths = append(paths, r.Path)
	}
	if len(paths) == 0 {
		return ErrNoBooksFolder
	}
	return booksFoldersGone(paths)
}

// bookKindWords is a kind of book in words, for messages.
func bookKindWords(kind string) string {
	if kind == nyaa.BookFileLightNovel {
		return "light novels"
	}
	return "manga"
}

// handDownloadsAllowed says whether a book may download by hand: always with books on; with books
// off only while books_hand_downloads is on (decisions/240).
func handDownloadsAllowed(configs *files.Config) bool {
	return configs.BooksEnabled || configs.BooksHandDownloads
}

// loadBookDownloads is every book torrent's record; ok is false when the table can't be read.
func loadBookDownloads() (map[string]files.BookDownload, bool) {
	s := bookDownloadStore.Load()
	if s == nil {
		return map[string]files.BookDownload{}, true
	}
	all, err := s.All()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the book downloads")
		return nil, false
	}
	return all, true
}

// BookTorrents is the book_downloads records by torrent hash (lowercase): a torrent with one is a
// book's, which tells the Downloads page's two sections apart (decisions/295). Read once per list,
// not once per torrent. Nil when the table can't be read.
func BookTorrents() map[string]files.BookDownload {
	all, _ := loadBookDownloads()
	return all
}

// bookDownloadByHash is the book record of a torrent, if it is one.
func bookDownloadByHash(hash string) (files.BookDownload, bool) {
	all, ok := loadBookDownloads()
	if !ok {
		return files.BookDownload{}, false
	}
	rec, found := all[strings.ToLower(hash)]
	return rec, found
}

// bookReferencedHashes is every book torrent, for the orphan sweep: their files have no episode
// record and are not abandoned. False when the table can't be read: sweep nothing (decisions/231).
func bookReferencedHashes() (map[string]bool, bool) {
	all, ok := loadBookDownloads()
	if !ok {
		return nil, false
	}
	out := make(map[string]bool, len(all))
	for h := range all {
		out[h] = true
	}
	return out, true
}

// dropBookDownload forgets a book torrent's record: it failed, or was removed from Downloads.
func dropBookDownload(hash, why string) {
	s := bookDownloadStore.Load()
	if s == nil {
		return
	}
	var rec files.BookDownload
	found := false
	if err := s.Update(func(all map[string]files.BookDownload) error {
		rec, found = all[strings.ToLower(hash)]
		delete(all, strings.ToLower(hash))
		return nil
	}); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Failed to forget a book torrent")
		return
	}
	if found {
		logger.Logger.Info().Str("hash", hash).Str("title", rec.Name).Str("why", why).Msg("Book torrent forgotten")
	}
}

// bookKindFolder is the Komga library folder of a kind (the books spec, section 8): one per kind.
func bookKindFolder(kind string) string {
	if kind == nyaa.BookFileLightNovel {
		return "Light Novels"
	}
	return "Manga"
}

// bookSeriesDir is a title's folder in a books folder, relative to it: Manga/<Series> or Light
// Novels/<Series> (the Komga layout), or <Series> in a folder whose layout is flat (decisions/295).
// A slash becomes a dash first: SanitizeName drops it, which glued "Killing me/Killing you" and
// "Ranma 1/2" into one word (books only; the anime folders keep their names).
func bookSeriesDir(root files.DownloadRoot, kind, name string) string {
	name = files.SanitizeName(strings.ReplaceAll(strings.ReplaceAll(name, " / ", " - "), "/", "-"))
	if root.Layout == files.RootLayoutFlat {
		return name
	}
	return filepath.Join(bookKindFolder(kind), name)
}

// existingBookDir is a folder a title's files may be in already. In a kind's subfolder the folder
// says they are the title's kind; straight in a books folder (flat) they may be a same-named title's
// of the other kind, less likely when the folder takes only this one (onlyKind).
type existingBookDir struct {
	path     string
	flat     bool
	onlyKind bool
}

// existingBookDirs are where a title's files may be: in every books folder, its kind subfolder and
// straight in the folder, whatever the folder takes and however it lays its series out now, since
// changing either moves nothing on disk (decisions/295); and its placement's folder.
func existingBookDirs(configs *files.Config, backend torrents.TorrentBackend, mediaID int, name, kind string) []existingBookDir {
	var out []existingBookDir
	seen := map[string]bool{}
	add := func(root files.DownloadRoot, rel string) {
		d := existingBookDir{
			path:     filepath.Join(root.Path, rel),
			flat:     !strings.HasPrefix(rel, bookKindFolder(kind)+string(filepath.Separator)),
			onlyKind: len(root.BookKinds) == 1 && root.BookKinds[0] == kind,
		}
		if !seen[d.path] {
			seen[d.path] = true
			out = append(out, d)
		}
	}
	for _, r := range configs.BookRoots() {
		for _, layout := range []string{files.RootLayoutKindFolders, files.RootLayoutFlat} {
			r.Layout = layout
			add(r, bookSeriesDir(r, kind, name))
		}
	}
	if p, dir, ok := bookPlacementOf(backend, mediaID, name, kind); ok && p.RootPath != "" {
		add(files.DownloadRoot{Path: p.RootPath}, dir)
	}
	return out
}

// bookPlacementOf is a placement of the title's already (sameBookTitle), of the same kind: its series keeps that
// folder, in that download folder, as pinSeriesDir does for anime. Not pinSeriesDir: it keeps only the
// folder's base name, which would drop the Manga/ part. seriesDir is the placement's folder relative
// to its download folder (Placements may hand it resolved). The kind is its record's: a flat folder's
// series has no Manga/ or Light Novels/ part to tell (decisions/295); a placement with no record
// falls back to that part.
func bookPlacementOf(backend torrents.TorrentBackend, mediaID int, name, kind string) (p torrents.Placement, seriesDir string, ok bool) {
	if backend == nil {
		return torrents.Placement{}, "", false
	}
	records, _ := loadBookDownloads() // read once, not once per placement
	for _, p := range backend.Placements() {
		if p.Kind != torrents.PlacementBook {
			continue
		}
		// Its record says whose it is: a title followed later has it from then on (adoptBookDownloads),
		// while the placement keeps the id it was made with.
		id, title := p.SeriesID, p.SeriesName
		if rec, ok := records[strings.ToLower(p.Hash)]; ok {
			id, title = rec.MediaID, rec.Name
		}
		if !sameBookTitle(mediaID, name, id, title) {
			continue
		}
		rel := p.SeriesDir
		if filepath.IsAbs(rel) && p.RootPath != "" {
			if r, err := filepath.Rel(p.RootPath, rel); err == nil {
				rel = r
			}
		}
		if rec, ok := records[strings.ToLower(p.Hash)]; ok {
			if rec.Kind == kind {
				return p, rel, true
			}
			continue
		}
		if strings.HasPrefix(rel, bookKindFolder(kind)+string(filepath.Separator)) {
			return p, rel, true
		}
	}
	return torrents.Placement{}, "", false
}

// bookRootOrder is where a title's torrent may go, in the order tried: its own books folder, the one
// already holding its series, then the books folders in order. A folder that isn't there (an
// unmounted drive) is left out, as availableRoots does for anime.
func bookRootOrder(configs *files.Config, backend torrents.TorrentBackend, mediaID int, name, kind string, own *string) []files.DownloadRoot {
	var out []files.DownloadRoot
	seen := map[string]bool{}
	add := func(r files.DownloadRoot) {
		if !seen[r.Path] && r.TakesBook(kind) && dirExists(r.Path) {
			seen[r.Path] = true
			out = append(out, r)
		}
	}
	if own != nil {
		if r, ok := configs.RootNamed(*own); ok {
			add(r)
		}
	}
	if p, _, ok := bookPlacementOf(backend, mediaID, name, kind); ok {
		for _, r := range configs.BookRootsFor(kind) {
			if r.Path == p.RootPath {
				add(r)
			}
		}
	}
	for _, r := range configs.BookRootsFor(kind) {
		add(r)
	}
	return out
}

// bookTitles are a title's names, for matching release names and for the Nyaa queries.
func bookTitles(m anilist.BookMedia) (queries, names []string) {
	for _, t := range []*string{m.Title.English, m.Title.Romaji} {
		if t != nil && strings.TrimSpace(*t) != "" && !slices.Contains(queries, *t) {
			queries = append(queries, *t)
		}
	}
	names = slices.Clone(queries)
	if m.Title.Native != nil && *m.Title.Native != "" {
		names = append(names, *m.Title.Native)
	}
	return queries, append(names, m.Synonyms...)
}

// bookMedia reads one title from AniList for someone waiting on it.
func bookMedia(mediaID int) (anilist.BookMedia, error) {
	if lb, ok := listedBooks()[mediaID]; ok {
		return lb.Media, nil
	}
	if files.IsOwnBookID(mediaID) {
		store := bookStore.Load()
		if store == nil {
			return anilist.BookMedia{}, ErrNoBookStore
		}
		all, err := store.All()
		if err != nil {
			return anilist.BookMedia{}, err
		}
		t, ok := all[mediaID]
		if !ok {
			return anilist.BookMedia{}, ErrBookNotFollowed
		}
		return ownBookMedia(t), nil
	}
	media, err := anilist.GetBooksByIDs([]int{mediaID}, anilist.PriorityCritical)
	m, read := media[mediaID]
	switch {
	case !read && err != nil:
		return anilist.BookMedia{}, fmt.Errorf("read the title from AniList: %w", err)
	case m == nil:
		return anilist.BookMedia{}, ErrBookNotFound
	}
	return *m, nil
}

// BookCandidates is a title's releases on Nyaa's Literature (English-translated): searched by its
// English and romaji titles, or by query when given, and kept when the release's name matches one of
// its names. Biggest first.
func BookCandidates(mediaID int, query string) ([]nyaa.BookCandidate, error) {
	m, err := bookMedia(mediaID)
	if err != nil {
		return nil, err
	}
	queries, names := bookTitles(m)
	if strings.TrimSpace(query) != "" {
		queries = []string{query}
	}
	out, err := nyaa.SearchBookReleases(queries, names)
	if out == nil && err == nil {
		out = []nyaa.BookCandidate{}
	}
	return out, err
}

// BookCandidateFiles is a release's files, read from its Nyaa page (kept, decisions/163): each with
// its kind, format and volumes, and whether a download takes it by default.
type BookCandidateFiles struct {
	NyaaID int    `json:"nyaa_id"`
	Kind   string `json:"kind"`
	// Release is the search row when a recent search found it (its magnet, size, seeders).
	Release *nyaa.Row       `json:"release,omitempty"`
	Files   []nyaa.BookFile `json:"files"`
}

// GetBookCandidateFiles reads a release's file list.
func GetBookCandidateFiles(configs *files.Config, nyaaID int) (BookCandidateFiles, error) {
	list, err := nyaa.TorrentFileList(nyaaID)
	if err != nil {
		return BookCandidateFiles{}, err
	}
	bookFiles, kind := nyaa.BookFiles(list, bookFormats(configs))
	out := BookCandidateFiles{NyaaID: nyaaID, Kind: kind, Files: bookFiles}
	if row, ok := nyaa.FindBookCandidate(nyaaID); ok {
		out.Release = &row
	}
	return out, nil
}

// bookFormats is the wanted formats per kind from config.json, nyaa's defaults when unset.
func bookFormats(configs *files.Config) map[string][]string {
	if configs == nil || len(configs.BookFormats) == 0 {
		return nil
	}
	return configs.BookFormats
}

// BookDownloadRequest is POST /books/{id}/download: a release from the candidates' list, by its Nyaa
// id. Magnet, Name and SizeBytes are optional when a recent search listed it; SkipFiles nil takes the
// files ticked by default.
type BookDownloadRequest struct {
	NyaaID    int      `json:"nyaa_id"`
	Magnet    string   `json:"magnet,omitempty"`
	Name      string   `json:"name,omitempty"`
	SizeBytes int64    `json:"size_bytes,omitempty"`
	SkipFiles []string `json:"skip_files,omitempty"`
}

// DownloadBook adds a release of a title by hand into its books folder. A title not followed is
// followed by hand. Refused with ErrBooksOff (books and hand downloads both off), ErrNoBooksFolder, ErrBookTaken, ErrNotABookRelease (video,
// audiobook, nothing to take) or a full disk.
func DownloadBook(configs *files.Config, backend torrents.TorrentBackend, mediaID int, req BookDownloadRequest) (files.BookDownload, error) {
	if !handDownloadsAllowed(configs) {
		return files.BookDownload{}, ErrBooksOff
	}
	if bookDownloadStore.Load() == nil || backend == nil {
		return files.BookDownload{}, ErrNoBookDownloads
	}
	if len(configs.BookRoots()) == 0 {
		return files.BookDownload{}, ErrNoBooksFolder
	}
	m, err := bookMedia(mediaID)
	if err != nil {
		return files.BookDownload{}, err
	}
	// AniList's title of one followed without it: the download is that follow's, which would download its
	// volumes again otherwise (decisions/296).
	if store := bookStore.Load(); store != nil && !files.IsOwnBookID(mediaID) {
		if all, err := store.All(); err == nil {
			if own, ok := ownFollowOf(all, m); ok {
				mediaID, m = own.MediaID, ownBookMedia(own)
			}
		}
	}
	if req.Magnet == "" {
		row, ok := nyaa.FindBookCandidate(req.NyaaID)
		if !ok {
			return files.BookDownload{}, ErrBookNoCandidate
		}
		req.Magnet, req.Name, req.SizeBytes = row.Magnet, row.Name, row.Size
	}
	list, err := nyaa.TorrentFileList(req.NyaaID)
	if err != nil {
		return files.BookDownload{}, fmt.Errorf("read the release's files from Nyaa: %w", err)
	}
	bookFiles, kind := nyaa.BookFiles(list, bookFormats(configs))
	if kind != nyaa.BookFileManga && kind != nyaa.BookFileLightNovel {
		return files.BookDownload{}, ErrNotABookRelease
	}
	skip := req.SkipFiles
	if skip == nil {
		for _, f := range bookFiles {
			if !f.Ticked {
				skip = append(skip, f.Name)
			}
		}
	}
	rec := files.BookDownload{MediaID: mediaID, Name: m.Name(), Kind: kind, Release: req.Name, NyaaID: req.NyaaID,
		Origin: files.BookOriginHand, AddedAt: time.Now().UTC()}
	formats := map[string]int{}
	var chapters []nyaa.NumberRange
	var taken, left []nyaa.BookFile
	for _, f := range bookFiles {
		if slices.Contains(skip, f.Name) {
			left = append(left, f)
			continue
		}
		rec.Files = append(rec.Files, f.Name)
		rec.SizeBytes += f.SizeBytes
		taken, chapters = append(taken, f), append(chapters, f.Chapters...)
		if f.Format != "" {
			formats[f.Format]++
		}
	}
	if len(rec.Files) == 0 {
		return files.BookDownload{}, ErrNotABookRelease
	}
	rec.Volumes, rec.Chapters = heldVolumes(nyaa.ParseBookRelease(req.Name), taken, left, m.Format == anilist.MediaFormatOneShot), nyaa.MergeNumberRanges(chapters)
	for f, n := range formats {
		if n > formats[rec.Format] {
			rec.Format = f
		}
	}
	if ids, err := FollowedBookIDs(); err == nil && !ids[mediaID] {
		if _, err := FollowBook(mediaID); err != nil && !errors.Is(err, ErrBookFollowed) {
			return files.BookDownload{}, err
		}
	}
	var own *string
	if store := bookStore.Load(); store != nil {
		if all, err := store.All(); err == nil {
			own = all[mediaID].Root
		}
	}
	if err := addBook(configs, backend, rec, req.Magnet, skip, own); err != nil {
		return files.BookDownload{}, err
	}
	rec.Hash, _ = torrents.InfoHash(req.Magnet)
	return rec, nil
}

// addBook adds a book torrent: its record first (the orphan sweep must never see its placement
// unreferenced), then the placement in the Komga layout of the folder the disk budget picks, then
// the torrent. A failure takes the record back.
func addBook(configs *files.Config, backend torrents.TorrentBackend, rec files.BookDownload, magnet string, skip []string, own *string) error {
	store := bookDownloadStore.Load()
	hash, err := torrents.InfoHash(magnet)
	if err != nil {
		return err
	}
	rec.Hash = strings.ToLower(hash)
	order := bookRootOrder(configs, backend, rec.MediaID, rec.Name, rec.Kind, own)
	if len(order) == 0 {
		return noBooksFolderFor(configs, rec.Kind)
	}
	// Only the taken files count against the disk (decisions/165).
	root, _, err := (*diskBudget)(nil).reserve(configs, nyaa.TorrentResult{MagnetLink: magnet, Size: rec.SizeBytes},
		placedOrder(configs, backend, magnet, order))
	if err != nil {
		return err
	}
	if err := store.Update(func(all map[string]files.BookDownload) error {
		if _, ok := all[rec.Hash]; ok {
			return ErrBookTaken
		}
		all[rec.Hash] = rec
		return nil
	}); err != nil {
		return err
	}
	undo := func() {
		if err := store.Update(func(all map[string]files.BookDownload) error {
			delete(all, rec.Hash)
			return nil
		}); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", rec.Hash).Msg("Books: failed to take back the record of a torrent that was not added")
		}
	}
	req := torrents.PlacementRequest{
		Hash:           rec.Hash,
		SeriesDir:      bookSeriesDir(root, rec.Kind, rec.Name),
		SeriesName:     rec.Name,
		SeriesID:       rec.MediaID,
		Kind:           torrents.PlacementBook,
		PartFiles:      configs.UsePartFiles(),
		IncompleteRoot: configs.StagingPath(),
		Skip:           skip,
		RootName:       root.Name,
		RootPath:       root.Path,
	}
	if p, dir, ok := bookPlacementOf(backend, rec.MediaID, rec.Name, rec.Kind); ok && p.RootPath == root.Path {
		req.SeriesDir = dir
	}
	if err := backend.SetPlacement(req); err != nil {
		undo()
		return fmt.Errorf("failed to place torrent %s in the books folder: %w", rec.Hash, err)
	}
	added, err := backend.Add(magnet)
	if err != nil || added == "" {
		undo()
		if err == nil {
			err = fmt.Errorf("qBittorrent did not add %s", rec.Release)
		}
		return err
	}
	// A release picked by hand goes to the front of the queue, like every manual download; the
	// automatic ones wait their turn.
	if rec.Origin == files.BookOriginHand {
		if err := backend.Prioritize(added); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", added).Msg("Books: added but could not be prioritized; it starts when the queue reaches it")
		}
	}
	logger.Logger.Info().Str("title", rec.Name).Str("release", rec.Release).Str("kind", rec.Kind).Int("files", len(rec.Files)).
		Str("origin", rec.Origin).Msg("Books: added a release")
	return nil
}

// organizeBook finishes a book torrent: its files get their final names, and under disable_seeding
// it leaves qBittorrent with its files kept. Never handed to Shoko: Shoko is anime only (executeJob
// sends no import for a book). Under disable_seeding a torrent still in qBittorrent is removed even
// when its record says released: a crash between the flag and the removal must not leave it there
// for good (decisions/119). The flag is written first, and only when it isn't set yet.
func organizeBook(hash string, backend torrents.TorrentBackend, configs *files.Config, rec files.BookDownload) bool {
	if err := backend.FinalizePlacement(hash); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Organize: failed to give the book files their final names")
		return false
	}
	if !configs.DisableSeeding {
		return true
	}
	if _, inSession := backend.Get(hash); !inSession {
		return true
	}
	if !rec.Released {
		if err := bookDownloadStore.Load().Update(func(all map[string]files.BookDownload) error {
			r := all[strings.ToLower(hash)]
			r.Released = true
			all[strings.ToLower(hash)] = r
			return nil
		}); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Organize: failed to save the book record; keeping the torrent")
			return false
		}
	}
	if err := backend.Remove(hash, true); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Release: failed to remove the book torrent")
		return false
	}
	logger.Logger.Info().Str("hash", hash).Str("title", rec.Name).Msg("Disable seeding: removed the book torrent from qBittorrent, its files kept")
	return true
}

// reconcileBooks sends the finished book torrents to organize: those whose files don't have their
// final names yet, and every one under disable_seeding. reconcileLibrary only sees torrents with
// episode records.
func reconcileBooks(downloaded []torrents.TorrentInfo, backend torrents.TorrentBackend, jobQueue *JobQueue, disableSeeding bool) {
	if jobQueue == nil || backend == nil || bookDownloadStore.Load() == nil {
		return
	}
	all, ok := loadBookDownloads()
	if !ok || len(all) == 0 {
		return
	}
	for _, t := range downloaded {
		if !t.Completed {
			continue
		}
		if _, ok := all[strings.ToLower(t.Hash)]; !ok {
			continue
		}
		if p, ok := backend.Placement(t.Hash); disableSeeding || (ok && !p.Completed) {
			jobQueue.EnqueueOrganize(t.Hash)
		}
	}
}

// BookDownloadView is one of a title's book torrents as GET /books/{id} shows it.
type BookDownloadView struct {
	files.BookDownload
	// State is "downloading", "seeding", "in library" (released under disable_seeding) or "gone" (its
	// torrent was removed outside the app).
	State    string  `json:"state"`
	Progress float64 `json:"progress"`
}

// bookDownloadsOf is a title's book torrents (sameBookTitle), newest first, and the volumes they
// hold. kind, when set, keeps the records of that kind only: a title with no AniList id is its name
// and its kind, so a light novel's volumes are never a same-named manga's (the live dry run of
// 2026-12-19: Youjo Senki's novels made its manga skip volumes 1-13).
func bookDownloadsOf(backend torrents.TorrentBackend, mediaID int, name, kind string) ([]BookDownloadView, []nyaa.NumberRange) {
	all, ok := loadBookDownloads()
	if !ok {
		return nil, nil
	}
	var out []BookDownloadView
	var owned []nyaa.NumberRange
	for _, rec := range all {
		if !sameBookTitle(mediaID, name, rec.MediaID, rec.Name) || (kind != "" && !aniListBook(mediaID) && rec.Kind != kind) {
			continue
		}
		v := BookDownloadView{BookDownload: rec, State: "gone"}
		switch info, ok := backendGet(backend, rec.Hash); {
		case rec.Released:
			v.State, v.Progress = "in library", 1
		case ok && info.Completed:
			v.State, v.Progress = "seeding", 1
		case ok:
			v.State = "downloading"
			if info.BytesTotal > 0 {
				v.Progress = float64(info.BytesCompleted) / float64(info.BytesTotal)
			}
		}
		if v.State != "gone" {
			owned = append(owned, rec.Volumes...)
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b BookDownloadView) int { return b.AddedAt.Compare(a.AddedAt) })
	return out, nyaa.MergeNumberRanges(owned)
}

// sameBookTitle says whether a book record or placement (recID, recName) belongs to the title
// (mediaID, name): by id, or, for a release a scan took with no title of an id (0), by its name with
// case and punctuation left out (decisions/291). A title followed without AniList has the releases the
// scans took of it before too, by that name (decisions/296).
func sameBookTitle(mediaID int, name string, recID int, recName string) bool {
	if mediaID != 0 && mediaID == recID {
		return true
	}
	if aniListBook(mediaID) || aniListBook(recID) {
		return false
	}
	key := bookTitleKey(name)
	return key != "" && key == bookTitleKey(recName)
}

// aniListBook says an id is AniList's: not one of the app's own, nor 0.
func aniListBook(id int) bool { return id > 0 && !files.IsOwnBookID(id) }

// bookTitleKey is a title's name as sameBookTitle compares it: lower case, letters and digits only,
// one space between words.
func bookTitleKey(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), " ")
}
