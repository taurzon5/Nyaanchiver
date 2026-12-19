package torrents

import (
	"errors"
	"time"
)

// ErrSessionNotReady is returned by the backend before its first Ensure, and by an Ensure without a
// library (config incomplete).
var ErrSessionNotReady = errors.New("torrent client not ready (incomplete config)")

// TorrentInfo is a client-agnostic snapshot of a torrent, exposing what the daemon needs
// (identity, on-disk location, completion) plus the progress data the WebUI renders. The
// qBittorrent backend fills it from one sync/maindata row (QBitBackend.toInfoLocked).
type TorrentInfo struct {
	// Hash is the BitTorrent info hash (lowercase hex, 40 chars) — the join key with
	// downloaded_episodes' EpisodeHash.
	Hash string
	// Name is the torrent's display name (from the magnet / metadata).
	Name string
	// DataDir is the torrent's save path, as the app sees it.
	DataDir string
	// Completed reports whether every wanted file is downloaded (seeding).
	Completed bool
	// Status is the API slug (status.go, qbitStatusSlug): stopped, downloading_metadata, allocating,
	// verifying, downloading, queued, seeding, moving (or unknown).
	Status string
	// BytesCompleted is the number of bytes downloaded and hash-checked.
	BytesCompleted int64
	// BytesTotal is the torrent's total size. It is 0 until the metadata arrives (a magnet
	// spends real time in downloading_metadata) — guard every division on it.
	BytesTotal int64
	// BytesUploaded is the number of bytes uploaded to the swarm.
	BytesUploaded int64
	// DownloadSpeed and UploadSpeed are bytes per second.
	DownloadSpeed int
	UploadSpeed   int
	// PeersTotal is the number of connected peers.
	PeersTotal int
	// PiecesHave and PiecesTotal are progress in fixed steps (qbitProgressScale): the daemon reads
	// PiecesHave > 0 as "this torrent has data on disk worth keeping" (decisions/024), and the
	// ratio as its progress where BytesCompleted is not enough.
	PiecesHave  uint32
	PiecesTotal uint32
	// ETASeconds is the estimated time to completion, in seconds. nil means unknown or
	// infinite.
	ETASeconds *int64
	// SeededForSeconds is how long the torrent has been seeding.
	SeededForSeconds int64
	// AddedAt is when the torrent was added to the client.
	AddedAt time.Time
	// QueuePosition is the 1-based place in qBittorrent's download queue. 0 means NOT queued —
	// every active, every completed and every stopped torrent.
	QueuePosition int
	// MoveProgress (0–1) is how far the move from the incomplete folder into the library is, while
	// Status is "moving" (decisions/145). 0 otherwise.
	MoveProgress float64
	// Staged marks a torrent whose files are still in the incomplete folder: not moved into the
	// library yet. The disk guard counts its full size against the library volume.
	Staged bool
	// StopError is the error the torrent stopped with, nil when it stopped (or runs) cleanly.
	StopError error
}

// FileInfo is a file inside a torrent.
type FileInfo struct {
	// Path is the RAW relative path as it is in the metadata — what the user reads to learn
	// fansub, resolution and codec. Never translated to "Ep NN": the raw name is the data wanted.
	Path string
	Size int64
	// BytesCompleted is nil when per-file progress is unknown. nil is "I don't know", which the UI
	// shows as "—"; 0 would be the lie "nothing downloaded".
	BytesCompleted *int64
}

