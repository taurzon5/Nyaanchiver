# 284. Every path that adds a torrent into the library runs the check's library gate first

**Location:** `internal/daemon/library_gate.go` — `LibraryReady` (the gate, which
`AnimeVerification` runs too), `readyToAdd` (the gate, then `Ensure`), `ErrLibraryUnavailable`
and `libraryGateError`, `noteQueueLibrary`, `heldForLibrary` (used by `runQueuedSearch` and
`runQueuedOPEDSearch`). Its callers: `ManualDownloadEpisode`,
`ManualDownloadEpisodeWithMagnet`, `ManualDownloadAnimeWithMagnet` (`manual_download.go`),
`findEpisodeNow` and `FindAgainAnimeNow` (`findagain.go`), `acceptPack` (`review.go`),
`DownloadStandaloneAnime` and `DownloadStandaloneAnimeWithMagnet` (`standalone.go`), `searchOPED`
(`oped.go`), `searchOneAnime` and `searchQueueStep` (`searchqueue.go`), `RedownloadMissingFiles`
(`placement.go`). `internal/api/responses.go` — `JSONDownloadError`'s 409 `LIBRARY_UNAVAILABLE`;
`internal/api/endpoint_episode_actions.go` — `libraryReadyFor`, run by the Redownload, Replace and
batch redownload handlers before they delete. `internal/torrents/placement.go` —
`Placement.missingFolder(library, libraryAway)`; `internal/torrents/qbittorrent.go` — `guardStaging`,
`applyPlacement` and `stopError(t, library, libraryAway)`, which hold a torrent already in the library;
`internal/daemon/placement.go` — `resumeTorrentsWaitingForStaging`, which restarts only torrents
waiting on the incomplete folder; `internal/daemon/books_download.go` — `noBooksFolder`, `noBooksFolderFor` and `booksFoldersGone`;
`internal/daemon/placement.go` — `PlacedFolderGone`, read by `handleTorrents`
(`internal/api/endpoint_torrents.go`), `RedownloadMissingFiles` and `releaseMovedByShoko`. Pinned by `TestLibraryReady_IsTheChecksGate`,
`TestDownloadActions_RefuseALibraryThatIsMissing`,
`TestSearchQueueStep_HoldsBackWhileTheLibraryIsMissing`,
`TestRunQueuedSearch_LibraryGoneSinceTheLookLeavesTheEntryDue` (`internal/daemon/library_gate_test.go`)
and `TestDownloadActions_LibraryUnavailableIs409` (`internal/api/library_unavailable_test.go`),
`TestQBit_TorrentInTheLibraryWaitsForItAndRestarts` and
`TestQBit_AFinishedTorrentWithDeletedFilesIsNotRestartedWhenTheLibraryIsBack`
(`internal/torrents/qbittorrent_test.go`),
`TestResumeTorrentsWaitingForStaging_LeavesAFinishedTorrentOfAFolderThatCameBack`
(`internal/daemon/staging_test.go`) and
`TestDownloadBook_BooksFolderGoneSaysSo` (`internal/daemon/books_download_test.go`).

**What it looks like:** every download action checks the library folder before it adds anything,
though the check already stops on a library that isn't there and qBittorrent would create the
folder by itself. A Download click with the drive away answers 409 instead of trying, and the
search queue sits still with entries due.

**Why it's right:** [#276](276-a-library-on-record-that-is-missing-stops-the.md) stopped the check
from creating a library on record that is missing, but only the check. The search queue's worker,
Download, Redownload, Replace, Find again, Get now, Download now, the review accept, OP/ED, the
found files' adoptions and Redownload missing files all connected (`Ensure`) and added torrents
with no library check. With the drive away, qBittorrent created the library folder under the empty
mount point, on the system disk; the next check found a folder without the marker, a swap
([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)), and cleared every record's library
paths. The same gate now stands in front of all of them, in one function, so a change to the gate
reaches every path.

- **The check's gate, not a copy.** Missing while on record (`files.ErrLibraryMissing`) or not
  writable: refused. Not on record (a first run, or no backend to ask): created, as the check does.
  A full disk passes ([#26](026-the-hardlink-probe-runs-on-every-verification-pass.md)). The
  probe file is written now and then, `access(2)` in between
  ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)), so a gate per action costs
  nothing on the disk.
