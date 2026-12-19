package torrents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// Direct library mode writes each torrent straight to its final library path and seeds it from
// there: no download folder, no hardlink. Every file of a torrent goes to a path chosen BEFORE the
// torrent is added, which the qBittorrent backend applies by renaming the torrent's files before it
// starts (decisions/142).
//
// The map is frozen the first time the backend learns the torrent's file list (its metadata
// arrived) and saved in the placements table of the data dir's database. After that nothing
// recomputes it: a restart, a renamed anime, a changed setting or an AniList correction never
// moves a file that is seeding (decisions/136). Every stored path is RELATIVE to the library root
// (completed_anime_path) and resolved against the current root on use, so a library the user
// moves and re-points the config at keeps seeding instead of downloading everything again
// (decisions/034).

// Placement kinds: where a torrent's files go under its series folder.
const (
	// PlacementEpisode is a single-episode torrent: <series>/Season NN/<file>.
	PlacementEpisode = "episode"
	// PlacementMovie is a movie: <series>/Specials/<file>.
	PlacementMovie = "movie"
	// PlacementPack is any multi-episode torrent: <series>/<the torrent's own layout>.
	PlacementPack = "pack"
	// PlacementExtras is a torrent the app takes only an anime's creditless openings and endings
	// from: <series>/Extras/<file>, every other file skipped (decisions/211).
	PlacementExtras = "extras"
	// PlacementBook is a book torrent (the books spec): every taken file flat in the series folder,
	// <books folder>/Manga/<series>/<file> or Light Novels/<series>/<file>, since Komga reads each
	// subfolder as a series of its own (decisions/231).
	PlacementBook = "book"
)

// ErrPlacedFileMissing is the stop error of a finished torrent whose library file is gone: deleted
// outside the app. Downloading it again on its own is not wanted; the user asked for a warning and
// nothing else (decisions/139), so the torrent stays stopped with this error.
var ErrPlacedFileMissing = errors.New("library file of a finished torrent is missing")

// placementsFileName is the file the placements lived in, in the data dir, until decisions/218: now
// the placements table of the data dir's database, one row per hash, which imports it once. Client
// state the app keeps, not user configuration.
const placementsFileName = "placements.json"

// partSuffix marks a file that is still downloading when PlacementRequest.PartFiles is set. A
// media server skips it: ".part" is no video extension.
const partSuffix = ".part"

// rainMovingSuffix is the name the built-in client gave a library file while it copied it in from
// the incomplete folder (decisions/141). One cut off at the upgrade can still be there, so removing
// a placement's files removes it too.
const rainMovingSuffix = ".aad-moving"

// ErrIncompleteFolderUnavailable is the stop error of a staging torrent whose incomplete folder is
// gone (its drive unmounted). The folder is never created: on an unmounted drive that would write
// the download onto the system disk under the mount point (decisions/141). The torrent waits, and
// the backend starts it again once the folder is back (QBitBackend.guardStaging).
var ErrIncompleteFolderUnavailable = errors.New("the incomplete downloads folder is unavailable")

// ErrDownloadRootUnavailable is the stop error of a torrent whose download root, or the library it
// lives in, is gone, an unmounted drive: the folder is never created, or the torrent would fill the
// disk its mount point sits on. The torrent waits for it, as for the incomplete folder
// (decisions/154, decisions/284).
var ErrDownloadRootUnavailable = errors.New("the download folder is unavailable")

// ErrFilesNotPlanned is what choosing a torrent's files returns before the torrent's file map
// exists: no placement (a torrent added outside the app) or no metadata yet.
var ErrFilesNotPlanned = errors.New("the torrent's files are not placed yet")

