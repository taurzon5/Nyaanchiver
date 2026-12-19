# 140. Redownloading missing files rechecks the same torrent in place and no completion counts until qBittorrent took the recheck

**Location:** `internal/torrents/qbittorrent.go` — `QBitBackend.RedownloadPlacement(hash)` (clears
the torrent's download path, `placementStore.reopen`, marks `recheckFirst` and `reopened`),
`applyPlacement` (renames the missing files to `.part`, rechecks, starts), `eventsLocked` (the
`reopened` grace, `qbitRecheckGrace`), the settled check in `FinalizePlacement`;
`internal/torrents/placement.go` — `placementStore.reopen` (clears `Completed` and
`IncompleteRoot`); `internal/daemon/placement.go` — `RedownloadMissingFiles`. Pinned by
`TestQBit_RedownloadRechecksAndStarts`,
`TestRedownloadMissingFiles_PicksTheTorrentsWithMissingFiles`,
`TestRedownloadMissingFiles_SkipsWhatDoesNotFit`, `TestHandleTorrentsRedownloadMissing` and
`TestTorrentsRedownloadMissing` (CLI).

**What it looks like:** "fetch the deleted files again" is a recheck and a start of the same
torrent, but the backend then ignores the torrent's complete state for a while, and the finish step
refuses to rename anything even though qBittorrent says the torrent is complete.

**Why it's right:** the bulk "Redownload missing files" is the user's way out of
[#139](139-a-direct-mode-file-deleted-outside-the-app-is.md) (POST
`/api/v1/torrents/redownload-missing`, CLI `torrents redownload-missing`, and a dialog in Downloads
listing every torrent with missing files, all ticked, where the user unticks the ones to leave
alone).

- **A recheck, in place.** `RedownloadPlacement` reopens the placement (`Completed` off), and the
  next poll's `applyPlacement` gives the missing files their `.part` names again (when the
  placement uses part files; the whole ones keep their final names), rechecks and starts the
  torrent. qBittorrent's recheck reads the disk again, so it keeps what is there and downloads only
  what is gone. The added time and upload stats survive.
- **Always in place, incomplete folder or not.** `reopen` clears `IncompleteRoot` and the backend
  clears the torrent's download path before the recheck makes it incomplete. qBittorrent keeps a
  torrent's files in one place: a download path set while it is incomplete would move every file
  of it, the whole ones too, out of the library and back (measured on 5.3.0,
  [#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md)).
- **Settled before it counts.** Right after the reopen, qBittorrent still reports the old complete
  state until it takes the recheck. Until it shows the torrent incomplete or checking (or
  `qbitRecheckGrace` passes), that state is not a completion: `eventsLocked` fires no `onComplete`,
  and `FinalizePlacement` refuses a reopened torrent, as it refuses one that is not complete, is
  checking or is moving. Otherwise a still-missing `.part` could get its final name and organize
  would record a file that isn't there. Organize retries.
- **The queue still holds them.** A replaced library folder can mean hundreds of torrents in one
  click; each is started through qBittorrent, whose queue makes them wait for its download slots
  ([#144](144-with-qbittorrent-the-apps-torrents-never-have-a.md)). The app has no queue of its own
  any more ([#41](041-the-download-queue-holds-every-incomplete-torrent.md)). The CLI command has no
  `--yes`: nothing is deleted ([#104](104-yes-is-a-cli-gate-the-api-keeps-its-query-defaults.md)).
- **The disk guard counts what is still to be written**
  ([#101](101-the-disk-guard-counts-what-the-queue-still-has-to.md)), plus each started torrent's
  missing bytes, on the torrent's own download root. A torrent that doesn't fit is skipped, keeps
  its `Completed` placement (nothing fetches its file) and is counted in `skipped_no_space`.

This replaces the built-in client's way (until 2026-11-27): rain trusted its stale bitfield across
a stop and `Verify()`, so the torrent was removed and added back from its own `.torrent` bytes, and
the app's queue enforced the limit after each add. Both went with that client.

**Don't "fix" by:** removing and re-adding the torrent (loses its stats, and qBittorrent's recheck
does the job); keeping the incomplete folder for a redownload (moves the whole torrent out of the
library and back); dropping the `reopened` mark or the settled check in `FinalizePlacement`;
letting the bulk action run on its own (a pass, the swap check). It is the user's click, and
#139's "nothing else" still holds otherwise.

**Amendment (see [#289](289-a-stopped-torrent-is-started-before-qbittorrent.md)):** "a recheck and a start" is sent as a start, then a recheck: a
recheck of a stopped torrent stops it again once the check ends on qBittorrent 5.3.0, and a start
sent after it is lost. The `missingFiles` torrent this entry redownloads ran on after either order
(measured 2026-12-10).
