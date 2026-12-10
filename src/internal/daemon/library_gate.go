package daemon

import (
	"errors"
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
func LibraryReady(configs *files.Config, backend torrents.TorrentBackend) error {
	onRecord := backend != nil && backend.LibraryOnRecord()
	if err := files.CheckWritable(configs.CompletedAnimePath, !onRecord); err != nil {
		return &libraryGateError{err: err}
	}
	return nil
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
