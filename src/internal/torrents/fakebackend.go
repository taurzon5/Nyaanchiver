package torrents

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FakeBackend is an in-memory TorrentBackend for the daemon's tests: no HTTP, no goroutines,
// deterministic. Tests drive completion explicitly via
// CompleteTorrent / FailTorrent.
type FakeBackend struct {
	mu         sync.Mutex
	torrents   map[string]*TorrentInfo
	onComplete func(hash string)
	onFailed   func(hash string, err error)

	// AddErr, if set, is returned by Add (to simulate rejection).
	AddErr error
	// NextHash overrides the hash returned by Add for the next call (for magnets whose
	// hash the test does not control). When empty, the hash is derived from the magnet.
	NextHash string
	// announceCalls records every Announce(hash) for assertions.
	announceCalls []string
	// ensureCalls records every Ensure(savePath) for assertions.
	ensureCalls []string
	// RootSwapped makes ConsumeRootSwap report a swapped download root, so tests can drive
	// the daemon's recovery without a real session or a real folder move.
	RootSwapped bool
	// LibraryRecorded is what LibraryOnRecord answers: false, a first run, unless a test sets it.
	LibraryRecorded bool
	// LibraryHeld is what LibraryForeign answers: the folder isn't the library on record. AdoptLibrary
	// clears it, latches RootSwapped and records the path in Adopted.
	LibraryHeld bool
	Adopted     []string
	// RemovedKeepData records the keepData argument passed to Remove, keyed by hash, so tests
	// can assert what the caller actually asked for even though the fake itself ignores it.
	RemovedKeepData map[string]bool
	// files is what Files(hash) returns, filled by SetFiles. A hash with no entry has no
	// metadata yet — an empty list, which is the real backend's answer in that state too.
	files map[string][]FileInfo
	// prioritizeCalls records every Prioritize(hash) for assertions.
	prioritizeCalls []string
	// MaxActiveDownloads records the last SetMaxActiveDownloads(n). The fake does NOT
	// enforce a queue — that logic is unit-tested directly in queue_test.go, and modelling
	// it here would make every daemon test depend on it.
	MaxActiveDownloads int
	// UploadDisabled records the last SetUploadDisabled(bool).
	UploadDisabled bool
	// Metafiles are the info hashes AddMetafile added, in order.
	Metafiles []string
	// Blind makes SeesFile answer false: a client that can't see the folder.
	Blind bool
	// placements is the in-memory placement store (never persisted).
	placements *placementStore
	// redownloadCalls records every RedownloadPlacement(hash).
	redownloadCalls []string
	// SkippedCalls lists the hashes SkipPlacedFiles was called for.
	SkippedCalls []string
	// WantedCalls lists the hashes WantPlacedFiles was called for.
	WantedCalls []string
	// KeepErr, if set, is returned by SetPlacementKept (a failed save of the placements).
	KeepErr error
	// PlacementsUnreadable makes PlacementsReadable false: a placements table that could not be
	// read at start (decisions/246).
	PlacementsUnreadable bool
	// LibraryRoot is what placements resolve against. Empty = the last Ensure path, like the real
	// backend.
	LibraryRoot string
}

var _ TorrentBackend = (*FakeBackend)(nil)

func NewFakeBackend() *FakeBackend {
	return &FakeBackend{
		torrents:        make(map[string]*TorrentInfo),
		RemovedKeepData: make(map[string]bool),
		files:           make(map[string][]FileInfo),
	}
}

// Ensure is a no-op for the fake (no real session to create), but records the path so tests
// can assert which download path a caller opened the session at, and whether it opened one
// at all (see endpoint_standalone_animes_test.go).
func (f *FakeBackend) Ensure(savePath string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureCalls = append(f.ensureCalls, savePath)
	return false, nil
}

// ConsumeRootSwap reports and clears the flag a test set, mirroring the real latch.
func (f *FakeBackend) ConsumeRootSwap() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	swapped := f.RootSwapped
	f.RootSwapped = false
	return swapped
}

// LibraryForeign answers LibraryHeld, whatever the path.
func (f *FakeBackend) LibraryForeign(string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.LibraryHeld
}

// AdoptLibrary mirrors the real adoption: refused unless the library is held, then the swap latched.
func (f *FakeBackend) AdoptLibrary(library string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.LibraryHeld {
		return ErrLibraryNotHeld
	}
	f.LibraryHeld = false
	f.RootSwapped = true
	f.Adopted = append(f.Adopted, library)
	return nil
}

func (f *FakeBackend) LibraryOnRecord() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.LibraryRecorded
}