// TorrentBackend abstracts the BitTorrent client so the daemon and the tests share one seam. In
// production it is QBitBackend, which drives the user's own qBittorrent through its Web API (the
// app ships no client, decisions/021); the daemon's tests use the in-memory FakeBackend.
type TorrentBackend interface {
	// Ensure connects to the client (again, when the settings or the library changed), and checks
	// the download root markers (see ConsumeRootSwap). library is completed_anime_path: placements
	// resolve against it. Returns true when a new connection was made (caller should reconcile). For
	// fakes this is a no-op returning (false, nil).
	Ensure(library string) (bool, error)
	// ConsumeRootSwap reports — and clears — whether Ensure has detected that the download
	// folder the backend was bound to is no longer the folder at the configured path: the
	// user moved it, trashed it, or replaced it (decisions/034).
	//
	// The flag is latched rather than returned by Ensure because Ensure is also called by
	// the manual-download endpoints, which have no business reacting to it: the daemon's
	// verification pass must be the one to consume it and clear the stale library records.
	ConsumeRootSwap() bool
	// LibraryOnRecord reports whether the data folder holds the library's id (download_root.id),
	// recorded once the library held its marker: a library folder missing then is a drive that
	// isn't mounted or a folder moved away, which the check never creates (decisions/276).
	LibraryOnRecord() bool
	// LibraryForeign reports whether the folder at library is there and isn't the library on record
	// (no marker, or another library's): held like a missing library until AdoptLibrary
	// (decisions/290).
	LibraryForeign(library string) bool
	// AdoptLibrary makes the folder at library the library on record, on the user's word, and latches
	// the swap the next check consumes (decisions/290). ErrLibraryNotHeld when it already is one.
	AdoptLibrary(library string) error
	// Add starts downloading/seeding a magnet and returns its info hash. Adding a magnet
	// that is already present is not an error — it returns the existing info hash.
	Add(magnet string) (string, error)
	// AddMetafile is Add from the torrent's .torrent file: the client has the file list at once,
	// even for a torrent nobody seeds any more (decisions/215).
	AddMetafile(data []byte) (string, error)
	// SeesFile reports whether the client lists a file already on disk at path, as it sees path's
	// folder: false means adding a torrent over that file would not find it.
	SeesFile(path string) (bool, error)
	// List returns a snapshot of all torrents in the backend.
	List() []TorrentInfo
	// Get returns the torrent with the given info hash, if present.
	Get(hash string) (TorrentInfo, bool)
	// Files lists the torrent's files. Empty slice (no error) when the metadata has not
	// arrived yet — a freshly added magnet has no list, and that is a normal state, not a failure.
	Files(hash string) ([]FileInfo, error)
	// Remove deletes a torrent. With keepData=false its files on disk are also removed.
	Remove(hash string, keepData bool) error
	// Pause stops a torrent. It stays stopped until Resume: qBittorrent's queue never starts a
	// stopped torrent on its own.
	Pause(hash string) error
	// Resume starts a torrent; qBittorrent's queue decides whether it runs now or waits for a
	// slot. Use Prioritize for "start now".
	Resume(hash string) error
	// Prioritize moves a torrent to the FRONT of the download queue and starts it. Returns an error
	// when the hash is unknown or already completed.
	Prioritize(hash string) error
	// PrioritizeAll is the batch form: the hashes go to the front in the ORDER RECEIVED, which
	// is why it is one call and not N Prioritize calls (each of those would front-push past
	// the previous one, reversing the batch). Unknown or already-completed hashes are ignored
	// rather than rejected — a list of 12 episodes must not fail whole because one of them
	// finished downloading between the render and the click.
	PrioritizeAll(hashes []string) error
	// SetMaxActiveDownloads records max_concurrent_downloads. It reaches qBittorrent's queue only
	// when the app manages its settings (decisions/144).
	SetMaxActiveDownloads(n int)
	// SetUploadDisabled records disable_seeding: torrents get the upload floor
	// (decisions/119, decisions/144). Call it BEFORE Ensure.
	SetUploadDisabled(disabled bool)
	// SetPlacement registers where a torrent's files go. Call it BEFORE Add, with the hash the
	// magnet will get (InfoHash). A hash that already has a placement keeps it (Kept included), so
	// a re-add resumes into its files: the file map is frozen once made (decisions/136).
	SetPlacement(req PlacementRequest) error
	// Placement returns a torrent's placement; false for a torrent with none (one added by hand in
	// qBittorrent).
	Placement(hash string) (Placement, bool)
	// Placements returns every placement, resolved like Placement (the daemon's orphan sweep).
	Placements() []Placement
	// PlacementsReadable is false when the placements table could not be read at start: Placements
	// then lists only what this run registered, and a torrent missing from it is not abandoned. A
	// sweep that deletes what has no placement must not run then (decisions/246).
	PlacementsReadable() bool
	// RedownloadPlacement fetches a finished torrent's missing files again, into the same paths
	// (the bulk "redownload missing files", decisions/139).
	RedownloadPlacement(hash string) error
	// MovePlacementStaging re-points an unfinished staging torrent at root, the incomplete folder
	// it was moved to (decisions/145).
	MovePlacementStaging(hash, root string) error
	// MovePlacementRoot re-points a placement at its download root's new path ("" = the library),
	// after the user moved that folder (decisions/154). qBittorrent keeps its own save path, which
	// the user changes there.
	MovePlacementRoot(hash, root string) error
	// FinalizePlacement gives a completed placed torrent's files their final library paths and
	// marks the placement completed: it renames .part files, or waits for qBittorrent to move a
	// staged torrent's files into the library (decisions/145), or only sets the mark. Idempotent.
	FinalizePlacement(hash string) error
	// ForgetPlacement drops a placement whose torrent is gone and whose files the caller deleted
	// itself (a released torrent). Removing a placed torrent with keepData=false forgets it already.
	ForgetPlacement(hash string) error
	// SetPlacementKept marks a placement Kept BEFORE its torrent is removed with keepData on
	// purpose: its files then belong to the user, and neither the orphan sweep nor a removal
	// before the metadata deletes them. A failure must abort the removal. The daemon never clears
	// it (decisions/137). No placement is not an error.
	SetPlacementKept(hash string, kept bool) error
	// SkipPlacedFiles marks those files of a placed torrent (by their path in the torrent) as not
	// wanted. qBittorrent then never downloads them (priority 0) and keeps seeding the rest, even
	// once the daemon deletes one already written (measured on 5.x, decisions/153).
	SkipPlacedFiles(hash string, torrentPaths []string) error
	// WantPlacedFiles clears the mark SkipPlacedFiles (or PlacementRequest.Skip) set on those files.
	// qBittorrent downloads them again (priority 1): a finished placement is reopened, like a
	// redownload of missing files, and onComplete fires once they are in (decisions/165).
	WantPlacedFiles(hash string, torrentPaths []string) error
	// Announce forces a re-announce to all trackers and DHT. It does not override the
	// trackers' minimum interval, so calling it in a loop achieves nothing.
	Announce(hash string) error
	// SetCallbacks registers handlers invoked when a torrent completes or fails. Torrents already
	// complete when the backend first sees them fire nothing (handled by startup reconciliation,
	// not events).
	SetCallbacks(onComplete func(hash string), onFailed func(hash string, err error))
	// Close stops the backend. The client keeps every torrent.
	Close() error
}
