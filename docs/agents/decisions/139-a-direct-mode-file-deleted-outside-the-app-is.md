# 139. A direct-mode file deleted outside the app is reported and not downloaded again on its own

**Location:** `internal/torrents/qbittorrent.go` — `QBitBackend.stopError` (qBittorrent's
`missingFiles` on a `Completed` placement is `ErrPlacedFileMissing`), `FinalizePlacement` (marks
the placement `Completed`); `internal/torrents/placement.go` — `ErrPlacedFileMissing`;
`internal/daemon/helpers.go` — the early return in `HandleTorrentFailure`; `internal/daemon/jobs.go`
— the early return in `organizeTorrent`; `internal/daemon/verification.go` — `libraryMissingItem`;
`internal/daemon/placement.go` — `PlacedFilesMissing`, `RedownloadMissingFiles`;
`internal/api/endpoint_torrents.go` — `TorrentResponse.FilesMissing`,
`handleTorrentsRedownloadMissing`; frontend `routes/Downloads.svelte` (the note on the torrent row,
the "Redownload missing files" strip) and `components/RedownloadMissingDialog.svelte`.
Pinned by `TestQBit_MissingFilesOfAFinishedPlacement`,
`TestHandleTorrentFailure_LeavesADeletedFilesTorrentAlone`,
`TestOrganizeTorrent_LeavesAFinishedTorrentWithMissingFilesAlone`,
`TestPlacedFilesMissing_CoversEveryFile`, `TestLibraryMissingItem_NamesTheWayBack` and
`TestHandleTorrentsFlagsADeletedLibraryFile`.

**What it looks like:** a finished torrent that is missing its file is left stopped with an error.
The failure handler sees the error and does nothing: no drop, no re-add, no `download_failed`.
The only warning is one quiet line on that torrent's row in Downloads; getting the file back is
the user's click.