// PlacementRequest is what the daemon decides about a torrent before adding it.
type PlacementRequest struct {
	// Hash is the torrent's info hash.
	Hash string `json:"hash"`
	// SeriesDir is the <Series> folder every file of the torrent goes under, relative to its root
	// ("Frieren"). Placement.Resolve makes it absolute.
	SeriesDir string `json:"series_dir"`
	// RootPath is the absolute download root the torrent lives in, as the app sees it, and RootName
	// its name (decisions/154). Empty = the library root a backend resolves against, which is what
	// every placement from before several roots means.
	RootPath string `json:"root_path,omitempty"`
	RootName string `json:"root_name,omitempty"`
	// SeriesName and SeriesID are the series folder's title and AniList id (the PREQUEL chain's
	// root), kept for its tvshow.nfo: organize never calls AniList (decisions/068).
	SeriesName string `json:"series_name,omitempty"`
	SeriesID   int    `json:"series_id,omitempty"`
	// Kind is PlacementEpisode, PlacementMovie, PlacementPack, PlacementExtras or PlacementBook.
	Kind string `json:"kind"`
	// Season is the season number for PlacementEpisode (the Season NN folder). >= 1.
	Season int `json:"season,omitempty"`
	// RenameVideo, when set on a PlacementEpisode, is the new base name (no extension) of the
	// torrent's video file, e.g. "Frieren - S01E05". Only applied when the torrent holds exactly
	// one video file; everything else keeps its raw name.
	RenameVideo string `json:"rename_video,omitempty"`
	// PartFiles writes "<name>.part" until FinalizePlacement renames the files. Ignored while the
	// placement stages (IncompleteRoot): staged files keep their final names.
	PartFiles bool `json:"part_files,omitempty"`
	// IncompleteRoot, when set, is the absolute staging folder the torrent downloads into: its files
	// live at <IncompleteRoot>/<hash>/<library-relative path> until qBittorrent moves them into the
	// library (decisions/145). Frozen with the rest of the placement; "" writes straight to the
	// library.
	IncompleteRoot string `json:"incomplete_root,omitempty"`
	// Skip lists the torrent files the user chose not to download when adding it (the picker's
	// file choice): torrent paths as Nyaa's file list gives them. planFiles marks them Skipped
	// (decisions/165).
	Skip []string `json:"skip,omitempty"`
	// Existing maps a torrent path to a file already on disk, relative to the root: a torrent
	// adopted from files the user had (decisions/215). planFiles keeps those paths as they are, and
	// skips every other file of the torrent: only what is on disk is adopted. Non-empty = Found.
	Existing map[string]string `json:"existing,omitempty"`
}

// Found reports a placement adopted from files already on disk (decisions/215).
func (r PlacementRequest) Found() bool { return len(r.Existing) > 0 }

// keepFoundFiles is config keep_found_files, pushed by files.LoadConfigs (torrents doesn't import
// files): while on, nothing deletes a Found placement's files.
var keepFoundFiles atomic.Bool

// SetKeepFoundFiles applies keep_found_files and returns a function restoring the previous value.
func SetKeepFoundFiles(keep bool) (restore func()) {
	prev := keepFoundFiles.Swap(keep)
	return func() { keepFoundFiles.Store(prev) }
}

// KeepsFoundFiles is keep_found_files as last pushed.
func KeepsFoundFiles() bool { return keepFoundFiles.Load() }

// Protected reports a placement whose files nothing may delete: one adopted from disk while
// keep_found_files is on (decisions/215).
func (r PlacementRequest) Protected() bool { return r.Found() && keepFoundFiles.Load() }

// PlacedFile is one torrent file and where it lives.
type PlacedFile struct {
	// Torrent is the file's path in the torrent: "<torrent name>/<path inside>" for a multi-file
	// torrent, as qBittorrent lists it with the Original content layout.
	Torrent string `json:"torrent"`
	// Path is the final path, relative to the library root ("Frieren/Season 01/ep05.mkv") as
	// stored, absolute once the placement went through Resolve.
	Path string `json:"path"`
	// Skipped marks a file that is not downloaded: an episode of a pack the user already has in
	// Shoko, for an anime set to remove them (decisions/153), or a file the user unticked, at the
	// add (PlacementRequest.Skip) or later (decisions/165). qBittorrent never downloads it
	// (priority 0); one already written is deleted by the daemon. A skipped file missing from disk
	// is no loss, and it is no library path. WantPlacedFiles clears it.
	Skipped bool `json:"skipped,omitempty"`
}

