# 247. A torrent that errors after it finished is left stopped with its files and records, never dropped as a failed download

**Location:** `internal/daemon/helpers.go` — `HandleTorrentFailure` (the early return after the
deleted-file one) and `finishedTorrent`. Pinned by
`TestHandleTorrentFailure_LeavesAFinishedTorrentAlone`,
`TestHandleTorrentFailure_LeavesAFinishedPlacementAlone` and
`TestHandleTorrentFailure_ForgetsAFailedOPEDTorrent` (an unfinished one still loses its record).

**What it looks like:** a torrent qBittorrent stopped with an error stays in qBittorrent, stopped,
and nothing retries it — the "log only" that
[#24](024-a-failed-torrent-is-dropped-from-the-session-and.md) says leaves an episode silently
undownloaded forever.

**Why it's right:** #24 is about a download that failed: dropping it makes the next pass re-add it,
and the bytes already there are kept for the re-add to resume from. A torrent that finished has
nothing left to download: its files are whole in the library, and an error now (a read error while
seeding, a drive hiccup, files qBittorrent can't see) is about seeding. Treating it as a failed
download lost the user's files three ways (review of 2026-12-07):

- **OP/ED and book torrents** have no episode record: `HandleTorrentFailure` drops their `op_ed` or
  `book_downloads` record ([#211](211-a-finished-animes-creditless-openings-and-endings.md),
  [#231](231-a-book-torrent-follows-the-oped-pattern-and-lands.md)), so nothing re-adds them, and
  the orphan sweep deleted the finished files an hour later.
- **A path map that disagrees with the app** (`qbittorrent_path_map`): qBittorrent reports the
  finished torrent's files missing while the app sees them, so the deleted-file early return of
  [#139](139-a-direct-mode-file-deleted-outside-the-app-is.md) doesn't apply. Dropped and re-added,
  the torrent rechecked to zero pieces, stalled or failed again, and that drop deleted the intact
  library files.
- **An episode** came back through a re-add and a full recheck at best.

"Finished" is qBittorrent's complete **or** the placement's `Completed` (set at organize, or at
planning for files adopted from disk, [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md))
while qBittorrent is not fetching the torrent (stopped, or gone from its list): qBittorrent stops
counting a finished torrent complete when it can't see its files, and the placement still says it
finished. Two cases are a download again:

- **A re-add of a hash that once finished** (after a delete with `keep_data`, or a release under
  [#119](119-disable-seeding-means-no-upload-at-all-and-a.md)) keeps its placement, `Completed`
  included ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md)). While qBittorrent
  downloads it or fetches its metadata it is trying, so a stall there is dropped like any stall
  ([#94](094-a-stalled-torrent-is-dropped-through-the-failure.md)), its files kept by the
  metadata rule of #24. Pinned by `TestHandleTorrentFailure_DropsAStalledReAddOfAFinishedHash`.
- **A placement reopened** by "Redownload missing files" or a file ticked again is not `Completed`
  while it downloads. One window is read as finished anyway: right after the reopen, until
  qBittorrent takes the recheck (at most `qbitRecheckGrace`), it still reports its old complete
  state ([#140](140-redownloading-missing-files-adds-the-same-torrent.md)), and an error then
  leaves the torrent stopped instead of dropping it. That errs toward keeping the files; the user
  starts it again.

What stays: the torrent, stopped with its error in Downloads, its files, its placement and every
record. No `download_failed` (nothing failed to download), no drop count. The user starts it again
from Downloads, or removes it.

**Don't "fix" by:** dropping a finished torrent "so the next pass re-adds and rechecks it" (the
three losses above); forgetting the OP/ED or book record of a finished torrent on an error;
reading "finished" from qBittorrent's progress alone (the path-map case reports it incomplete), or
from the placement alone (a stalled re-add of a finished hash would never be dropped);
restarting it automatically (an error that repeats would loop, and qBittorrent may start writing
files it can't see again where it thinks they are).