**Why it's right:** the library file **is** the torrent's data (every torrent is placed in the
library, [#136](136-direct-mode-places-a-torrent-before-the-add-and.md)). When the user deletes an
episode outside the app — from Jellyfin, a file manager — the client finds the file missing, and
anything that rechecks, re-adds or restarts the torrent downloads it again: the episode the user
just deleted comes back. The user's rule (2026-11-23): **show a warning for the missing file,
nothing else.** (The rule was first built on the built-in client, whose storage refused to
recreate the file; qBittorrent stops such a torrent in `missingFiles` by itself, and the app only
has to leave it there.)

- **No re-download.** `stopError` reads `missingFiles` on a placement marked `Completed` as
  `ErrPlacedFileMissing`. `Completed` is set at organize (`FinalizePlacement`) for both
  `incomplete_files` values, so "missing" before completion is still the normal "not written yet",
  reported as a plain error.
- **No other action.** `HandleTorrentFailure` returns early for a finished placement with a missing
  file (any of its files, `PlacedFilesMissing` — a deleted subtitle counts too): dropping it would
  make the next pass re-add the hash (the record points at it), which is the re-download again by
  another road; a `download_failed` webhook would be the "something else". The episode's records
  stay, so the pass doesn't see it as missing either.
- **The warning, on the torrent itself, and minor.** `GET /torrents` sets `files_missing` on a
  finished placement missing any of its files, and the torrent's row in Downloads shows one muted
  line, "File not found". The user asked for it there and for no major warning: no report problem,
  no banner, no webhook. A report problem was tried first and dropped — it also fed
  `episode_stuck`, the "something else". The strip above the list (a count and the "Redownload
  missing files" button, muted like the toolbar, not alert-coloured) is the action, not a second
  warning.
- **The way out is the app.** Deleting or redownloading the episode from the web UI or CLI goes
  through the torrent: the removal tolerates the missing file and forgets the placement. Or
  "Redownload missing files" ([#140](140-redownloading-missing-files-adds-the-same-torrent.md))
  fetches the files again into the same paths, for the torrents the user leaves ticked in its
  dialog (all ticked at first). It is the user's click, never automatic, so "nothing else" holds.

**A replaced or vanished library folder is the same case.** The swap check
([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)) clears the records' `LibraryPaths` and
fires `library_missing`; the finished torrents stop on their missing files, and `organizeTorrent`
returns early for a placement whose files are missing — no LibraryPaths written back, no
`download_completed` for files that don't exist. Once the files are back where the placement says,
organize records the paths again.

**Known limits:** a pack is one torrent, so one deleted file flags (and stops) the whole pack's
row.

**Amendment (see [#165](165-a-torrents-files-are-chosen-with-qbittorrents-file.md)):** a file the user ticks again on a finished torrent reopens the
placement first (`WantPlacedFiles`; like `RedownloadPlacement`, without the recheck): the file
downloads as ".part" and the placement is not `Completed` meanwhile, so it never reads as "File not
found" or shows in the redownload dialog while it downloads. It sets the `reopened` mark too, so
the old complete state neither fires onComplete nor lets the finish step rename the new ".part"
before qBittorrent shows the torrent incomplete (#140).

**Amendment (see [#153](153-a-packs-episodes-already-in-shoko-are-removed-for.md)):** a file marked `Skipped` (an episode of a pack removed because the
user has it in Shoko, or one the user unticked) is gone on purpose. `PlacedFilesMissing` doesn't
count it, and qBittorrent never writes it (priority 0). Otherwise the failure handler, which reads
`PlacedFilesMissing`, would read the pack as a deleted library file.

**Don't "fix" by:** rechecking or restarting the stopped torrent "so it keeps seeding" (that is the
re-download); dropping or re-adding it in `HandleTorrentFailure`; raising the warning anywhere
louder (a report problem, a banner, `download_failed`, `episode_stuck`); deleting the episode's
records automatically; running "Redownload missing files" on its own (a pass, the swap check).

**Amendment (see [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)):** a placement adopted from files on disk is `Completed` when it is planned
(`applyPlacement`, `FakeBackend.PlaceFiles`), not at organize: the files are whole already, so a
missing one is already "deleted outside the app" and gets this entry's warning.

**Amendment (see [#276](276-a-library-on-record-that-is-missing-stops-the.md)):** "a replaced or
vanished library folder" above now holds for a **replaced** one only: a folder at the library's path
without its marker goes through the swap check as described. A library on record whose folder is
**missing** (an unmounted drive, a folder moved away) is no swap and clears nothing: the check stops
before it connects, and `library_missing` goes out once from the check (`trackLibraryGone`), until
the folder is back.

**Amendment (see [#284](284-every-path-that-adds-a-torrent-into-the-library.md)):** "`stopError` reads `missingFiles` on a placement marked
`Completed` as `ErrPlacedFileMissing`" holds while the torrent's folder is there. With its download
root or the library gone (an unmounted drive) it is `ErrDownloadRootUnavailable`, and the torrent
waits for its folder. The rule here still holds when the folder comes back: neither qBittorrent's
poll nor the check restarts a finished torrent qBittorrent had already stopped, so a file the user
deleted is not downloaded again by that road. A seeding torrent the poll stopped itself is
started and rechecked ([#289](289-a-stopped-torrent-is-started-before-qbittorrent.md)), which fetches a file deleted just before the drive went that qBittorrent
had not noticed yet (a limit of #284).
The torrent's row is not flagged "File not found" either while its download folder or the library
is away, and Redownload missing files skips it (`PlacedFolderGone`): its files are out of reach,
not deleted.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** "goes through the swap check as described" now means it is held: a folder at the library's
path without its marker stops the check, and its torrents stop with `ErrDownloadRootUnavailable`
(the library counts as away, not only "gone"), until the drive is back or the user adopts the
folder; only an adoption clears the records' paths. On adoption the finished torrents stay stopped
with their files missing, as this entry wants, and are not restarted by the poll.