// Placement is a PlacementRequest plus the frozen file map.
type Placement struct {
	PlacementRequest
	// Files is empty until the backend learns the torrent's file list (its metadata arrived).
	Files []PlacedFile `json:"files,omitempty"`
	// Completed is set by FinalizePlacement when the torrent finished: after every .part file got
	// its final name, or right away without PartFiles. From then on a missing file is one deleted
	// outside the app, and the torrent stops with ErrPlacedFileMissing instead of fetching it.
	Completed bool `json:"completed,omitempty"`
	// CreatedAt is when the placement was registered. The daemon's orphan sweep leaves young
	// placements alone: between SetPlacement and the add, a placement has no torrent yet.
	CreatedAt time.Time `json:"created_at,omitempty"`
	// Kept marks a placement whose torrent was removed with keepData on purpose (a manual delete
	// with keep_data). It is never cleared and the placement is never forgotten, and it guards two
	// paths only: the daemon's orphan sweep, and a removal before the metadata arrived — neither
	// deletes its files. Re-adding the same hash resumes into them; from then on the torrent follows
	// the usual removal rules, like any other.
	Kept bool `json:"kept,omitempty"`
	// root is the library root Resolve joined the paths to; StagingPath needs the relative path
	// back. Never stored.
	root string
}

// Resolve returns the placement with SeriesDir and every file path joined to root. Everything
// that touches the disk works on a resolved placement; the store keeps the relative one. An empty
// root leaves the paths relative.
func (p Placement) Resolve(root string) Placement {
	// A placement in another download root resolves against it, whatever the caller's library is.
	if p.RootPath != "" {
		root = p.RootPath
	}
	if root == "" {
		return p
	}
	out := p
	out.root = root
	out.SeriesDir = filepath.Join(root, p.SeriesDir)
	out.Files = make([]PlacedFile, len(p.Files))
	for i, f := range p.Files {
		f.Path = filepath.Join(root, f.Path)
		out.Files[i] = f
	}
	return out
}

// DiskPath is where a placed file is on disk right now: its final path once the placement is
// finalized; before that, its staging path when the placement stages, else its .part name when it
// writes part files.
func (p Placement) DiskPath(f PlacedFile) string {
	switch {
	case p.Completed:
		return f.Path
	case p.IncompleteRoot != "":
		return p.StagingPath(f)
	case p.PartFiles:
		return f.Path + partSuffix
	}
	return f.Path
}

// DiskNames are the names a placed file can have on disk: its final path (a reopened placement's
// finished files keep it), DiskPath, and each with qBittorrent's ".!qB" when its "append to
// incomplete files" option is on.
func (p Placement) DiskNames(f PlacedFile) []string {
	names := []string{f.Path}
	if disk := p.DiskPath(f); disk != f.Path {
		names = append(names, disk)
	}
	for _, n := range names[:len(names):len(names)] {
		names = append(names, n+qbitIncompleteExt)
	}
	return names
}

// StagingDir is the torrent's own folder inside its staging root, "" when it doesn't stage.
// Everything it stages is below it, so cleaning up is removing this one folder.
func (p Placement) StagingDir() string {
	if p.IncompleteRoot == "" || p.Hash == "" {
		return ""
	}
	return filepath.Join(p.IncompleteRoot, p.Hash)
}

// StagingPath is where f downloads while the placement stages: its library-relative path below
// StagingDir, under its final name — never .part (decisions/141).
func (p Placement) StagingPath(f PlacedFile) string {
	rel := f.Path
	if p.root != "" {
		if r, err := filepath.Rel(p.root, f.Path); err == nil {
			rel = r
		}
	}
	return filepath.Join(p.StagingDir(), rel)
}

// VideoPaths returns the final paths of the placement's video files, sorted. These are what a
// direct-mode torrent records as its library paths.
func (p Placement) VideoPaths() []string {
	var out []string
	for _, f := range p.Files {
		if !f.Skipped && nyaa.IsVideoFile(f.Path) {
			out = append(out, f.Path)
		}
	}
	sort.Strings(out)
	return out
}

