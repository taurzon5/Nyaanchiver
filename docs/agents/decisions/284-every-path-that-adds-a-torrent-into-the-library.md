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
batch redownload handlers before they delete. Pinned by `TestLibraryReady_IsTheChecksGate`,
`TestDownloadActions_RefuseALibraryThatIsMissing`,
`TestSearchQueueStep_HoldsBackWhileTheLibraryIsMissing`,
`TestRunQueuedSearch_LibraryGoneSinceTheLookLeavesTheEntryDue` (`internal/daemon/library_gate_test.go`)
and `TestDownloadActions_LibraryUnavailableIs409` (`internal/api/library_unavailable_test.go`).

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
  system disk. The book entries of the shared search queue keep running while the library is away.
- **The incomplete folder keeps its own guard.** A staged torrent whose incomplete folder is
  missing is already held back (`guardStaging`,
  [#141](141-staged-downloads-are-copied-into-the-library-while.md)); this gate is the library's.

**Limits, accepted:**

- This holds back new torrents only. A torrent already added into the library, downloading or
  queued in qBittorrent when the drive goes, is not stopped by the app: `guardStaging`
  ([#141](141-staged-downloads-are-copied-into-the-library-while.md)) holds back a torrent whose
  incomplete folder or download root is missing, never one whose folder is the library, and
  qBittorrent creates a missing download folder when it can write the parent. Not fixed here.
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