// EnsureCalls returns the save paths passed to Ensure, in order.
func (f *FakeBackend) EnsureCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ensureCalls...)
}

func (f *FakeBackend) Add(magnet string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.AddErr != nil {
		return "", f.AddErr
	}
	hash := f.NextHash
	f.NextHash = ""
	if hash == "" {
		var err error
		hash, err = parseInfoHash(magnet)
		if err != nil {
			return "", fmt.Errorf("fake: invalid magnet: %w", err)
		}
	}
	if _, ok := f.torrents[hash]; !ok {
		f.torrents[hash] = &TorrentInfo{
			Hash:    hash,
			Name:    magnet,
			DataDir: "/fake/" + hash,
			Status:  "downloading",
			AddedAt: time.Now(),
		}
	}
	return hash, nil
}

// AddMetafile adds the torrent of a .torrent file, recorded in Metafiles.
func (f *FakeBackend) AddMetafile(data []byte) (string, error) {
	m, err := ParseMetainfo(data)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	f.Metafiles = append(f.Metafiles, m.InfoHash)
	f.mu.Unlock()
	return f.Add(m.MagnetLink())
}

// SeesFile is true for a file the fake can stat, unless Blind is set.
func (f *FakeBackend) SeesFile(path string) (bool, error) {
	if f.Blind {
		return false, nil
	}
	_, err := os.Stat(path)
	return err == nil, nil
}

func (f *FakeBackend) List() []TorrentInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]TorrentInfo, 0, len(f.torrents))
	for _, t := range f.torrents {
		out = append(out, f.withStagedLocked(*t))
	}
	return out
}

// withStagedLocked sets Staged like QBitBackend.toInfoLocked: a placement still staging.
// f.mu is held.
func (f *FakeBackend) withStagedLocked(t TorrentInfo) TorrentInfo {
	if f.placements != nil {
		if p, ok := f.placements.get(t.Hash); ok && p.IncompleteRoot != "" && !p.Completed {
			t.Staged = true
		}
	}
	return t
}

func (f *FakeBackend) Get(hash string) (TorrentInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.torrents[hash]
	if !ok {
		return TorrentInfo{}, false
	}
	return f.withStagedLocked(*t), true
}

// Remove drops the torrent. Removing a hash the client doesn't have is NOT an error, matching
// QBitBackend.Remove, which ignores qBittorrent's "not found". Returning an error here would make
// tests assert on behaviour production never produces.
func (f *FakeBackend) Remove(hash string, keepData bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RemovedKeepData == nil {
		f.RemovedKeepData = make(map[string]bool)
	}
	f.RemovedKeepData[hash] = keepData
	delete(f.torrents, hash)
	store := f.placements
	f.mu.Unlock()
	// A placed torrent removed without keepData loses its files with it, like the real provider.
	if store != nil && !keepData {
		if p, ok := store.get(hash); ok && p.Protected() {
			if !p.Kept {
				_ = store.forget(hash)
			}
		} else if ok {
			if err := RemovePlacedFiles(p.Resolve(f.libraryRoot())); err != nil {
				f.mu.Lock()
				return err
			}
			_ = store.forget(hash)
		}
	}
	f.mu.Lock()
	return nil
}

// SetFiles defines what Files(hash) returns for a torrent.
func (f *FakeBackend) SetFiles(hash string, files []FileInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[hash] = files
}

func (f *FakeBackend) Files(hash string) ([]FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.files[hash], nil
}

func (f *FakeBackend) Pause(hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.torrents[hash]
	if !ok {
		return fmt.Errorf("fake: torrent %s not found", hash)
	}
	t.Status = "stopped"
	return nil
}

func (f *FakeBackend) Resume(hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.torrents[hash]
	if !ok {
		return fmt.Errorf("fake: torrent %s not found", hash)
	}
	t.Status = "downloading"
	return nil
}

func (f *FakeBackend) Announce(hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.torrents[hash]; !ok {
		return fmt.Errorf("fake: torrent %s not found", hash)
	}
	f.announceCalls = append(f.announceCalls, hash)
	return nil
}

func (f *FakeBackend) Prioritize(hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.torrents[hash]
	if !ok {
		return fmt.Errorf("fake: torrent %s not found", hash)
	}
	if t.Completed {
		return fmt.Errorf("fake: torrent %s already completed", hash)
	}
	t.Status = "downloading"
	f.prioritizeCalls = append(f.prioritizeCalls, hash)
	return nil
}