// placementStore persists placements by hash, one row each in the placements table. Every method
// takes mu; a change writes the one row it changed (saveLocked), so a crash never leaves a
// half-written map — losing the map would lose where a seeding torrent's files are.
type placementStore struct {
	mu sync.Mutex
	// table is nil for a store that never persists (tests).
	table *state.Table
	byID  map[string]Placement
	// loaded is false when the table could not be read at start: byID then holds only what this
	// run registered, not every placement there is, and nothing may read "no placement" as
	// "abandoned" (decisions/246).
	loaded bool
	// planMu serializes planning: between "is this destination free?" and saving the map, a second
	// torrent planned at the same moment could pick the same free path. Held across a whole plan
	// (QBitBackend.applyPlacement); mu is still taken inside for each read and write.
	planMu sync.Mutex
}

// newPlacementStore loads the placements table of path's folder; path is the placements.json it
// imports once. "" never persists.
func newPlacementStore(path string) *placementStore {
	s := &placementStore{byID: map[string]Placement{}, loaded: true}
	if path == "" {
		return s
	}
	s.table = state.ForFile(path, state.Map, state.ParseMap[string, Placement](state.StringKey))
	rows, err := s.table.Rows()
	if err == nil {
		s.byID, err = state.DecodeMap[string, Placement](rows, state.ParseStringKey)
	}
	if err != nil {
		logger.Logger.Warn().Err(err).Str("path", path).Msg("Torrent placements are unreadable; direct-mode torrents will not find their files, and no download's leftovers are swept until they read again")
		s.byID = map[string]Placement{}
		s.loaded = false
	}
	return s
}

// readable reports whether the store read its table at start (see loaded).
func (s *placementStore) readable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loaded
}

// KeepPlacements marks the placements of these hashes Kept in dataDir's placements table, before any
// backend opens it: their files are the user's from then on, so neither the orphan sweep nor a
// staging cleanup deletes them, and a re-add of the hash resumes into them (decisions/137). Hashes
// with no placement are skipped. daemon.RetireRain uses it for the built-in client's unfinished
// downloads.
func KeepPlacements(dataDir string, hashes []string) error {
	s := newPlacementStore(filepath.Join(dataDir, placementsFileName))
	for _, h := range hashes {
		if err := s.setKept(h, true); err != nil {
			return err
		}
	}
	return nil
}

// all returns every placement, unresolved.
func (s *placementStore) all() []Placement {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Placement, 0, len(s.byID))
	for _, p := range s.byID {
		out = append(out, p)
	}
	return out
}

func (s *placementStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.byID)
}

func (s *placementStore) get(hash string) (Placement, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[hash]
	return p, ok
}

