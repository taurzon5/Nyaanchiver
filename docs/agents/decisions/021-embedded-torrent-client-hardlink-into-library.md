# 21. The app ships no torrent client: the user's own qBittorrent is the only one, every torrent is written straight into the library, and the built-in client's records are released once

**Location:** `internal/torrents/backend.go` (`TorrentBackend`), `internal/torrents/qbittorrent.go`
(`QBitBackend`), `internal/torrents/qbit_client.go`; `cmd/daemon/main.go` — `newTorrentBackend`,
the `LegacyTorrentClient` read and the `RetireRain` call before the job queue starts;
`internal/daemon/retire_rain.go` — `RetireRain`, `retryRainRetirement` (called by the
verification pass), `keepRainPlacements`, `removeLinkedSeedingCopies`; `internal/torrents/placement.go` —
`KeepPlacements`; `internal/files/filemanager.go` — `FileManager.LegacyTorrentClient`,
`LegacyDownloadDirName`, `DefaultQBittorrentURL`; `docker/docker-compose.yml`,
`docker/entrypoint.sh` (`need_qbittorrent`), `install.sh`. Pinned by
`TestRetireRain_ReleasesOrganizedAndDropsUnfinished`,
`TestRetireRain_AnInstallAlreadyOnQBittorrentKeepsItsRecords`, `TestRetireRain_NoSessionDoesNothing`,
`TestRetireRain_AFailureIsRetriedByThePass`, `TestRetireRain_KeepsTheFilesOfUnfinishedDownloads`,
`TestRetireRain_ARetryKeepsTheFilesThroughTheRunningBackend`,
`TestRemoveLinkedSeedingCopies`, `TestLegacyTorrentClient`. The daemon's tests use the in-memory
`FakeBackend`; the sandbox and the Docker integration stack use the mock qBittorrent in
`src/tests/mocks/qbittorrent` ([#167](167-the-qbittorrent-web-api-has-two-fakes-the-unit.md)).

**Reverses** what this entry said until 2026-11-27: the app embedded a BitTorrent client
(`github.com/cenkalti/rain/v2`, behind `SessionManager`, resume data in `session.db`), downloaded
into `<library>/.torrents` and hardlinked the finished videos into the library (hardlink mode),
with qBittorrent as an option from 2026-11-23. The user decided on 2026-11-27 to drop rain and
hardlink mode ([download procurement spec](../../superpowers/specs/2026-11-27-download-procurement-design.md),
"Step 8. Downloading", "Dropping rain"): one client and one library mode to maintain, and
qBittorrent already did everything the app needed (file choice, staging, its own queue).

**What it looks like:** a daemon that downloads torrents but can't download a single one on its
own: it needs a qBittorrent 5.0+ with its WebUI on, which the user installs and runs, Docker
included. And a one-off pass at the first start (`RetireRain`) that marks records released and
drops others, which looks like data loss.

**Why it's right:**

- **One client, the user's.** Every torrent goes through `QBitBackend` (`newTorrentBackend` builds
  nothing else). There is no `torrent_client` key and no client switch. The app ships no
  qBittorrent and starts none: `docker/docker-compose.yml` has no qBittorrent service,
  `docker/entrypoint.sh` refuses a first start without `QBITTORRENT_URL` (and writes it into the
  first `config.json` with `qbittorrent_manage_settings` off, since it is the user's qBittorrent),
  and `install.sh` says to run one. An empty `qbittorrent_url` means qBittorrent's own default,
  `http://127.0.0.1:8080` ([#159](159-direct-is-the-default-library-mode-and-an-empty.md)). The
  library must be visible to qBittorrent at the same path, or through `qbittorrent_path_map`.
- **Written straight into the library.** Every torrent is placed before the add and qBittorrent
  writes its files at their library paths and seeds from them
  ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md),
  [#142](142-qbittorrent-stops-each-placed-torrent-at-its.md)): no second directory, no hardlink,
  no same-filesystem constraint. The only check left on the library is that it is writable
  ([#26](026-the-hardlink-probe-runs-on-every-verification-pass.md)). Hardlinks hardlink mode left
  in the library are ordinary files to the app.
- **Rain's torrents are forgotten, their files kept.** Nothing is re-added to qBittorrent or
  imported. `RetireRain` runs once, at boot, when `<data dir>/session.db` exists, before the job
  queue and the first pass (which would read rain's records as lost downloads and fetch the whole
  library again):
  - A record whose episode reached the library (`LibraryPaths` set) gets `TorrentReleased`, the
    mark `disable_seeding`'s release sets ([#119](119-disable-seeding-means-no-upload-at-all-and-a.md)):
    it keeps pointing at its files, and the torrent missing from qBittorrent is not a lost
    download.
  - A record not in the library yet (rain had not finished) is dropped, so the pass fetches the
    episode with qBittorrent. Its placement is marked `Kept` first (`KeepPlacements`), so its
    files are never deleted and a re-add of the same hash resumes or rechecks them
    ([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)).
  - Hardlink mode's seeding copies in `<library>/.torrents` that are another name of a released
    record's library file (`os.SameFile`) are removed: lossless while the library name stays, and
    deleting the episode later frees its space ([#32](032-delete-torrentshash-default-is-delete-block-keep.md)).
    The rest of `.torrents` (a pack's other seasons, extras, unfinished downloads) stays for the
    user ([#31](031-download-directory-is-derived-from-the-library.md)).
  - Then `session.db` is renamed `session.db.retired`, which is what makes it run once.
  - An install whose config said `torrent_client: "qbittorrent"` (read raw at boot by
    `LegacyTorrentClient`, before anything rewrites the file) keeps every record: they are
    qBittorrent's already. Only the resume database is retired.
  - A failure is logged and kept: `retryRainRetirement` runs it again on every pass, before `Ensure` (whose swap handling would clear the records' library paths first),
    and the pass refuses to run until it worked, like `MigrateAnimeIDsToMedia`. By then the
    torrent backend holds the placements, so the retry marks them `Kept` through it
    (`keepRainPlacements`, `SetPlacementKept`): `KeepPlacements` opens a second store over the
    table, which the running backend never reads, and the same pass's orphan sweep deleted the
    files it was meant to keep (2026-12-07).

**Don't "fix" by:**
- Bringing back a built-in client, or a qBittorrent the app starts itself (Docker profile
  included): the user decided every install connects to its own.
- Re-adding rain's torrents to qBittorrent, or importing them: decided against; their files stay
  and they stop seeding.
- Dropping a released record instead of marking it `TorrentReleased`: the pass would fetch the
  episode again over a file the user has.
- Dropping an unfinished record without `KeepPlacements`: the orphan sweep would delete its
  partial files.
- Running `RetireRain` after the job queue or the first pass, or letting the pass run while it
  failed: rain's records read as lost downloads.
- Deleting the rest of `<library>/.torrents`, or deleting the retired `session.db.retired`
  "because nothing reads it": the first is the user's data, the second is what stops a second run.
- Reading `torrent_client` through `LoadConfigs`: the key is gone from `Config`, and a saved config
  drops it. `LegacyTorrentClient` reads the raw file at boot on purpose.

The webhook event key string is still `download_completed` (the Go constant is
`DownloadCompleted`); don't "fix" a webhook that isn't broken.