// PrioritizeAll records the batch the same way Prioritize records a single hash. Unknown and
// completed hashes are skipped, not rejected — same contract as the real backend.
func (f *FakeBackend) PrioritizeAll(hashes []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, hash := range hashes {
		t, ok := f.torrents[hash]
		if !ok || t.Completed {
			continue
		}
		t.Status = "downloading"
		f.prioritizeCalls = append(f.prioritizeCalls, hash)
	}
	return nil
}

// PrioritizeCalls returns the hashes passed to Prioritize/PrioritizeAll, in order.
func (f *FakeBackend) PrioritizeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.prioritizeCalls...)
}

func (f *FakeBackend) SetMaxActiveDownloads(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.MaxActiveDownloads = n
}

// SetUploadDisabled records the value; the fake has no session to rebuild.
func (f *FakeBackend) SetUploadDisabled(disabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.UploadDisabled = disabled
}

// SetPlacement registers a placement in an in-memory store, with the same rules as the real one
// (a hash keeps its first placement).
func (f *FakeBackend) SetPlacement(req PlacementRequest) error {
	_, err := f.placementStore().register(req)
	return err
}

func (f *FakeBackend) Placement(hash string) (Placement, bool) {
	p, ok := f.placementStore().get(hash)
	if !ok {
		return Placement{}, false
	}
	return p.Resolve(f.libraryRoot()), true
}

// RedownloadPlacement reopens the placement and marks the torrent downloading again, as the real
// session does once it has added the torrent back.
func (f *FakeBackend) RedownloadPlacement(hash string) error {
	if err := f.placementStore().reopen(hash); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.torrents[hash]
	if !ok {
		return fmt.Errorf("fake: torrent %s not found", hash)
	}
	t.Completed = false
	t.Status = "downloading"
	f.redownloadCalls = append(f.redownloadCalls, hash)
	return nil
}

// RedownloadCalls returns the hashes passed to RedownloadPlacement, in order.
func (f *FakeBackend) RedownloadCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.redownloadCalls...)
}

func (f *FakeBackend) Placements() []Placement {
	root := f.libraryRoot()
	stored := f.placementStore().all()
	out := make([]Placement, len(stored))
	for i, p := range stored {
		out[i] = p.Resolve(root)
	}
	return out
}

// PlacementsReadable is false while PlacementsUnreadable is set: a placements table that could not
// be read at start.
func (f *FakeBackend) PlacementsReadable() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.PlacementsUnreadable
}

// AgePlacement backdates a placement's CreatedAt, so tests can drive the orphan sweep's grace.
func (f *FakeBackend) AgePlacement(hash string, by time.Duration) {
	store := f.placementStore()
	if p, ok := store.get(hash); ok {
		p.CreatedAt = p.CreatedAt.Add(-by)
		_ = store.update(p)
	}
}

func (f *FakeBackend) libraryRoot() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.LibraryRoot != "" {
		return f.LibraryRoot
	}
	if n := len(f.ensureCalls); n > 0 {
		return f.ensureCalls[n-1]
	}
	return ""
}

// FinalizePlacement does what the real one does minus stopping a torrent: renames the .part
// files that exist on disk (tests that use a temp dir) and marks the placement completed.
func (f *FakeBackend) FinalizePlacement(hash string) error {
	store := f.placementStore()
	p, ok := store.get(hash)
	if !ok || p.Completed {
		return nil
	}
	if p.IncompleteRoot != "" {
		// Staging: the files move from the incomplete folder into the library (the fake renames;
		// the real session copies across drives, decisions/141).
		r := p.Resolve(f.libraryRoot())
		for _, pf := range r.Files {
			if pathExists(pf.Path) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(pf.Path), 0755); err != nil {
				return err
			}
			if err := os.Rename(r.StagingPath(pf), pf.Path); err != nil {
				return err
			}
		}
		_ = os.RemoveAll(r.StagingDir())
		return store.markCompleted(hash)
	}
	if !p.PartFiles {
		return store.markCompleted(hash)
	}
	if err := finalizeFiles(p.Resolve(f.libraryRoot())); err != nil {
		return err
	}
	return store.markCompleted(hash)
}

func (f *FakeBackend) MovePlacementStaging(hash, root string) error {
	return f.placementStore().setIncompleteRoot(hash, root)
}

func (f *FakeBackend) ForgetPlacement(hash string) error {
	return f.placementStore().forget(hash)
}

// SkipPlacedFiles records the mark, as both real backends do; SkippedCalls lists the hashes.
func (f *FakeBackend) SkipPlacedFiles(hash string, torrentPaths []string) error {
	f.mu.Lock()
	f.SkippedCalls = append(f.SkippedCalls, hash)
	f.mu.Unlock()
	_, err := f.placementStore().setSkipped(hash, torrentPaths, true)
	return err
}

