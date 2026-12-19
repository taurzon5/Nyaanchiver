# 141. A torrent can stage on a fast drive and move into the library once finished: the staging folder is never created, each drive has its own floor, and a moved folder is followed

**Location:** `internal/files/filemanager.go` — `Config.IncompletePath`, `StagingPath`,
`IncompleteMinFreeDiskGB`; `internal/torrents/placement.go` — `PlacementRequest.IncompleteRoot`,
`Placement.StagingDir`/`StagingPath`, `ErrIncompleteFolderUnavailable`, `RemovePlacedFiles` (the
staged folder first); `internal/torrents/qbittorrent.go` — `guardStaging` and the rest of the
qBittorrent side ([#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md));
`internal/files/probe.go` — `ProbeIncompleteFolder`, the disk-full case;
`internal/daemon/helpers.go` — `checkRootBudgetSpace`, the early return in `HandleTorrentFailure`;
`internal/daemon/diskbudget.go` — `staged`/`stagedPending`; `internal/daemon/placement.go` —
`resumeTorrentsWaitingForStaging`, `adoptMovedStaging`, `pruneStagingLeftovers`;
`internal/daemon/health.go` — `diskAlertVolume`; `internal/daemon/verification.go` — the
incomplete-folder probe. Pinned by `TestQBit_StagedTorrentDownloadsInTheIncompleteFolderAndMovesIn`,
`TestQBit_StagedTorrentWaitsForItsFolderAndRestarts`, `TestQBit_MovedIncompleteFolderIsFollowed`,
`TestCheckRootBudgetSpace_TwoVolumes`, `TestPruneStagingLeftovers`,
`TestResumeTorrentsWaitingForStaging`, `TestHandleTorrentFailure_LeavesAStagingWaitAlone`,
`TestAdoptMovedStaging`, `TestDiskAlertVolume_FollowsTheTighterDrive`, `TestProbeIncompleteFolder`,
`TestRemovePlacedFiles_RemovesStagedFiles`.

Until 2026-11-27 this entry described the built-in client's staging: it copied a finished
torrent's files into the library as `<final>.aad-moving` while it kept seeding from the staging
copy, then switched over in a short stop, one copy at a time and outside the session lock. That
went with the client ([#21](021-embedded-torrent-client-hardlink-into-library.md)). qBittorrent
downloads a staged torrent into the same folder as its per-torrent download path and moves it into
the library itself, not seeding during the move ([#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md)
holds how). What stays here is the staging rule as a whole.

**What it looks like:** `incomplete_path` makes a torrent download into
`<incomplete_path>/<hash>/<library-relative path>` and land in the library only once finished,
when writing straight into the library looks simpler. And the folder is never created, even though
the app creates the folders it needs (since [#276](276-a-library-on-record-that-is-missing-stops-the.md)
the library too is created only on a first run, at a settings save that sets it ([#285](285-a-config-save-creates-the-library-only-when-it.md)) and by the folder picker: a
library on record that is missing stops the check, as this folder does).

**Why it's right:** the user's library is on a USB hard disk that is very likely SMR (shingled).
Downloading writes pieces in random order, and on an SMR drive that fills the drive's small fast
cache and then rewrites a whole band per write: a few MB/s, with stalls of seconds. Staging on an
NVMe and moving the finished files turns all of that into one sequential write per file.

- **Never `.part` in staging** (the user's choice): nothing scans the staging folder, so files
  keep their final names there; the library only ever sees whole files.
- **The staging root is never created.** If its drive is not mounted, the mount point is an empty
  directory on the system disk, and creating the folder there would quietly fill it. A torrent
  whose folder is gone stops with `ErrIncompleteFolderUnavailable`; `HandleTorrentFailure` leaves
  it alone (dropping and re-adding would fail the same way); the pass stops with the
  `incomplete_folder` code. qBittorrent itself creates a missing download folder when it can write
  the parent, so the app holds staged torrents back while the folder is missing (`guardStaging`,
  [#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md)). Once the folder is back,
  `guardStaging` restarts the unfinished ones it stopped and `resumeTorrentsWaitingForStaging` the
  finished ones.
- **Two volumes, two floors.** A new download must fit on the staging volume (what staging
  torrents still have to download, floor `incomplete_min_free_disk_gb`) and on the library volume
  (plus what staging torrents hold and have not moved yet, floor `min_free_disk_gb`): the user
  asked for separate floors. With the incomplete folder on a download root's drive, that root also
  counts what staging torrents bound for other roots still download (`stagedOtherBytes`): those
  bytes land on its drive first ([#154](154-several-download-roots-each-placement-records-its.md)).
- **Frozen per placement.** `IncompleteRoot` is copied from the config when the placement is
  registered ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md)); changing or
  clearing the setting only affects new torrents. A redownload of missing files is in place, in
  the library, and clears it ([#140](140-redownloading-missing-files-adds-the-same-torrent.md)).
- **A moved incomplete folder is followed.** The frozen root is absolute (it is outside the
  library), so moving the folder is handled like a moved library
  ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)): `adoptMovedStaging` re-points an
  unfinished torrent whose root is gone when its `<hash>` folder sits in the configured
  `incomplete_path`, and qBittorrent rechecks the moved files, since a folder copied while the
  torrent was still writing is older than its saved progress. One whose files are nowhere waits,
  logged every pass.
- **The sweep never removes an unfinished torrent's folder.** `pruneStagingLeftovers` removes a
  `<hash>` folder only when its placement is gone or completed (moved), and never a Kept
  placement's ([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)), whatever root it
  was registered with.
- **A full drive is reachable.** Both folder probes treat "disk full" as a pass: aborting the pass
  would skip the cleanup that frees space ([#48](048-max-episodes-per-anime-never-limited-batches-the.md)),
  and `checkRootBudgetSpace` already refuses the downloads. The `disk_low` alert follows whichever
  drive has less room above its floor (`diskAlertVolume`), comparing the incomplete folder with the
  download root that has the most room (`roomiestRoot`), or with the library when no anime folders are
  listed ([#228](228-a-download-folder-has-a-kind-anime-torrents-go-to.md)).
- **qBittorrent must see it.** It writes there itself, so with a path map `incomplete_path` must be
  under an `app` folder of the map (#145). A download folder in Shoko's import folders can't use
  it at all ([#152](152-a-library-that-is-a-shoko-drop-folder-releases.md)).

**Known limit:** the never-create rule assumes `incomplete_path` is a folder *inside* the drive. If
it is the mount point itself and the daemon may write there (root in a container, a mount
directory owned by the user), an unmounted drive still looks like an existing folder, and downloads
land on the system disk. The setting's hint asks for a folder inside the drive.

**Don't "fix" by:**
- Creating `IncompleteRoot` (or using `MkdirAll` on it) when it is missing, or letting a staged
  torrent run while it is missing.
- Dropping or re-adding a torrent stopped with `ErrIncompleteFolderUnavailable`.
- Checking only the library volume when staging is on another drive.
- Giving staged files a `.part` name.
- Re-reading `incomplete_path` for a registered placement instead of its frozen root.
- Sweeping an unfinished or Kept torrent's staging folder.
- Copying the staged files into the library in the app: qBittorrent moves them (#145).

**Amendment (see [#285](285-a-config-save-creates-the-library-only-when-it.md)):** a config save
that leaves `incomplete_path` as it is no longer refuses it while it is missing; one that sets a new
path still needs an existing folder. Its place outside the download folders is checked either way.
