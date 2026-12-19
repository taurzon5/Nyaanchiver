package daemon

import (
	"errors"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"sync/atomic"
)

// ErrLibraryUnavailable is an action refused because the library fails the check's gate: one on
// record that is missing (files.ErrLibraryMissing, a drive that isn't mounted) or one that can't be
// written to. Adding the torrent anyway would have qBittorrent create the library on the system
// disk under the empty mount point, and the next check read that as a swap. The API answers it
// 409 LIBRARY_UNAVAILABLE (decisions/284).
var ErrLibraryUnavailable = errors.New("the library folder is unavailable")

// libraryGateError keeps the gate's own message, which already says what is wrong with which
// folder, and is both ErrLibraryUnavailable and the files error under it to errors.Is.
type libraryGateError struct{ err error }

func (e *libraryGateError) Error() string   { return e.err.Error() }
func (e *libraryGateError) Unwrap() []error { return []error{ErrLibraryUnavailable, e.err} }

// LibraryReady is the check's library gate, the one place it lives: the check (AnimeVerification)
// and every other path that adds a torrent into the library run it, so none of them downloads into
// a library the check would stop on (decisions/276, decisions/284). Only a first run (no library on
// record, or no backend to ask) creates a missing library, as the check does.
//
// A folder that is there but isn't the library on record (its marker gone: a library replaced, or a
// folder qBittorrent recreated on an unmounted drive's mount point) is refused the same way, until
// the user adopts it (AdoptLibrary, decisions/290).
func LibraryReady(configs *files.Config, backend torrents.TorrentBackend) error {
	onRecord := backend != nil && backend.LibraryOnRecord()
	if err := files.CheckWritable(configs.CompletedAnimePath, !onRecord); err != nil {
		return &libraryGateError{err: err}
	}
	if onRecord && backend.LibraryForeign(configs.CompletedAnimePath) {
		return &libraryGateError{err: libraryNotOnRecord(configs.CompletedAnimePath)}
	}
	return nil
}

// libraryNotOnRecord is the gate's message for a held library: which folder, the likely cause, and
// the way out.
func libraryNotOnRecord(path string) error {
	return fmt.Errorf("%w: %s has lost its %s marker. Is its drive mounted? (qBittorrent may have recreated the folder on the empty mount point.) If you replaced the library on purpose, make this folder the new library: Use as new library on the Status page, or nyaanchiver library adopt",
		torrents.ErrLibraryNotOnRecord, path, torrents.RootMarkerName)
}

// AdoptLibrary makes the folder at completed_anime_path the library on record, on the user's word:
// POST /library/adopt, CLI library adopt (decisions/290). The folder must be there and writable. The
// next check clears the old library's paths, as for a replaced library (decisions/034).
// torrents.ErrLibraryNotHeld when the folder already is the library on record.
func AdoptLibrary(configs *files.Config, backend torrents.TorrentBackend) error {
	if backend == nil {
		return errors.New("the torrent client is not set up")
	}
	if err := files.CheckWritable(configs.CompletedAnimePath, false); err != nil {
		return &libraryGateError{err: err}
	}
	return backend.AdoptLibrary(configs.CompletedAnimePath)
}

// LibraryAway reports the library as out of reach: not there, or not the library on record. Its
// placements' files read as missing then, and are not (PlacedFolderGone, decisions/284,
// decisions/290).
func LibraryAway(configs *files.Config, backend torrents.TorrentBackend) bool {
	library := configs.CompletedAnimePath
	if library == "" {
		return false
	}
	return !dirExists(library) || (backend != nil && backend.LibraryForeign(library))
}

// readyToAdd is what a path that adds a torrent into the library runs instead of a bare Ensure: the
// library gate, then the connection to qBittorrent.
func readyToAdd(configs *files.Config, backend torrents.TorrentBackend) error {
	if err := LibraryReady(configs, backend); err != nil {
		return err
	}
	_, err := backend.Ensure(configs.CompletedAnimePath)
	return err
}

// queueHeldForLibrary is on while the search queue's worker holds back for the library: it logs once
// per absence, not on every look (decisions/284).
var queueHeldForLibrary atomic.Bool

// heldForLibrary reports a queued search refused by the library gate: the library went after the
// worker's look (the search may have waited for a check). Its entry is left due and charged nothing,
// as at the look; the worker's one log line covers it (decisions/284).
func heldForLibrary(err error) bool {
	if !errors.Is(err, ErrLibraryUnavailable) {
		return false
	}
	noteQueueLibrary(err)
	return true
}

// noteQueueLibrary logs the worker's first look that finds the library unavailable, and re-arms
// once a look finds it again. The user was told by the check's alert; this is the log's one line.
func noteQueueLibrary(err error) {
	if err == nil {
		queueHeldForLibrary.Store(false)
		return
	}
	if !queueHeldForLibrary.Swap(true) {
		logger.Logger.Warn().Err(err).
			Msg("Search queue: the library folder is unavailable; its searches and the found files wait until it is back")
	}
}