// register stores a new placement. A hash that already has one keeps it: the map is frozen, and
// re-adding a torrent (a retry after a failure, the pass picking the same pack again) must
// resume into the files it already has instead of planning new ones.
func (s *placementStore) register(req PlacementRequest) (Placement, error) {
	if req.Hash == "" || !filepath.IsLocal(req.SeriesDir) {
		return Placement{}, fmt.Errorf("placement for %q needs a hash and a series folder relative to the library", req.Hash)
	}
	switch req.Kind {
	case PlacementEpisode, PlacementMovie, PlacementPack, PlacementExtras, PlacementBook:
	default:
		return Placement{}, fmt.Errorf("unknown placement kind %q", req.Kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.byID[req.Hash]; ok {
		// Kept stays Kept: it is never cleared (decisions/137). CreatedAt is refreshed: the
		// sweep's grace covers the gap between this registration and the add, for a re-add too.
		existing.CreatedAt = time.Now()
		s.byID[req.Hash] = existing
		if err := s.saveLocked(req.Hash); err != nil {
			return Placement{}, err
		}
		return existing, nil
	}
	p := Placement{PlacementRequest: req, CreatedAt: time.Now()}
	s.byID[req.Hash] = p
	if err := s.saveLocked(req.Hash); err != nil {
		delete(s.byID, req.Hash)
		return Placement{}, err
	}
	return p, nil
}

func (s *placementStore) update(p Placement) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, had := s.byID[p.Hash]
	s.byID[p.Hash] = p
	if err := s.saveLocked(p.Hash); err != nil {
		if had {
			s.byID[p.Hash] = prev
		} else {
			delete(s.byID, p.Hash)
		}
		return err
	}
	return nil
}

// markCompleted sets Completed on hash's placement as it is now (change): FinalizePlacement read
// its copy before waiting on qBittorrent, and a Kept mark set meanwhile must stay (decisions/246).
func (s *placementStore) markCompleted(hash string) error {
	return s.change(hash, func(p *Placement) bool {
		if p.Completed {
			return false
		}
		p.Completed = true
		return true
	})
}

func (s *placementStore) forget(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[hash]; !ok {
		return nil
	}
	prev := s.byID[hash]
	delete(s.byID, hash)
	if err := s.saveLocked(hash); err != nil {
		s.byID[hash] = prev
		return err
	}
	return nil
}

// setKept sets a placement's Kept flag (see Placement.Kept). A hash with no placement is fine: it
// has nothing to keep.
func (s *placementStore) setKept(hash string, kept bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[hash]
	if !ok || p.Kept == kept {
		return nil
	}
	p.Kept = kept
	s.byID[hash] = p
	if err := s.saveLocked(hash); err != nil {
		p.Kept = !kept
		s.byID[hash] = p
		return err
	}
	return nil
}

// setSkipped sets Skipped to skipped on the files whose torrent paths are given (see
// PlacedFile.Skipped) and returns the placement as saved. A hash with no placement, or one whose
// files aren't planned yet (no metadata), is an error: there is nothing to mark.
func (s *placementStore) setSkipped(hash string, torrentPaths []string, skipped bool) (Placement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[hash]
	if !ok || len(p.Files) == 0 {
		return Placement{}, fmt.Errorf("%w: %s", ErrFilesNotPlanned, hash)
	}
	want := make(map[string]bool, len(torrentPaths))
	for _, t := range torrentPaths {
		want[t] = true
	}
	files := append([]PlacedFile(nil), p.Files...)
	changed := false
	for i := range files {
		if want[files[i].Torrent] && files[i].Skipped != skipped {
			files[i].Skipped = skipped
			changed = true
		}
	}
	if !changed {
		return p, nil
	}
	old := p
	p.Files = files
	s.byID[hash] = p
	if err := s.saveLocked(hash); err != nil {
		s.byID[hash] = old
		return Placement{}, err
	}
	return p, nil
}

// reopen clears Completed: the placement's missing files may be written again (the bulk
// "redownload missing files"). It clears IncompleteRoot too: qBittorrent redownloads in place, and
// a download path set while the recheck makes the torrent incomplete would move the whole torrent
// out of the library (decisions/145). A hash with no placement is an error.
func (s *placementStore) reopen(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[hash]
	if !ok {
		return fmt.Errorf("torrent %s has no placement", hash)
	}
	if !p.Completed {
		return nil
	}
	prev := p
	p.Completed = false
	p.IncompleteRoot = ""
	s.byID[hash] = p
	if err := s.saveLocked(hash); err != nil {
		s.byID[hash] = prev
		return err
	}
	return nil
}

// setIncompleteRoot re-points an unfinished staging placement at root: the user moved the
// incomplete folder and changed incomplete_path (decisions/141). A finished one, or a hash
// without a placement, is an error.
func (s *placementStore) setIncompleteRoot(hash, root string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[hash]
	if !ok || p.Completed || p.IncompleteRoot == "" {
		return fmt.Errorf("torrent %s has no unfinished staging placement", hash)
	}
	prev := p
	p.IncompleteRoot = root
	s.byID[hash] = p
	if err := s.saveLocked(hash); err != nil {
		s.byID[hash] = prev
		return err
	}
	return nil
}

// setRoot re-points a placement at its download root's new path ("" = the library): the user
// moved that folder and edited download_roots (decisions/154).
func (s *placementStore) setRoot(hash, root string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[hash]
	if !ok {
		return fmt.Errorf("torrent %s has no placement", hash)
	}
	prev := p
	p.RootPath = root
	s.byID[hash] = p
	if err := s.saveLocked(hash); err != nil {
		s.byID[hash] = prev
		return err
	}
	return nil
}

// missingFolder is the folder this placement writes into that isn't there, "" when none: its
// download root, the library for a placement without one (decisions/154, decisions/284), or, while
// it stages, its incomplete folder (decisions/141). A backend never starts a torrent into one, as it
// would be created on the disk under its mount point. library is the library's path, "" before the
// backend knows it; libraryAway says it is not there or not the library on record (decisions/290).
func (p Placement) missingFolder(library string, libraryAway bool) string {
	if p.RootPath == "" {
		if library != "" && libraryAway {
			return library
		}
	} else if !isDir(p.RootPath) {
		return p.RootPath
	}
	if p.IncompleteRoot != "" && !p.Completed && !isDir(p.IncompleteRoot) {
		return p.IncompleteRoot
	}
	return ""
}

// RootOr is the download root the placement lives in: its own, else library, the root every
// placement from before several roots lives in (decisions/154).
func (p Placement) RootOr(library string) string {
	if p.RootPath != "" {
		return p.RootPath
	}
	return library
}

// ownerOf returns the hash of the placement in root that claims path (final or .part name,
// relative to that root), or "". library is what a placement without its own root lives in: the
// same relative path in two roots is two different files.
func (s *placementStore) ownerOf(root, library, path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for hash, p := range s.byID {
		if p.RootOr(library) != root {
			continue
		}
		for _, f := range p.Files {
			if f.Path == path || f.Path+partSuffix == path {
				return hash
			}
		}
	}
	return ""
}

// change applies fn to hash's placement as it is now and saves it when fn reports a change. A
// caller that waits (on qBittorrent, on the disk) between reading a placement and writing it back
// must not write back its old copy over what changed meanwhile, a Kept mark above all
// (decisions/137). A hash with no placement is fine: there is nothing to change.
func (s *placementStore) change(hash string, fn func(p *Placement) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[hash]
	if !ok {
		return nil
	}
	prev := p
	if !fn(&p) {
		return nil
	}
	s.byID[hash] = p
	if err := s.saveLocked(hash); err != nil {
		s.byID[hash] = prev
		return err
	}
	return nil
}

// saveLocked writes hash's row: its placement, or the row's removal when it has none. One row per
// change, never the whole map: a store that could not read its table (loaded false) knows only this
// run's placements, and a whole-map save would delete every row it could not read
// (decisions/246).
func (s *placementStore) saveLocked(hash string) error {
	if s.table == nil {
		return nil // tests that never persist
	}
	p, ok := s.byID[hash]
	if !ok {
		return s.table.Delete(hash)
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.table.Put(hash, body)
}

// planFiles computes the frozen file map of a placement from the torrent's file list (its paths
// in the torrent, in torrent order), as paths relative to the library root. It is pure apart from exists,
// which reports whether a (relative) path is already on disk; taken is the set of paths other
// placements claim.
//
// A destination already on disk that this placement doesn't own, or claimed by another
// placement, gets the torrent's short hash appended to its name. Using it as-is would make the
// client treat someone else's file as this torrent's data and overwrite the pieces that don't
// match.
func planFiles(req PlacementRequest, torrentPaths []string, exists func(string) bool, taken func(string) bool) ([]PlacedFile, error) {
	videos := 0
	for _, tp := range torrentPaths {
		if nyaa.IsVideoFile(tp) {
			videos++
		}
	}

	skip := SkipMatcher(req.Skip)
	existing := existingMatcher(req.Existing)
	used := map[string]bool{}
	// The files on disk first: their paths are fixed, and a skipped file planned next to them must
	// not take one.
	for _, tp := range torrentPaths {
		if rel, ok := existing(tp); ok {
			used[rel] = true
		}
	}
	out := make([]PlacedFile, 0, len(torrentPaths))
	for _, tp := range torrentPaths {
		clean := filepath.Clean(filepath.FromSlash(tp))
		if !filepath.IsLocal(clean) {
			return nil, fmt.Errorf("torrent file path %q leaves the torrent", tp)
		}
		if req.Found() {
			if rel, ok := existing(tp); ok {
				// The user's file, under whatever name it has now: it IS this torrent's data.
				out = append(out, PlacedFile{Torrent: tp, Path: rel})
				continue
			}
		}

		var rel string
		switch req.Kind {
		case PlacementPack:
			rel = clean
		case PlacementMovie:
			rel = filepath.Join("Specials", flatName(clean))
		case PlacementExtras:
			rel = filepath.Join("Extras", flatName(clean))
		case PlacementBook:
			rel = flatName(clean)
		default:
			season := req.Season
			if season < 1 {
				season = 1
			}
			name := flatName(clean)
			if req.RenameVideo != "" && videos == 1 && nyaa.IsVideoFile(clean) {
				name = req.RenameVideo + filepath.Ext(clean)
			}
			rel = filepath.Join(fmt.Sprintf("Season %02d", season), name)
		}

		dest := filepath.Join(req.SeriesDir, rel)
		if used[dest] {
			// Two files of one torrent flattened onto the same name (an episode torrent with a
			// folder per release): the path inside the torrent is unique.
			dest = filepath.Join(filepath.Dir(dest), strings.ReplaceAll(clean, string(filepath.Separator), " - "))
		}
		if taken(dest) || exists(dest) || exists(dest+partSuffix) {
			dest = withSuffix(dest, shortHash(req.Hash))
		}
		if used[dest] {
			return nil, fmt.Errorf("two files of torrent %s map to %s", req.Hash, dest)
		}
		used[dest] = true
		// A Found torrent's files that aren't on disk are not downloaded (decisions/215).
		out = append(out, PlacedFile{Torrent: tp, Path: dest, Skipped: skip(tp) || req.Found()})
	}
	return out, nil
}

// existingMatcher looks a torrent path up in PlacementRequest.Existing, whose keys are the .torrent
// file's paths ("<name>/<inside>"): exactly, else with the top folder stripped from both sides,
// like SkipMatcher, for a client that lays the files out without it.
func existingMatcher(existing map[string]string) func(string) (string, bool) {
	inner := make(map[string]string, len(existing))
	for k, v := range existing {
		if _, rest, ok := strings.Cut(strings.Trim(filepath.ToSlash(k), "/"), "/"); ok {
			inner[rest] = v
		}
	}
	return func(tp string) (string, bool) {
		tp = strings.Trim(filepath.ToSlash(tp), "/")
		if rel, ok := existing[tp]; ok {
			return filepath.FromSlash(rel), true
		}
		if rel, ok := inner[tp]; ok {
			return filepath.FromSlash(rel), true
		}
		if _, rest, ok := strings.Cut(tp, "/"); ok {
			if rel, ok := inner[rest]; ok {
				return filepath.FromSlash(rel), true
			}
		}
		return "", false
	}
}

// SkipMatcher tells whether a torrent path is one of the paths the user unticked. Those come from
// Nyaa's file list, which names the torrent's top folder like the client does; a client that lays
// the files out without it (or under another top folder) still matches with the top folder
// stripped from both sides.
func SkipMatcher(paths []string) func(string) bool {
	if len(paths) == 0 {
		return func(string) bool { return false }
	}
	exact := make(map[string]bool, len(paths))
	inner := make(map[string]bool, len(paths))
	for _, p := range paths {
		p = strings.Trim(filepath.ToSlash(p), "/")
		exact[p] = true
		if _, rest, ok := strings.Cut(p, "/"); ok {
			inner[rest] = true
		}
	}
	return func(tp string) bool {
		tp = strings.Trim(filepath.ToSlash(tp), "/")
		if exact[tp] {
			return true
		}
		if _, rest, ok := strings.Cut(tp, "/"); ok && (inner[rest] || exact[rest]) {
			return true
		}
		return inner[tp]
	}
}

// flatName drops the folders of a torrent path: a single episode or a movie lands directly in
// its Season / Specials folder. The torrent name folder a multi-file torrent starts with is dropped
// with them.
func flatName(clean string) string {
	return filepath.Base(clean)
}

func withSuffix(path, suffix string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + " [" + suffix + "]" + ext
}

func shortHash(hash string) string {
	if len(hash) > 8 {
		return hash[:8]
	}
	return hash
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// hasSize reports whether path is a regular file of exactly size bytes.
func hasSize(path string, size int64) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Size() == size
}

// statDir is os.Stat, swappable in tests (a folder on a share that hangs).
var statDir = os.Stat

// isDir stats the disk, and a folder on a network share can hang: never call it under the
// backend's client lock (QBitBackend.mu).
func isDir(path string) bool {
	fi, err := statDir(path)
	return err == nil && fi.IsDir()
}

// RemovePlacedFiles deletes a RESOLVED placement's files (final and .part names), the episode
// `.nfo` sidecar Jellyfin writes next to a video (the same sidecar Librarian.RemoveFromLibrary
// removes), and prunes the folders left empty, stopping at the library root (the series folder's
// parent). Missing files are fine.
func RemovePlacedFiles(p Placement) error {
	// The user's files adopted from disk, while keep_found_files is on (decisions/215).
	if p.Protected() {
		logger.Logger.Info().Str("hash", p.Hash).Msg("Kept the files of a torrent adopted from disk (keep_found_files)")
		return nil
	}
	// An unresolved placement (no session has opened yet) has relative paths, which would resolve
	// against the process's working directory.
	if !filepath.IsAbs(p.SeriesDir) {
		return fmt.Errorf("placement %s is not resolved against a library yet", p.Hash)
	}
	stopAt := filepath.Dir(p.SeriesDir)
	// Staged files first: the torrent's own folder in the staging root (decisions/141). The root is
	// never touched, and an unreachable one simply has nothing to remove.
	if dir := p.StagingDir(); dir != "" {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("failed to delete the staged files in %s: %w", dir, err)
		}
	}
	dirs := map[string]bool{}
	for _, f := range p.Files {
		paths := []string{f.Path, f.Path + partSuffix, f.Path + rainMovingSuffix}
		if nyaa.IsVideoFile(f.Path) {
			paths = append(paths, strings.TrimSuffix(f.Path, filepath.Ext(f.Path))+".nfo")
		}
		for _, path := range paths {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("failed to delete %s: %w", path, err)
			}
		}
		dirs[filepath.Dir(f.Path)] = true
	}
	for dir := range dirs {
		pruneEmptyDirs(dir, stopAt)
	}
	return nil
}

// pruneEmptyDirs removes dir and its parents while they hold nothing but Jellyfin leftovers,
// never stopAt or above it. Leftovers are the library sweep's rule (nyaa.IsLeftoverMetadataOnly:
// `.nfo` files and a `.chapters` folder, decisions/106 and decisions/110): they describe files
// that are gone, and left alone they would keep Season NN/ and the series folder forever.
func pruneEmptyDirs(dir, stopAt string) {
	for {
		rel, err := filepath.Rel(stopAt, dir)
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil || !nyaa.IsLeftoverMetadataOnly(entries) {
			return
		}
		for _, e := range entries {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// finalizeFiles renames every .part file of a placement to its final name. A .part already gone
// with the final name present is a previous run that got this far. Returns the first error.
func finalizeFiles(p Placement) error {
	for _, f := range p.Files {
		part := f.Path + partSuffix
		if !pathExists(part) {
			// A skipped file may never have been written, or already be deleted (decisions/153).
			if f.Skipped || pathExists(f.Path) {
				continue
			}
			return fmt.Errorf("neither %s nor its .part file exists", f.Path)
		}
		if err := os.Rename(part, f.Path); err != nil {
			return fmt.Errorf("failed to rename %s: %w", part, err)
		}
	}
	return nil
}