- **A user action is refused with its reason.** The error is `ErrLibraryUnavailable` with the
  gate's own message (which folder, "is its drive mounted?"); `libraryGateError` keeps that message
  as it is and answers `errors.Is` for both the sentinel and the `files` error. `JSONDownloadError`
  answers 409 `LIBRARY_UNAVAILABLE`, as for `INSUFFICIENT_DISK_SPACE`: the cause is known and the
  user can act on it. Each caller keeps its contract: the web UI shows the message in its error
  toast, without the Report link a 5xx gets; the CLI prints `Error: <message>` and exits 1, and
  `--json` gives `{"error":{"code":"LIBRARY_UNAVAILABLE",…}}`.
- **Before anything is deleted.** Redownload, Replace (an episode or the anime) and the batch
  redownload delete the current download before they add the new one. They run the gate first
  (`libraryReadyFor`), or the refused download would leave the episode with nothing.
  `RedownloadMissingFiles` runs it too: with the drive away every file in the library reads as
  missing, and all of them would download again onto the system disk.
- **What the check would stop is held, whatever its folder.** The gate is the check's, and the
  check stops whole on it: an anime torrent bound for another download root
  ([#154](154-several-download-roots-each-placement-records-its.md)), or a found file adopted where
  it lies outside the library ([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)), waits
  too. They write records only the check organizes, follows and cleans, and it isn't running; a
  gate per target folder would be a second rule to keep in step with the check's.
- **The search queue's worker waits quietly.** It runs the gate at each look (`searchQueueStep`).
  Refused, it skips the found files' work and the anime and OP/ED entries: they stay due, charged
  nothing (no budget, no `queueErrorWait`), and the worker looks again within a minute; the first
  look that finds the library runs them. A library that goes after the look (the search may wait
  out a check) is refused by the search's own gate (`readyToAdd`), and `heldForLibrary` leaves that
  entry the same way. A found-file adoption waits for a check too (`adoptFound` takes the check
  lock): it runs `LibraryReady` after the lock, and refused it records nothing, the matched files
  stay waiting and are read against that candidate again once the library is back
  (`TestFoundStep_AnAdoptionWaitsWhileTheLibraryIsMissing`). One log line per absence (`noteQueueLibrary`): the user was told once by the
  check's `library_missing` alert ([#127](127-a-state-alert-fires-on-the-edge-and-remembers-it.md)).
- **Books are not gated by the library.** Their torrents go to the books folders, never into the
  library, their own check (`BookVerification`) runs after an anime check that stopped, and a books
  folder already has its own gate: `bookRootOrder` leaves out one that isn't
  there (an unmounted drive), as `availableRoots` does for the other download roots
  ([#154](154-several-download-roots-each-placement-records-its.md)), and with none left the add is
  `ErrNoBooksFolder` (409 `NO_BOOKS_FOLDER`), so a missing books folder is never created on the
  system disk. With books folders set but none there, the error still answers
  `errors.Is(ErrNoBooksFolder)` (same 409) but its message names the folders and asks whether
  their drive is mounted (`booksFoldersGone`), instead of asking for a books folder to be added. The book entries of the shared search queue keep running while the library is away.
- **The incomplete folder keeps its own guard.** A staged torrent whose incomplete folder is
  missing is already held back (`guardStaging`,
  [#141](141-staged-downloads-are-copied-into-the-library-while.md)); this gate is the library's.
- **A torrent already in the library is held by the poll.** The gate stops new torrents; one
  already added, downloading or queued when the drive goes, would make qBittorrent create the
  library under the empty mount point. `Placement.missingFolder` counts the library as the folder of
  a placement without a download root of its own, away when it isn't there or isn't the library on
  record (`libraryAway`, [#290](290-a-library-folder-that-isnt-the-library-on-record.md)), so `guardStaging` stops it and
  `applyPlacement` doesn't start it, as for a missing download root (#154), and both start it once
  the library is back. A finished one that qBittorrent reports with missing files gets
  `ErrDownloadRootUnavailable` from `stopError`, not `ErrPlacedFileMissing`: the failure handler
  then logs that it waits for its folder, not that the user deleted its files. Once the folder is
  back, the poll starts and rechecks ([#289](289-a-stopped-torrent-is-started-before-qbittorrent.md)) the torrents it stopped itself, finished or not (a seeding one
  is stopped before qBittorrent notices anything), and the unfinished ones it saw fail. A finished
  one qBittorrent had already stopped is restarted by neither the poll nor the check
  (`resumeTorrentsWaitingForStaging` restarts only torrents waiting on the incomplete folder): it
  may be one whose file the user deleted, and a start would download that file again
  ([#139](139-a-direct-mode-file-deleted-outside-the-app-is.md)), so it stays stopped until it is
  started by hand, as any finished torrent that failed
  ([#247](247-a-torrent-that-errors-after-it-finished-is-left.md))
  (`TestQBit_AFinishedTorrentWithDeletedFilesIsNotRestartedWhenTheLibraryIsBack`). This holds for a
  download root's finished torrents too: the check used to restart them.
- **Out of reach is not deleted.** With the drive away every finished file reads as missing.
  `PlacedFolderGone` (its download root isn't there, or, for a placement without one, the library is
  away: not there or not the library on record)
  keeps that from reading as the user's deletion: Downloads sets no `files_missing` (no "File not
  found", no redownload offer), `RedownloadMissingFiles` skips the torrent (a download root isn't
  behind this gate), and `releaseMovedByShoko` doesn't take it for one Shoko moved, which would
  release it from qBittorrent with its files still on that drive
  (`TestHandleTorrentsDoesNotFlagFilesWhoseLibraryIsAway`,
  `TestReleaseMovedByShoko_LeavesATorrentWhoseFolderIsAway`). Organize keeps reading the files as
  missing: it leaves the torrent alone and runs again once the drive is back.

**Limits, accepted:**

- **A qBittorrent that can write the mount point.** Measured on 5.3.0 (2026-12-10, the live test's
  containers): a qBittorrent whose user can write the folder above the library (a mount point it
  owns, root in a container) recreates the library at the next write of a downloading torrent,
  within a second, before any poll sees it gone. That folder has no marker: it is held
  ([#290](290-a-library-folder-that-isnt-the-library-on-record.md)), so the poll stops the torrents in it and the check stops instead of reading it
  as a swap. What the torrents wrote in that second stays in the stray folder on the system disk
  until the drive is mounted over it (`TestQBitLiveLibraryDriveAway`, phase 3).
- A library that is the mount point itself (it exists, empty, with the drive away) is not seen as
  missing, as in #276.
- A finished torrent that qBittorrent stopped because its drive went, before the poll stopped it
  (one poll), is not restarted either: it stays stopped until started by hand.
- A file the user deletes from a seeding torrent that qBittorrent hasn't noticed yet, just before
  the drive goes, is downloaded again: the poll stopped a running torrent, and its start and recheck
  once the folder is back fetch what is missing. The same was already true of a download root.
- A refused action may have taken its first, harmless steps, as for any other failed download:
  Download lifts the episode's block, and an add with "Download now" tracks the anime first.
- A books folder, or another download root, that is there but not writable is not checked; nor is
  one that is the mount point itself (it exists, empty, with the drive away), as for the library in
  #276.
- While the library is away the worker looks every minute: a `stat` and an `access(2)` each time.

**Don't "fix" by:**
- A bare `Ensure` on a path that adds a torrent into the library: use `readyToAdd`, or a missing
  library is created on the system disk again.
- Moving the gate into `addAndPrioritize` or the backend's `Add`: the Nyaa searches, the episode
  deletions of Redownload and Replace, and the search budget all come before them.
- Rescheduling the held queue entries with `queueErrorWait`, or logging each look: a drive away for
  a day would push every entry back and fill the log; nothing ran, so nothing is charged.
- Gating the book entries on the library: books never go into it, and their folders have their own
  gate.
- Wrapping with `fmt.Errorf("%w: %w", ErrLibraryUnavailable, err)`: the message would say "the
  library folder" twice before it says which one.

**Amendment (see [#295](295-books-folders-are-set-apart-from-anime-each-taking.md)):** a books folder can take one kind of book, so the same 409
`NO_BOOKS_FOLDER` has a third message: "no books folder takes light novels" (or manga) when books
folders are set but none takes the release's kind (`noBooksFolderFor`). The other two hold, per
kind: none set at all asks for one, and the kind's folders all away name them with "is its drive
mounted?".
