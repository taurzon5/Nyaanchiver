# 24. A failed torrent is dropped from qBittorrent and re-added by the next pass — no blacklist

**Location:** `internal/daemon/helpers.go` — `HandleTorrentFailure`; wired as the `onFailed`
callback in `cmd/daemon/main.go`; `internal/torrents/qbittorrent.go` (`stopError`, `Remove`);
`internal/daemon/placement.go` (`pruneOrphanPlacements`).

**What it looks like:** When qBittorrent stops a torrent with an error, we fire the
`download_failed` webhook and then **remove the torrent from qBittorrent** (`Remove`, with the
files kept when there is progress). Since nothing records that the hash failed, the very next
verification pass finds the episode missing from the client and re-adds the same magnet. For a
torrent that is genuinely dead (no seeds at all) this is an unbounded re-add loop, one attempt per
`check_interval`. That looks like a bug we forgot to guard.

**Why it's right:** The alternative is worse. qBittorrent leaves a failed torrent in its list,
stopped, and never restarts it. If we only logged, `episodeInTorrents` (`daemon/helpers.go`)
would keep seeing the hash and the daemon would believe the episode was downloaded — forever. No
retry, no organize, no notification, and the episode silently never reaches the library. Dropping
the torrent converts a permanent silent failure into an automatic retry that reuses the machinery
already in place (the loop re-searches Nyaa and may pick a *different*, healthier release the
second time). `EpisodeRetryLimit` does not bound this, because it resets each pass.

**Cost of the accepted risk:** a dead torrent costs one Nyaa search plus one magnet add per
`check_interval` — cheap, visible in the logs, and the `download_failed` webhook goes out once per
(episode, torrent) ([#128](128-download-failed-reports-a-real-failure-once-per.md)).

**The re-add RESUMES, it does not start over (2026-09-07).** Always deleting the data on a failure
cost a 90 GiB pack at 90% the whole download for a transient error. `keepData` is
**conditional**, only with `PiecesHave > 0`: a placed torrent removed with `keepData` keeps its
placement ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md)), so the next pass's
re-add of the same hash gets the same file map and qBittorrent checks the files already there.
Zero progress has nothing to recover: the files are deleted with the placement, so they don't
become junk in the library when the retry lands on another infohash. A partial download kept and
then never re-added (the episode came from another release) is deleted by the orphan sweep
(`pruneOrphanPlacements`, end of every pass), which also forgets the placement. A `Kept` placement
holds the user's files ([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)): a removal
of a torrent that never got its metadata this time deletes nothing. The unfinished downloads of
the built-in client that `RetireRain` dropped have `Kept` placements for this reason
([#21](021-embedded-torrent-client-hardlink-into-library.md)).

**Zero pieces counts only once qBittorrent has the metadata (2026-12-07).** The re-add of a kept
partial download is a magnet that waits for its metadata with zero pieces. When that stalls too,
`PiecesHave == 0` read as "nothing to recover" and the second drop deleted the 90% the first one
kept. Before the metadata (`PiecesTotal == 0`), or for a torrent already gone from the list,
qBittorrent can't tell, so the disk answers: `keepData` is true when any wanted file of the
placement is on disk under any name it can have (`placedDataOnDisk`). After the metadata, zero
pieces is qBittorrent's checked answer and the files go, as before.

**Four failures are NOT dropped** (`HandleTorrentFailure` returns early: log only, no drop, no
webhook), because a re-add would undo what the user wants or fail the same way:

- a finished torrent whose library file is gone (deleted outside the app, or the library folder
  was replaced): qBittorrent reports `missingFiles`, `stopError` returns `ErrPlacedFileMissing`,
  and dropping it would make the next pass re-add the hash, which is the re-download the user
  ruled out ([#139](139-a-direct-mode-file-deleted-outside-the-app-is.md));
- `ErrIncompleteFolderUnavailable`: its incomplete folder's drive is gone; the torrent waits and is
  started again once the folder is back
  ([#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md));
- `ErrDownloadRootUnavailable`: the same for a download root's drive, or the library's for a
  torrent in the library ([#154](154-several-download-roots-each-placement-records-its.md), [#284](284-every-path-that-adds-a-torrent-into-the-library.md);
  qBittorrent's `guardStaging`), except that a finished torrent qBittorrent had already stopped is
  not started again: it may be one whose file the user deleted;
- a torrent that had finished (qBittorrent's complete, or its placement `Completed`): an error now
  is about seeding, not a failed download, and it keeps its files and every record
  ([#247](247-a-torrent-that-errors-after-it-finished-is-left.md)).

**Don't "fix" by:** adding a speculative per-hash blacklist with a TTL. That is the correct fix
*if* the re-add churn is ever observed to be a real problem, but it introduces new state to
persist, expire, and expose in the UI (otherwise a permanently blacklisted episode becomes the new
silent failure). Build it against a real report, not preemptively. Also don't go back to log-only
in `onFailed` for any other failure; don't make `keepData` a fixed `true` (zero-progress files
become permanent junk) or a fixed `false` (a transient error costs the whole download).

**Amendment (see [#208](208-find-again-keeps-the-old-release-until-the-new-one.md)):** one failed torrent is not re-added: a release Find again took in place of
another. `HandleTorrentFailure` writes the replaced records back (after the webhook and the drop
count, which read the failed torrent's own records), so the episodes are on their old torrents again
and the next pass finds nothing missing.

**Amendment (see [#211](211-a-finished-animes-creditless-openings-and-endings.md)):** a failed OP/ED torrent (creditless openings and endings, which have no
episode record) is not re-added by the next pass: `HandleTorrentFailure` also calls
`forgetFailedOPED`, which drops its `op_ed.json` record and makes the anime's OP/ED search wait a
week. The `keepData` rule above still applies, but nothing re-adds it within the hour, so the
orphan sweep deletes the partial data then.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** a replaced library folder (no marker) is held: its finished torrents stop with
`ErrDownloadRootUnavailable`, not `ErrPlacedFileMissing`, until the user adopts it; after the
adoption, missing files read as `ErrPlacedFileMissing` again.