// WantPlacedFiles clears the mark, as both real backends do; WantedCalls lists the hashes.
func (f *FakeBackend) WantPlacedFiles(hash string, torrentPaths []string) error {
	f.mu.Lock()
	f.WantedCalls = append(f.WantedCalls, hash)
	f.mu.Unlock()
	p, err := f.placementStore().setSkipped(hash, torrentPaths, false)
	if err != nil || !p.Completed {
		return err
	}
	// A finished torrent downloads again, as qBittorrent's reopens it.
	return f.placementStore().reopen(hash)
}

func (f *FakeBackend) MovePlacementRoot(hash, root string) error {
	return f.placementStore().setRoot(hash, root)
}

func (f *FakeBackend) SetPlacementKept(hash string, kept bool) error {
	f.mu.Lock()
	err := f.KeepErr
	f.mu.Unlock()
	if err != nil {
		return err
	}
	return f.placementStore().setKept(hash, kept)
}

// PlaceFiles is the test driver for "the torrent's metadata arrived": it plans the placement's
// file map from the given torrent paths ("<name>/<path>" for a multi-file torrent), as
// QBitBackend.applyPlacement would.
func (f *FakeBackend) PlaceFiles(hash string, torrentPaths []string) (Placement, error) {
	store := f.placementStore()
	p, ok := store.get(hash)
	if !ok {
		return Placement{}, fmt.Errorf("fake: no placement for %s", hash)
	}
	library := f.libraryRoot()
	root := p.RootOr(library)
	exists := func(rel string) bool { return pathExists(filepath.Join(root, rel)) }
	files, err := planFiles(p.PlacementRequest, torrentPaths, exists, func(rel string) bool {
		owner := store.ownerOf(root, library, rel)
		return owner != "" && owner != hash
	})
	if err != nil {
		return Placement{}, err
	}
	p.Files = files
	p.Completed = p.Completed || p.Found()
	if err := store.update(p); err != nil {
		return Placement{}, err
	}
	return p.Resolve(root), nil
}

func (f *FakeBackend) placementStore() *placementStore {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.placements == nil {
		f.placements = newPlacementStore("")
	}
	return f.placements
}

// AnnounceCalls returns the hashes passed to Announce, in order.
func (f *FakeBackend) AnnounceCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.announceCalls...)
}

func (f *FakeBackend) SetCallbacks(onComplete func(hash string), onFailed func(hash string, err error)) {
	f.mu.Lock()
	f.onComplete = onComplete
	f.onFailed = onFailed
	f.mu.Unlock()
}

func (f *FakeBackend) Close() error { return nil }

// --- test drivers ---

// AddCompleted injects an already-seeding torrent with a given data dir (for reconciliation tests).
func (f *FakeBackend) AddCompleted(hash, dataDir string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.torrents[hash] = &TorrentInfo{Hash: hash, DataDir: dataDir, Completed: true, Status: "seeding"}
}

// AddPaused injects a torrent already in the paused ("stopped") state, with piece counts and
// Completed set directly — independent of Status: a paused-but-complete torrent still reports
// Completed: true. Tests use this to build that fixture without needing a real
// Pause() call (which this fake models only as a status flip, per Pause/Resume's existing
// semantics — see TestFakeBackendPauseSetsStoppedStatus).
func (f *FakeBackend) AddPaused(hash, name string, piecesHave, piecesTotal uint32, completed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.torrents[hash] = &TorrentInfo{
		Hash:        hash,
		Name:        name,
		Status:      "stopped",
		PiecesHave:  piecesHave,
		PiecesTotal: piecesTotal,
		Completed:   completed,
	}
}

// SetStopError sets the error a torrent stopped with (TorrentInfo.StopError).
func (f *FakeBackend) SetStopError(hash string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.torrents[hash]; ok {
		t.StopError = err
	}
}

// CompleteTorrent marks a torrent seeding and fires the onComplete callback.
func (f *FakeBackend) CompleteTorrent(hash, dataDir string) {
	f.mu.Lock()
	if t, ok := f.torrents[hash]; ok {
		t.Completed = true
		t.Status = "seeding"
		if dataDir != "" {
			t.DataDir = dataDir
		}
	}
	cb := f.onComplete
	f.mu.Unlock()
	if cb != nil {
		cb(hash)
	}
}

// FailTorrent fires the onFailed callback.
func (f *FakeBackend) FailTorrent(hash string, err error) {
	f.mu.Lock()
	cb := f.onFailed
	f.mu.Unlock()
	if cb != nil {
		cb(hash, err)
	}
}
