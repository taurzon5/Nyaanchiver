# 29. Startup reconciliation keys off empty `LibraryPaths`, not off the library file missing from disk

**Location:** `internal/daemon/verification.go` — `reconcileLibrary`, called at the top of every
verification pass. Pinned by `TestReconcileLibrary_Marker` in `internal/daemon/orchestration_test.go`.

**What it looks like:** Reconciliation decides whether an episode still needs organizing by looking
only at the **record** (`LibraryPaths` empty → enqueue `JobOrganize`). It never stats the paths, so
a record whose `LibraryPaths` point at files the user has since deleted is treated as already
organized and skipped. The original embedded-client design specified the opposite — check whether
the library file exists on disk — so this reads like an unfinished implementation.

**Why it's right:** Statting the paths would turn every pass into a repair loop that **resurrects
files the user deleted on purpose**. Deleting from the library is a legitimate user action (pruning
something they no longer want, or freeing space), and a disk-based check would fetch the file
again on the next pass, every pass, forever, with no way to opt out short of deleting the episode
record too. The record is the daemon's own statement of "I have organized this"; the disk belongs
to the user. Keeping them separate means reconciliation only ever fixes work the daemon failed to
finish (a crash between torrent completion and organize, or the app reconnecting to qBittorrent
before `JobOrganize` ran), which is exactly its purpose.

The deviation is intentional and better than the design. It is also what makes reconciliation
idempotent and cheap: `EnqueueOrganize` dedupes by hash, so three consecutive passes over the same
unorganized torrent produce one job.

The library file is the torrent's own data ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md)),
so qBittorrent itself notices a file the user deleted: it reports the torrent `missingFiles`,
`stopError` reads that as `ErrPlacedFileMissing` for a finished placement, the torrent stays
stopped (`HandleTorrentFailure` neither drops nor re-adds it,
[#24](024-a-failed-torrent-is-dropped-from-the-session-and.md)) and its row in Downloads says the
files are missing — a warning, nothing else, until the user picks "Redownload missing files"
([#139](139-a-direct-mode-file-deleted-outside-the-app-is.md),
[#140](140-redownloading-missing-files-adds-the-same-torrent.md)). Organize of such a torrent
records nothing (`PlacedFilesMissing`). A record from hardlink mode (removed on 2026-11-27) has no
torrent left, so a library file deleted by hand simply stays deleted. Reconciliation itself is
unchanged: it still keys off empty `LibraryPaths`.

**Don't "fix" by:** adding a `Stat` on `LibraryPaths` to "detect" missing library files, or clearing
`LibraryPaths` when the paths no longer resolve — both reintroduce the resurrection loop. A user who
wants the file back should redownload or replace the episode, which resets `LibraryPaths` through
the merge in [#27](027-saveepisodestofile-merges-by-hand-it-uses-neither.md), or use "Redownload
missing files".

**One exception, see [#34](034-a-download-folder-swap-is-detected-by-a-dual.md):** when the *entire
library* is detected as swapped (a folder at its path without its marker: replaced, or recreated
after a move or the trash; a folder that is just missing is no swap,
[#276](276-a-library-on-record-that-is-missing-stops-the.md)), `clearLibraryPathsAfterRootSwap`
wipes the records once. That is a different event from a per-file deletion and is edge-triggered,
so it cannot become the loop this decision guards against.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** a library folder without its marker is no longer "detected as swapped" and wiped on its
own: it is held (the check stops, downloads are refused) until the user makes it the new library;
only then are the records' library paths cleared, as described here.
