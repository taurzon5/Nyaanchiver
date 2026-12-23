# Architecture

> **How to use this file.** It answers *"which file do I open and what bites me there"* — flow
> between files, invariants that hurt to break, negative facts, ambiguous names and the pointer to
> the decision. It does **not** list symbols with a one-line purpose: for "which functions exist in
> this package", `grep '^func ' <file>.go` answers for free and always up to date. Read the
> component map and the flow, then jump straight to the section of the package you'll touch.

## Components

```
src/cmd/daemon/      → Daemon binary entry point (embeds frontend build, starts API)
src/cmd/cli/         → CLI binary (same package `main`, split by resource) talking to the daemon REST API
src/internal/
  api/               → HTTP server, REST handlers, WebSocket, middleware
  daemon/            → Verification loop: Anilist → Nyaa → the user's qBittorrent → track episodes
  files/             → Config (config.json), episode tracking and the other stores (tables of state.db), library file removal and .nfo (Librarian)
  state/             → The app state: one SQLite database per data folder (state.db), one row per record, each table
                       imported once from its old JSON file (decisions/218)
  anilist/           → GraphQL client for Anilist API
  nyaa/              → HTML scraper for Nyaa torrent site
  torrents/          → qBittorrent Web API backend (QBitBackend) and the placements, behind a TorrentBackend interface
  frontend/          → Svelte 5 + Vite + Tailwind 4 web UI (compiled to Go embed). No
                       component library: the primitives live in components/ui/ and the
                       colors in lib/design/tokens.css (decisions/091). There is no
                       tailwind.config.js: the theme is the `@theme` block in src/app.css
  notifications/     → Webhook template interpolation and HTTP firing. Called by daemon on the episode events and the alerts (`daemon/health.go`); by job queue on DownloadCompleted.
  logger/            → zerolog-based structured logger (console + rotating file)
  datadir/           → The data dir path (~/.nyaanchiver, %APPDATA%\.nyaanchiver) — leaf package
  instance/          → One daemon per data folder: the lock on daemon.lock the daemon holds and the CLI probes
                       (decisions/255)
  cli/               → The CLI's start/stop of the daemon process (systemd user unit, else daemon.pid
                       checked against the lock). Not the CLI's commands: those are src/cmd/cli
  env/               → NYAANCHIVER_<NAME>, then the old AAD_<NAME> — leaf package (decisions/227)
  diagnostics/       → Bug report bundle (redacted environment, config, log), the log export, the log
                       viewer's file list (logfiles.go, raw) and the crash file lifecycle
  tray/              → System tray icon (fyne/systray)
  version/           → Build-time version injection via ldflags
  updates/           → Asks GitHub for the newest release on the update channel once a day (`check_for_updates`);
                       Latest() feeds /status. install.go: the built-in updater's daemon side (the request,
                       the runner's result, where it can update)
  browser/           → The in-app browser: Firefox ESR on a KasmVNC display, started on demand, proxied
                       under /browser/vnc/, and the list its gathering add-on fills
src/tests/
  unit/              → Unit tests with mocks
  integration/       → Docker-based end-to-end tests
  mocks/             → Mock servers for Anilist, Nyaa, GitHub (the update check), Kitsu and qBittorrent
```

The daemon ships as a single self-contained binary, but it is **not** a torrent client: every download goes through the user's own qBittorrent 5.0+, driven through its WebUI ([decisions/021](decisions/021-embedded-torrent-client-hardlink-into-library.md)). There is no built-in client any more (rain was dropped in 2026-11), and the app ships and starts no qBittorrent, Docker included.

## Key Data Flow

1. **Verification loop** (periodic, configurable interval):
   - Fetch watch list from Anilist GraphQL API
   - Per anime: match the stored daily sweep of Nyaa's uploads (no request), and put what it leaves
     missing in the **search queue**, whose own worker searches Nyaa one anime at a time on a budget
     ([decisions/190](decisions/190-a-check-matches-the-stored-daily-sweep-not-nyaa.md),
     [decisions/191](decisions/191-the-search-queue-runs-the-online-searches-on-its.md))
   - Place each new torrent (decide every file's library path, `registerPlacement`), then add it to qBittorrent (`TorrentBackend.Add`)
   - Record downloaded episodes in the `downloaded_episodes` table — skip re-downloads
   - qBittorrent writes the torrent straight into `completed_anime_path` (the Jellyfin library), under the planned paths, and keeps **seeding** it there; on completion an `organize` job finalizes the placement (`.part` names, a staged torrent's move) and records the library paths

2. **Found files** (on demand, [decisions/215](decisions/215-a-file-already-on-disk-is-tied-to-its-nyaa.md)): the user scans any folder of anime
   downloaded elsewhere (`daemon/found.go`, the `found_files` table); each video file's anime is guessed
   from its names, the anime's torrents are found (stored sweeps, then one search of the search
   queue's slot, one more per Nyaa category while none of them matches a file, and one more per
   category for a file that joins later with an episode not asked for), and a torrent
   ties to a file only by exact length plus sampled piece hashes from
   its `.torrent` file. A match is adopted in place: a placement over the files on disk, the torrent
   added from its `.torrent` file (qBittorrent rechecks and seeds), records written up front.

3. **Frontend embedding**: `bun run build` → `src/internal/frontend/dist/`, Go embeds via `//go:embed dist` in API server. Daemon serves SPA at `/`, proxies `/api/` to REST handlers.

4. **Real-time updates**: WebSocket at `/api/v1/ws` broadcasts daemon state changes. Svelte frontend subscribes for live status.

## Configuration & State Files

The user's settings are a file; the app's state is **one SQLite database**, `state.db`, in the same
folder ([decisions/218](decisions/218-app-state-lives-in-one-sqlite-database-one-row-per.md)).

| File | Location (Linux) | Purpose |
|------|-----------------|---------|
| `config.json` | `~/.nyaanchiver/` | User settings (Anilist usernames, paths, intervals). Stays a file on purpose: the user reads and edits it, `config set` writes it |
| `backups/` (+ `backup-location`) | `~/.nyaanchiver/` (or `backup_folder`) | Backup zips `nyaanchiver-<time>-<reason>.zip`, each `config.json` + `auth.json` + `state.db` (a `VACUUM INTO` copy) + `manifest.json`, 0600 (`internal/backup`). `backup-location` names a custom `backup_folder`, so the recovery page finds it with `config.json` broken. `config.json.broken-<time>` / `<file>.replaced-<time>` are what a recovery or a restore set aside ([decisions/261-backups-are-one-zip-of-configjson-authjson-and.md](decisions/261-backups-are-one-zip-of-configjson-authjson-and.md)) |
| `auth.json` | `~/.nyaanchiver/` | The login (`internal/auth`): the account's name and password hash, the API key, the session secret and who must sign in. Mode 0600. **Not** in `config.json`, so `GET /config` and `config set` never reach it. Unreadable → the daemon doesn't start; missing → no account, the setup page ([decisions/234](decisions/234-the-app-has-one-login-account-in-authjson-signed.md)) |
| `state.db` (+ `state.db-wal`, `state.db-shm` while open) | `~/.nyaanchiver/` | Every store's records, one table per store (below), opened once per data folder by `internal/state` |
| `<name>.migrated` | `~/.nyaanchiver/` (and `sweeps/`, `nyaa-files/`, `browser/`) | The JSON state files of a version before `state.db`, each renamed after its one-time import: the import's backup and the way back for a downgrade. Nothing reads them |
| `daemon.log` | `~/.nyaanchiver/` | Rotating log file; the rotated ones are `daemon-<time>.log.gz` beside it, as many and as old as `log_max_files` and `log_max_age_days` keep ([decisions/222](decisions/222-the-log-level-is-a-config-field-applied-while-the.md)) |
| `daemon.lock` | `~/.nyaanchiver/` | Empty. The running daemon holds an exclusive lock on it (`instance.Lock`, taken first thing in `main`), which the system drops when the process ends: a second daemon on the folder exits before writing anything, and the CLI's `stop` trusts `daemon.pid` only while the lock is held. Never removed ([decisions/255](decisions/255-one-daemon-per-data-folder-the-daemon-holds.md)) |
| `daemon.pid` | `~/.nyaanchiver/` | The running daemon's PID, written right after the lock and removed on exit. A crash leaves it; the free lock tells the CLI it is stale |
| `nyaa-files/` | `~/.nyaanchiver/` | One `<nyaa id>.torrent` per `.torrent` file the found files read (`nyaa.FetchTorrentMetafile`, [decisions/215](decisions/215-a-file-already-on-disk-is-tied-to-its-nyaa.md)). The file lists that were `<nyaa id>.json` here are the `nyaa_files` table |
| `session.db.retired` | `~/.nyaanchiver/` | The built-in client's (rain's) resume database, renamed from `session.db` by `daemon.RetireRain` at the first start without rain; its presence is what makes that pass run once. Nothing reads it: kept only in case an import is ever built. There is no `session.db` or `queue.json` any more. Not the app's `state.db` |
| `crash.log` | `~/.nyaanchiver/` | Where the Go runtime writes a fatal panic (`debug.SetCrashOutput`, set in `main.go` before `logger.Init`). Empty on a clean run |
| `crash-pending.log` | `~/.nyaanchiver/` | The previous run's crash, promoted from `crash.log` at boot. Its existence is `pending_crash_at` in `/status` |
| `crashes/` | `~/.nyaanchiver/` | Handled crashes (`crash-<yyyymmdd-hhmmss>.log`, named from the crash's mtime), newest 5 kept |
| `browser/` | `~/.nyaanchiver/` | The in-app browser's: `profile/` (Firefox's profile — cookies, tabs, uBlock Origin and the gathering add-on in `extensions/`), `home/` (Firefox's `HOME`), `run/` (rewritten at each start: the display's Xauthority, KasmVNC's password file, the LAN certificate, `kasmvnc.log`, `firefox.log`). Deleting `profile/` signs out of every site and reinstalls uBlock Origin at the next start. The gathered list that was `gathered.json` here is the `gathered` table |
| `update-request` | `~/.nyaanchiver/` | The tag the built-in updater is asked to install, one line, written by `Installer.Request` through a temp file. `nyaanchiver-update.path` watches it; the runner removes it before it runs, so it exists only between "Update now" and the runner ([decisions/280](decisions/280-the-daemon-never-replaces-its-own-binary-it-writes.md)) |
| `update-result` | `~/.nyaanchiver/` (user install) or `/var/lib/nyaanchiver-update/` (system install, root's folder, [decisions/281](decisions/281-root-never-acts-as-root-where-the-service-user-can.md)) | The runner's last result: `key=value` lines (tag, status, times, exit code, message), a blank line, the output's tail. Written by the runner only, read by `GET /update` |
| `download_root.id` | `~/.nyaanchiver/` | Id of the library the backend is bound to. Its twin is `<library>/.aad_root` (it was `<library>/.torrents/.aad_root` in hardlink mode; the first connect after the upgrade reads that one when the new one is missing, so it is no swap, and writes the new one); the pair is how a moved/trashed/replaced library is detected — see decisions/034. While it holds an id, the check never creates a missing library ([decisions/276](decisions/276-a-library-on-record-that-is-missing-stops-the.md)) |

**The tables of `state.db`.** Each is named after the file it imports once (the name without
`.json`, `-` made `_`), and every one has the same shape: `key TEXT PRIMARY KEY, pos INTEGER, body
TEXT`, the record's JSON in `body`. Map stores key by their map key, list stores by the record's id
and keep their order in `pos`, and a store that was one object is one row under the key `""`.

| Table | Store (constructor) | Key | Purpose |
|-------|---------------------|-----|---------|
| `downloaded_episodes` | `files.FileManager` | `<anime id>:<episode>` (list) | The downloaded episodes — skip re-downloads |
| `blocked_episodes` | `files.FileManager` | `<anime id>:<episode>` (list) | Episodes to skip. The old file's format (an array of AniList node ids) is discarded with a warning at the import — see decisions/052 |
| `anime_settings` | `files.FileManager` | AniList **media** id | Per-anime settings. Also holds the app's **blacklist** (`blacklisted`: when, the name/cover/format the Blacklist page shows, the hashes it paused): there is no `blacklist` table ([decisions/155](decisions/155-the-apps-blacklist-stops-checking-and-downloading.md)) |
| `standalone_animes` | `files.FileManager` | media id (list) | Media IDs tracked **without** being in any AniList list |
| `anime_ids` | `files.FileManager` | `""` (one row) | The mark that every saved anime id is a media id: written by `RekeyAnimeIDs` and `DropMigrationCopies` in the **same transaction** as the records (`state.SaveTogether`), read by `AnimeIDsAreMediaIDs`. What the anime-id migration trusts, not `config.json`'s `anime_ids_are_media_ids`, which a fresh start loses ([decisions/263](decisions/263-the-anime-id-migration-is-marked-done-in-statedb.md)) |
| `anilist_cache` | `files.FileManager` | `""` (one row) | Snapshot of the `anilist` caches (MAL lists and the MAL→AniList id mapping included), so the app survives AniList being down. **Opaque** bytes to `files` on purpose: the schema belongs to `anilist` (`persist.go`), and that's what keeps `files` from importing `anilist` just to persist its cache. Disposable — emptying it only costs an outage with no safety net until the next fetch |
| `pending_jobs` | `daemon.NewJobQueue` | job id (list) | Persisted job queue (`organize` jobs) |
| `releases` | `files.NewReleaseStore` | info hash | What each added torrent was: release name, Nyaa page, seeders when chosen, how it came, the tags parsed from its name, the episodes added from it (written by `daemon.recordRelease` at every add, [decisions/150](decisions/150-what-a-torrent-was-is-recorded-once-per-info-hash.md)) |
| `reviews` | `files.NewReviewStore` | `""` (one row) | The releases held for review and the remembered rejections (set in `main.go` with `daemon.SetReviewStore`). Written at the end of each anime's pass (`syncHeld`): new holds join, a hold whose episodes are no longer missing leaves ([decisions/172](decisions/172-a-close-but-unsure-name-is-held-for-review.md)) |
| `sweeps` | `files.NewSweepStore` | the sweep's unix seconds | The daily sweeps, one row each: the uploads it read by category and, per category, the newest upload id read, where the next sweep stops. Kept `sweep_keep_days`. A check matches the last day's; an anime the app hadn't seen, all of them; an airing anime with `airing_pick: "wait"`, the last two days plus the wait (decisions/192) ([decisions/190](decisions/190-a-check-matches-the-stored-daily-sweep-not-nyaa.md), [decisions/194](decisions/194-an-anime-the-app-hasnt-seen-gets-a-local-look.md)). Disposable: emptying it costs one catch-up read |
| `search_queue` | `files.NewSearchQueueStore` | `""` (one row) | The **search queue**: the anime waiting for an online search, oldest first, each with its misses and wait, the anime a check has seen (`known`) and the budget used this period. **Not `queues`**: those are the download queues the user makes, which order and rank the searches ([decisions/191](decisions/191-the-search-queue-runs-the-online-searches-on-its.md)) |
| `book_titles` | `files.NewBookStore` | AniList MANGA media id | The book titles followed (set in `main.go` with `daemon.SetBookStore`): added by hand, or holding a title's own settings (auto-download, books folder). Kept apart from every anime table: an anime cleanup deletes what the anime check didn't see ([decisions/229](decisions/229-book-titles-are-anilist-manga-media-kept-in-tables.md)) |
| `book_downloads` | `files.NewBookDownloadStore` | info hash (lower case) | One record per book torrent the app added (set in `main.go` with `daemon.SetBookDownloadStore`): its title, kind, release, the files taken and the volumes they hold. Written **before** the add, as `op_ed`: a book torrent has no episode record, so organize, `pruneOrphanPlacements`, `HandleTorrentFailure`, the removal and the disk budget read this instead ([decisions/231-a-book-torrent-follows-the-oped-pattern-and-lands.md](decisions/231-a-book-torrent-follows-the-oped-pattern-and-lands.md)) |
| `book_scan` | `files.NewBookScanStore` | one row (`state.Doc`) | The last daily book scan (set in `main.go` with `daemon.SetBookScanStore`): the newest sweep it judged and its verdict on each Literature upload. Written once per sweep it judges; the mark keeps a sweep from being judged twice, restarts included ([decisions/291](decisions/291-the-daily-book-scan-judges-each-sweep-once-and.md)) |
| `op_ed` | `files.NewOPEDStore` | `""` (one row) | The creditless openings and endings taken (set in `main.go` with `daemon.SetOPEDStore`): one record per anime with the torrent's hash, release and the files of it downloaded. Written **before** the add. It keeps an anime from being searched twice, makes the torrent referenced for `pruneOrphanPlacements` (it has no episode record), sends it to organize, and says which torrent `pruneOPED` removes when the anime's last episode goes ([decisions/211](decisions/211-a-finished-animes-creditless-openings-and-endings.md)) |
| `replacements` | `files.NewReplacementStore` | the new torrent's hash (list) | **Find again**'s pending replacements: a new torrent and the records it replaced. `organizeTorrent` removes the replaced torrents (with their files, handed to Shoko too: then `forgetInShoko` deletes them where Shoko moved them and drops only those locations from Shoko; not one another record still uses) once the new one is organized; `HandleTorrentFailure` writes the old records back ([decisions/208](decisions/208-find-again-keeps-the-old-release-until-the-new-one.md)). Until then the old torrent has no record, and `pruneOrphanPlacements` counts its hash as referenced |
| `queues` | `files.NewQueueStore` | queue id (list) | The **download queues** the user made: their order, each one's ranking and the anime it lists (set in `main.go` with `daemon.SetQueueStore`). The default queue is always in it, lists no anime (it holds every other) and ranks with `config.json`'s `priorities`. Not in `config.json`, because `PUT /config` writes the whole config a Settings tab loaded ([decisions/164](decisions/164-download-queues-search-in-their-order-and-rank.md)). They order the **search**, not the downloads: the download order is qBittorrent's own queue |
| `lists` | `files.NewListStore` | list id (list) | The **lists made in the app** (set in `main.go` with `daemon.SetListStore`): each list's sources, anime picked one by one and exceptions, in the order made. What a source holds is not stored: it comes from the last check's fetch, in memory (`daemon.passMembership`, [decisions/199](decisions/199-a-list-made-in-the-app-is-its-sources-plus-the.md)) |
| `filters` | `files.NewFilterStore` | filter id (list) | The **filters** (set in `main.go` with `daemon.SetFilterStore`): each filter's lists, priority, kinds, "when the name doesn't say" mode and fields ([decisions/200](decisions/200-a-release-is-taken-by-the-highest-priority-filter.md)) |
| `nyaa_files` | `nyaa.SetFileListCacheDir` | Nyaa id | Each torrent file list read from Nyaa, kept forever ([decisions/163](decisions/163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)) |
| `found_files` | `files.NewFoundStore` | the entry's id (list) | The video files the user scanned for matching (set in `main.go` with `daemon.SetFoundStore`): each one's anime, state (`no_anime`, `waiting`, `unmatched`, `failed`, `adopted`), reason and matched torrent. Forgetting an entry never touches the file ([decisions/215](decisions/215-a-file-already-on-disk-is-tied-to-its-nyaa.md)) |
| `found_candidates` | `files.NewFoundStore` | AniList media id | Each anime's candidate torrents for its found files (the stored sweeps' rows and its online search's, each marked), when the set was started, the Nyaa categories the online search walked and whether a torrent it brought matched a file ([decisions/279](decisions/279-the-found-files-category-walk-goes-on-while-a.md)), and per category the episodes whose singles it asked for ([decisions/287](decisions/287-a-file-that-joins-a-fresh-candidate-set-is-read.md)): a restart within 12 h reads them instead of searching Nyaa again. Written only when the list or the walk changes; a set older than 12 h is dropped at the first use after a start; which candidates were read against which file stays in memory. No `found_candidates.json` ever existed. Disposable: emptying it costs the searches again, one per walked category of each anime ([decisions/271](decisions/271-an-animes-found-file-candidates-live-in-the-found.md)) |
| `placements` | `torrents.newPlacementStore` | info hash | Where every file of each torrent the app added lives, paths relative to the library or the torrent's download root. Client state the app keeps, outside the library, so it survives a library path change |
| `shoko` | `shoko.NewStore` | `""` (one row) | The synced state of the Shoko library |
| `notification_state` | `notifications.OpenState` | `""` (one row) | What the alert notifications already said: a state alert fires on the edge and a restart neither repeats it nor forgets a recovery. Unreadable = starts empty with a warning; disposable — emptying it costs at most one round of repeated alerts ([decisions/127](decisions/127-a-state-alert-fires-on-the-edge-and-remembers-it.md)) |
| `gathered` | `browser.NewStore` | `release:<id>` / `page:<url>` | The in-app browser's gathered list (`browser.Store`), imported from `browser/gathered.json` |

Besides those, `state.db` has `schema_version` (the layout of its own tables) and `imports` (one row
per table whose old file was imported: what stops a second import, also of a table emptied since).
**There is no `releases.json`, `placements.json`, `downloaded_episodes`… any more**: after the first
start of this version each is `<name>.migrated`, and a JSON file that appears again (an older version
ran) is never read. An older version started on a migrated folder finds no JSON and starts empty
([decisions/218](decisions/218-app-state-lives-in-one-sqlite-database-one-row-per.md)).

Windows uses `%APPDATA%\.nyaanchiver\` for **all** the config/state files above (note the leading dot — same folder name as on Linux). The path is computed in **one** place, the `datadir` package — every file above (and the logger and the crash files) goes through `datadir.Path()`, and the CLI (its PID file, `logs`, `report`) through `datadir.Find()`, which never moves the folder from before the rename. It's a leaf package on purpose: `files` imports `logger`, so the function can't live in `files`. There is no dotless `%APPDATA%\Nyaanchiver\` variant. Both halves, "one place" and "leaf", are enforced by a test, together with the other import rules the docs state ([testing.md](testing.md#architecture-rules-are-tested)).

## On-Disk Layout

- **Library = download folder.** qBittorrent writes each torrent straight to its final place —
  `<completed_anime_path>/<Series>/Season NN/` (episodes), `<Series>/Specials/` (movies),
  `<Series>/<its own folders>` (packs) or `<Series>/Extras/` (creditless openings and endings) — and seeds it from there; `<Series>` is the PREQUEL chain
  root's title, with a `tvshow.nfo` carrying the root's AniList id. With `download_roots` the same
  layout sits under the torrent's root. See [config.md](config.md#library-layout) and
  `internal/torrents/` below. **There is no download copy, no hardlink and no `.torrents` folder**:
  no `Config.DownloadPath()`, no hardlink probe, no `library_mode`. The library only has to be
  writable (`files.ProbeWritable` on a config save that sets it; on every pass `files.CheckWritable`, which writes
  its probe file once a day and asks `access(2)` in between, [decisions/225](decisions/225-the-app-writes-to-disk-only-what-it-needs-to-run.md)).
  `PUT /config` sets the library only with a new path or none on record (`settingLibrary`); a save
  that leaves one on record as it is runs `CheckWritable` without creation and lets a missing one
  through, and so for a download folder or the incomplete folder left at its saved path
  ([decisions/285](decisions/285-a-config-save-creates-the-library-only-when-it.md)).
  `ProbeWritable` creates a missing library whenever it runs; `CheckWritable` only while none is on
  record: `AnimeVerification` asks the backend (`TorrentBackend.LibraryOnRecord`,
  `download_root.id`) and passes `create` down: the
  id file belongs to `torrents`, which doesn't import `files`. A library on record that is
  missing stops the check before `Ensure` (`files.ErrLibraryMissing`, pass error
  `library_unwritable`), and `trackLibraryGone` (`health.go`) sends `library_missing` once
  ([decisions/276](decisions/276-a-library-on-record-that-is-missing-stops-the.md)). The check's
  gate is `daemon.LibraryReady`, and every other path that adds a torrent into the library runs it
  too: a library it refuses gets nothing added, by hand or by the search queue
  ([decisions/284](decisions/284-every-path-that-adds-a-torrent-into-the-library.md)). A torrent
  already in it is held by qBittorrent's poll (`guardStaging`, below), as for a missing download
  root.
- **Hardlink-era leftovers.** An install from the built-in client's hardlink mode may still have
  `<completed_anime_path>/.torrents` (`files.LegacyDownloadDirName`). The app never creates or
  writes it; `daemon.RetireRain` removes, once, the copies there that are a second name of a
  library file, and the end-of-pass sweep still skips the folder. Its old library hardlinks are
  ordinary files; their records were released (`TorrentReleased`) by `RetireRain`.
- **Deletion** goes through the torrent: `TorrentBackend.Remove(hash, false)` deletes a placed
  torrent's files with it, and the Librarian drops the sibling `.nfo`; a library folder with no
  remaining video is wiped (`RemoveFolderIfNoVideo`). A hardlink-era record (no placement) has its
  library file deleted by path ([decisions/137](decisions/137-direct-mode-deletes-through-the-torrent-and-keep.md)). The end-of-pass sweep (`DeleteEmptyFolders`) then removes empty folders and folders left with only Jellyfin leftover metadata (`.nfo` files and `.chapters`) and still skips `.torrents` ([decisions/106](decisions/106-the-sweep-stays-nfo-only-the-contextual-wipe-is-no.md), [decisions/110](decisions/110-chapters-is-leftover-metadata-same-class-as-nfo.md)). A batch torrent shared by multiple episodes is only removed once **all** its episodes are in the delete set **and** unclaimed content does not hold (`canRemoveTorrent` / `unclaimedHolds`, [decisions/074](decisions/074-the-pack-exclusion-guards-unit-is-the-torrents.md) / [decisions/117](decisions/117-off-list-bypasses-the-unclaimed-pack-guard.md)): either the pack's span is fully claimed, or no claimed anime of the group is in this pass's watching set. `watching == nil` (manual per-episode delete) keeps the #74 hold. While it is held back, its records are kept too (`forgettableKeys`) — they carry the declared range. The manual torrent-delete path passes `force` and bypasses that guard.
- **No `config.json` versioning.** There is no `config_version` field, no migration chain and no
  startup block: `LoadConfigs` unmarshals **over** `DefaultConfig()`, so an added or removed field
  needs no migration at all, and the two legacy renames (and `library_mode: "hardlink"`, which turns
  `auto_delete_downloads` on) are detected by **shape**, in `LoadConfigs` only — `PUT /config` does
  not repeat them. See decisions/090. What does stop the start is a `config.json` that is empty or
  not JSON: `main` loads it once before the stores and exits with the file, line and column, and
  nothing ever writes the defaults over it ([decisions/254](decisions/254-an-unreadable-configjson-stops-the-daemon-and-is.md)).
- **No `save_path` migration.** `daemon.MigrateSavePath` used to move a legacy `save_path`'s torrent folders into the derived download path at boot and at the top of every pass; it was removed along with the `Config.SavePath` field. An old `config.json` still carrying the key loads (JSON ignores unknown fields) but its data is **not** moved — moving it is a manual pre-upgrade step. See decisions/031.

## API

The table below is the **only** endpoint doc: there is no OpenAPI spec or `/swagger/` anymore
(removed — they were 33% of the binary and nothing consumed the spec).

**409 `LIBRARY_UNAVAILABLE`**, on every endpoint that adds a torrent into the library, while the
library fails the check's gate (on record and missing, or not writable): Download, Redownload,
Replace (an episode, the anime), the batch redownload, Find again (an episode, the anime), Get now,
`POST /standalone-animes` with a magnet or `now`, the review accept, `POST /animes/{id}/op-ed` and
`POST /torrents/redownload-missing`. The message is the gate's own (which folder, "is its drive
mounted?"); no torrent was added and nothing deleted
([decisions/284](decisions/284-every-path-that-adds-a-torrent-into-the-library.md)). The book
endpoints answer 409 `NO_BOOKS_FOLDER` for a books folder that isn't there instead: "add one" when
none is set, the missing folders named when they are set but away (`booksFoldersGone`).

Key endpoints:

| Method | Endpoint | Handler func | File |
|--------|----------|-------------|------|
| `GET/POST` | `/api/v1/backups` | `handleBackups` | `endpoint_backups.go` — GET: the backup settings, the folder and every backup (newest first, from the known folders); POST: back up now, 201. CLI `backup list`, `backup create` ([decisions/261-backups-are-one-zip-of-configjson-authjson-and.md](decisions/261-backups-are-one-zip-of-configjson-authjson-and.md)) |
| `GET` | `/api/v1/backups/{name}/download` | `handleBackupDownload` | `endpoint_backups.go` — the zip (`application/zip`); a name that isn't a backup's is 404. CLI `backup download` |
| `POST` | `/api/v1/backups/{name}/restore-settings` | `handleBackupRestoreSettings` | `endpoint_backups.go` — puts the backup's `config.json` back while running, after a safety backup (`before-restore`); the current file is set aside. The login and the records: CLI `backup restore`, daemon stopped. CLI `backup restore-settings` |
| `GET/POST` | `/api/v1/recovery` | `handleRecoveryInactive` / `handleRecovery` | `endpoint_backups.go` — in a normal run GET says `active: false` and POST is 409 `NOT_IN_RECOVERY`. While `config.json` can't be read, or is missing next to `state.db`, the daemon serves `RecoveryRoutes` instead of the app: GET gives the file, line, column, error and the backups holding a `config.json`; POST `{action: "restore", backup}` or `{action: "fresh"}` ends recovery and the daemon goes on starting. CLI `recovery status|restore|fresh` |
| `GET` | `/api/v1/health` | `handleHealth` | `endpoint_auth.go` — open (no sign-in): `{"ok":true}` and nothing else, for Docker's `HEALTHCHECK` and the installers' readiness loops ([decisions/234](decisions/234-the-app-has-one-login-account-in-authjson-signed.md)) |
| `GET` | `/api/v1/auth/status` | `handleAuthStatus` | `endpoint_auth.go` — open: whether the account exists, whether this request is `authorized` and `via` what (`session`, `api_key`, `local`, `internal`), `local`, `setup_code_required`; `username` and `mode` only when authorized. The web UI's gate reads it. CLI `auth status` |
| `POST` | `/api/v1/auth/setup` | `handleAuthSetup` | `endpoint_auth.go` — open while there is no account: `{username, password, setup_code}`; the code only from another machine. 201 and the session cookie; 409 `ACCOUNT_EXISTS`, 403 `INVALID_SETUP_CODE`, 429 `TOO_MANY_ATTEMPTS` (`Retry-After`). CLI `auth setup` |
| `POST` | `/api/v1/auth/login` | `handleAuthLogin` | `endpoint_auth.go` — open: `{username, password}` → the `nyaanchiver_session` cookie (HttpOnly, SameSite=Strict, 30 days); 401 `INVALID_CREDENTIALS`, 429 `TOO_MANY_ATTEMPTS`. Web UI only: the CLI uses the API key |
| `POST` | `/api/v1/auth/logout` | `handleAuthLogout` | `endpoint_auth.go` — open: clears the cookie. Web UI only |
| `PUT` | `/api/v1/auth/password` | `handleAuthPassword` | `endpoint_auth.go` — `{current_password, new_password}`; the current one is needed with a session only. Signs every session out and sends the caller a new cookie. CLI `auth password` |
| `GET/PUT` | `/api/v1/auth/settings` | `handleAuthSettings` | `endpoint_auth.go` — `mode` (`enabled`, `disabled_for_local`) and `username`. CLI `auth mode` |
| `GET/POST` | `/api/v1/auth/api-key` | `handleAuthAPIKey` | `endpoint_auth.go` — GET reads the key, POST makes a new one. CLI `auth api-key [--regenerate]` |
| `GET` | `/api/v1/status` | `handleStatus` | `endpoint_status.go` — there is no `torrent_client` or `torrent_client_restart` field: qBittorrent is the only client and a change to its settings applies on the next `Ensure`, with no restart. The `disk_low` threshold lives **only** on the server. It is the add-gate for a torrent of size 0: `free - reserved` against each download root's `min_free_gb` (else `min_free_disk_gb`), low when no root takes it (`daemon.DiskLow`), so the Status banner cannot disagree with what the daemon will refuse ([decisions/093](decisions/093-the-disk-guard-has-two-triggers-and-the-size-one.md)). The AniList state is written by **any** call (a pass or a frontend poll), because they all go through `sendAnilistRequest` — decisions/065 and decisions/066. `anilist.cache_saved_at` is filled in on **read**, not when the state is written: it's not a fact about AniList, it's what the banner uses to say how old the cache on screen is. `pending_crash_at` (mtime of `crash-pending.log`, `null` when there is none) is what makes the web UI offer the report screen after a crash. `latest_version`/`latest_version_url` come from `updates.Latest()` (memory, no request on read); `latest_version` drives the update badge (the CLI's `status` prints both; the badge's dialog reads the release notes link from `GET /update`) next to the version in `NavRail`/`MoreMenu` (`UpdateBadge.svelte`). Both show `stores/appVersion.ts`, one read for the two when the rail mounts or the mobile More menu opens, then kept current by `noteAppVersion` from `SystemBanner`'s 30 s poll of `/status` and from `UpdatePanel`'s `GET /update`: an update made outside this tab (auto-update, the CLI) or a channel changed in the update dialog shows within a poll, without a reload. The badge opens `UpdateDialog.svelte`, mounted once in `AppShell` (not in the rail, whose sticky z-30 is a stacking context): `UpdatePanel.svelte`, the same panel Configuration → General shows, reads `GET /update` itself and polls it through the restart. `incomplete_disk_total`/`incomplete_disk_free` describe the `incomplete_path` drive, only when it is set and not the library's filesystem; `disk_low` covers both drives ([decisions/145](decisions/145-with-qbittorrent-a-staged-torrent-downloads-into.md)); `disks` lists every download folder's drive (`daemon.RootDisks`, decisions/154) Each `disks` entry carries `drive`, the index of the first root on the same filesystem: the Status page shows one line per drive, each folder colored by its own `low` |
| `GET/POST` | `/api/v1/update` | `handleUpdate` | `endpoint_update.go` — the built-in updater ([decisions/280](decisions/280-the-daemon-never-replaces-its-own-binary-it-writes.md)). GET: `current`, `latest`/`latest_url` on `channel` (the effective one; `channel_setting` is `update_channel` as saved), `auto_update`, `check_for_updates`, `can_update` and `mode` (`system`, `user`), or `why_not` (what to do instead) and `why_not_code` (`dev_build`, `docker`, `windows`, `unsupported_os`, `no_updater`), `state` (`idle`, `requested`, `running`, `done`, `failed`, from the request file and the runner's result, never memory: the daemon restarts mid-update), `requested`, `last_result` (tag, status, times, exit code, message, the output's tail). POST `{"version"}` (optional, default the newest on the channel) writes `<data folder>/update-request` and answers 202 `{state, tag, release_url}`; 409 `UPDATE_UNSUPPORTED` (with `why_not`), `NO_UPDATE_KNOWN`, `NOT_NEWER` (never a downgrade), `UPDATE_RUNNING`; 400 `INVALID_VERSION` (not `vX.Y.Z[-rc.N]`), `INVALID_JSON`; 503 `UPDATER_UNAVAILABLE` without a `Server.Updater`. CLI `update`, `update install` |
| `PUT` | `/api/v1/config/updates` | `handleUpdateSettings` | `endpoint_update.go` — `update_channel` and `auto_update`, merged over the saved config through `savePart`, without the full save's checks ([decisions/161](decisions/161-priorities-and-notifications-save-only-their-part.md)); a changed channel checks again at once. The update dialog saves here. CLI `update settings` |
| `GET` | `/api/v1/last-check` | `handleLastCheck` | `endpoint_last_check.go` — memory only. `problems` (should have downloaded and did not) and `limits` (the config doing what it was configured to do), and `waiting` (an offline check's `awaiting_sweep`/`awaiting_search_queue`: episodes the stored sweeps lack that nothing searched Nyaa for yet, [decisions/210](decisions/210-an-episode-the-stored-sweeps-lack-is-waiting-not.md)). When `pass_error` is set all three lists come empty, because `SetLastCheckError` clears the report (decisions/082). A manual download stays out: that path returns the error on its own HTTP response |
| `GET/PUT` | `/api/v1/config` | `handleConfig` | `endpoint_config.go` — `GET` answers the qBittorrent password and API key as `"__saved__"`, and a `PUT` carrying it keeps the saved value ([decisions/143](decisions/143-the-qbittorrent-password-and-api-key-come-back.md)); an empty `qbittorrent_url` becomes the default before that. The `PUT` always validates the qBittorrent settings (`validateQBittorrent`) and answers no `restart_required`: nothing in the config needs a restart |
| `GET` | `/api/v1/config/priorities/defaults` | `handlePriorityDefaults` | `endpoint_priorities.go` |
| `PUT` | `/api/v1/config/priorities` | `handleUpdatePriorities` | `endpoint_config.go` — writes `priorities` and nothing else, so the Priorities page skips the full PUT's folder probes and qBittorrent/Shoko checks (an unplugged drive elsewhere would refuse a reorder). The body is decoded over the saved lists, so a list it leaves out keeps its value. It and the notifications PUT go through `savePart`, under `Server.configMu` with `PUT /config` and the Shoko sign-in, so two writes don't drop each other. `PUT /config` still writes every field from what its page loaded, these two included ([decisions/161](decisions/161-priorities-and-notifications-save-only-their-part.md)). CLI `priorities set` |
| `PUT` | `/api/v1/config/notifications` | `handleUpdateNotifications` | `endpoint_config.go` — the webhooks and the batch window only, the batch window checked as in `PUT /config`. CLI `notifications set` |
| `GET` | `/api/v1/animes` | `handleAnimes` | `endpoint_animes.go` — `next_airing_at` is a **timestamp**, not a countdown: the response is cached 60s and a precomputed counter would freeze. `media_status` is AniList media status, copied at merge; the dashboard type filter is client-side (`lib/utils/status.ts`). Search by `alt_names` is client-side. `episodes_downloaded` is **files on disk right now**, not a lifetime total: it DROPS when the daemon prunes watched episodes, so `released - downloaded` is not "still to download" — `episodes_pending` is ([decisions/088](decisions/088-the-progress-bar-derives-downloaded-from-episodes.md)). `episodes_watched`/`episodes_pending` are the **combined** view (lowest progress across accounts); `accounts` carries each account's own pair, which the dashboard user filter projects onto (`scopeToAccounts`). `accounts` holds only the accounts that have the anime in a **download** status — orphans included, cut by `inStatuses`, and an orphan's combined `episodes_watched` is the lowest among those kept accounts, not among every account — unlike `/animes/{id}/episodes`, which lists any status. Header `X-Failed-Accounts` (`FailedAccountsHeader`): comma-separated `<source>:<username>` of the accounts whose list fetch failed for this response; absent when none did. The body stays the bare array ([decisions/125](decisions/125-the-dashboard-user-filter-re-projects-progress.md)). `recent` (optional): the episodes downloaded in the last `recent_shelf_days` and still above the watch progress, as `ranges` (inclusive runs), `is_batch` and `downloaded_at`, computed after the merge by `recentShelf`, and the same per account in `accounts[].recent` for the user filter ([decisions/151](decisions/151-the-recents-shelf-is-derived-in-get-animes-after.md)) |
| `GET` | `/api/v1/anilist/search?q=&include_unreleased=` | `handleAniListSearch` | `endpoint_anilist_search.go` — a term shorter than 3 chars returns an empty list, **not** 400. `block_reason` per result (`""` = addable); `blacklisted` marks one on the app's blacklist, which is not a block: the add asks first |
| `GET/POST` | `/api/v1/books` | `handleBooks` | `endpoint_books.go` — GET: `enabled` (`books_enabled`), the followed `titles` — added by hand or on a reading list, each with its record, its `lists` (account, status, volumes and chapters read) and AniList `media` (nil when AniList can't be read, then `media_error`) — and the last book check's `lists_read_at` and `check_error` ([decisions/230](decisions/230-the-book-check-runs-right-after-each-anime-check.md)). POST follows a title by hand, 201: `{media_id}`, an id the search shows (AniList's or a Kitsu title's), or `{name, kind}`, any series ([decisions/296](decisions/296-a-book-title-can-be-followed-without-anilist-under.md)); 409 `ALREADY_FOLLOWED`, 404 `NOT_FOUND`, 400 `INVALID_BODY`, `VALIDATION_ERROR`. CLI `books`, `books add` ([decisions/229](decisions/229-book-titles-are-anilist-manga-media-kept-in-tables.md)) |
| `GET` | `/api/v1/books/search?q=` | `handleBookSearch` | `endpoint_books.go` — the manga, one-shots and light novels of AniList, then Kitsu's that aren't among them, each with its `kind`, `source` (`anilist`, `kitsu`), `followed` and `followed_id`; fails only when neither site can be read; a term under 3 chars returns an empty list. CLI `books search` |
| `GET` | `/api/v1/books/daily` | `handleBookDaily` | `endpoint_books.go` — `{enabled, last, waiting}`: whether the daily scan is on (`books_enabled` and `book_daily_scan`), the last scan (`sweep_read_at`, `at`, each release's `verdict` taken/skipped/failed, `reason`, `kind`, `media_id`, `title`, and `followed_id`, the followed title it belongs to now), and whether it judges its sweep again soon. CLI `books daily` |
| `GET`, `POST` | `/api/v1/books/past-scan` | `handleBookPastScan` | `endpoint_books.go` — the past scan ([decisions/292](decisions/292-the-past-book-scan-reads-english-literature-by.md)). GET: the running or last run since start (`running`, `request`, `started_at`, `finished_at`, `end` finished/pages/budget/stopped/error, `error`, `pages_read`, `judged`, `taken`, `taken_bytes`, `releases` taken and failed then the latest 200 skipped, `skipped` counts by reason). POST `{query?, pages?, min_seeders?, max_gb?}` starts one in the background (202, the request with its defaults: 10 pages, `min_seeders` but at least 1, 50 GiB). 409 `PAST_SCAN_RUNNING`, `BOOKS_OFF`, `NO_BOOKS_FOLDER`; 400 `VALIDATION_ERROR` (more than 100 pages). CLI `books past-scan`, `books past-scan start` |
| `POST` | `/api/v1/books/past-scan/stop` | `handleBookPastScanStop` | `endpoint_books.go` — stops the running past scan after the release it is on; `{stopped}` false when none runs. CLI `books past-scan stop` |
| `GET/DELETE` | `/api/v1/books/{id}` | `handleBook` | `endpoint_books.go` — a followed title; DELETE stops following a title added by hand (its volumes stay; one also on a reading list stays followed); 404 `NOT_FOLLOWED`, 409 `ON_A_LIST` for a title only on a list. CLI `books show`, `books remove --yes` |
| `GET` | `/api/v1/books/{id}/candidates?q=` | `handleBookCandidates` | `endpoint_books.go` — the title's releases on Nyaa's Literature (English-translated, sorted by size, 2 pages), matched on the parsed release titles; bundles, video and audiobooks left out. The rows are kept 10 minutes for the download. CLI `books candidates` ([decisions/231-a-book-torrent-follows-the-oped-pattern-and-lands.md](decisions/231-a-book-torrent-follows-the-oped-pattern-and-lands.md)) |
| `GET` | `/api/v1/books/{id}/candidates/{nyaaId}` | `handleBookCandidateFiles` | `endpoint_books.go` — the release's file list (kept, decisions/163), each file's kind, format, volumes and whether a download takes it (one format per volume, `book_formats`). CLI `books candidate` |
| `POST` | `/api/v1/books/{id}/download` | `handleBookDownload` | `endpoint_books.go` — `{nyaa_id, magnet?, name?, size_bytes?, skip_files?}`: adds the release into the title's books folder in the Komga layout (201, its `book_downloads` record); follows the title by hand if needed. 409 `NO_BOOKS_FOLDER`, `ALREADY_TAKEN`, `INSUFFICIENT_DISK_SPACE`; 400 `NOT_A_BOOK_RELEASE`; 404 `NO_CANDIDATE`. CLI `books download` |
| `POST` | `/api/v1/books/{id}/get-now` | `handleBookGetNow` | `endpoint_books.go` — the title's search now, outside the queue and its budgets, and the fixed rule over what it finds: `{added, missing, error}`. 404 `NOT_FOLLOWED`, 409 `NO_BOOKS_FOLDER`. CLI `books get-now` ([decisions/232-a-book-titles-missing-volumes-are-picked-by-the.md](decisions/232-a-book-titles-missing-volumes-are-picked-by-the.md)) |
| `GET/PUT` | `/api/v1/books/{id}/settings` | `handleBookSettings` | `endpoint_books.go` — partial PUT `{auto_download: on\|off\|default, root: <books folder>\|""}`; 400 `NOT_A_BOOKS_FOLDER`, `VALIDATION_ERROR`. CLI `books settings auto-download\|root` |
| `POST` | `/api/v1/standalone-animes` | `handleStandaloneAnimeAdd` | `endpoint_standalone_animes.go` — body `{"media_id":21,"magnet":"…"}` with `magnet` optional; optional `name`/`nyaa_id`/`size_bytes` for coverage and the disk guard, and `category`, the row's Nyaa category, for the release's parse ([decisions/181](decisions/181-a-releases-subtitle-defaults-follow-its-nyaa.md)) (no `name` → the magnet's `dn`; a one-episode entry with no readable range still records episode 1, [decisions/123](decisions/123-a-one-episode-entry-covers-episode-1-even-when-the.md)). No magnet: the anime is tracked and **follows the search queue**: the answer is `{"added": 0, "queued": true}` and a check starts at once for its local look in the stored sweeps; `"now": true` ("Download now") auto-picks at once instead (CLI `animes add --now`, [decisions/194](decisions/194-an-anime-the-app-hasnt-seen-gets-a-local-look.md)). Magnet: 409s first, then `DownloadStandaloneAnimeWithMagnet` adds the torrent then writes the id (not the handler); records only covered aired episodes. 400 `INVALID_MAGNET` if the value lacks the `magnet:` prefix. Answers `{"added": N}`; 409 `LIBRARY_NOT_CONFIGURED` / `ALREADY_STANDALONE` / `ALREADY_TRACKED` / `ALREADY_DOWNLOADED` A blacklisted anime is refused with 409 `BLACKLISTED` unless the body has `"unblacklist": true`, which lifts it first (CLI: `animes add --unblacklist`). `queue` puts the anime in that download queue before its first search (400 `QUEUE_NOT_FOUND`; CLI `animes add --queue`). `skip_files` (magnet only, else 400 `INVALID_SKIP_FILES`): the torrent files unticked in the picker, by Nyaa's paths; qBittorrent never downloads them, the disk guard counts the rest, and an episode left with no file gets no record; file choice always works, there is no `FILE_SELECTION_UNSUPPORTED` ([decisions/165](decisions/165-a-torrents-files-are-chosen-with-qbittorrents-file.md)). CLI `animes add --skip-file` |
| `DELETE` | `/api/v1/standalone-animes/{id}?delete_episodes=<bool>` | `handleStandaloneAnimeRemove` | `endpoint_standalone_animes.go` — without `delete_episodes` the episodes stay and are marked `ManuallyManaged`. Either way the anime's `blocked_episodes` entries are cleared (`clearAnimeBlocks`) — not in `RemoveStandaloneAnime`, which the pass also calls when the anime enters a list and the blocks must stay |
| `DELETE` | `/api/v1/animes/{id}?delete_files=<bool>&blacklist=<bool>` | `handleAnimeDelete` | `endpoint_blacklist.go` — a standalone is removed (`removeStandaloneAnime`, shared with the route above). A list anime can't be: `delete_files` deletes and **blocks** its episodes, `blacklist` blacklists it, neither = 409 `ON_A_LIST`. CLI: `animes remove` ([decisions/155](decisions/155-the-apps-blacklist-stops-checking-and-downloading.md)) |
| `GET` | `/api/v1/reviews?anime=` | `handleReviews` | `endpoint_reviews.go` — the releases held for review (the `reviews` table, newest first; [decisions/172](decisions/172-a-close-but-unsure-name-is-held-for-review.md)); with `anime`, also its remembered `rejected`. CLI `reviews list`. A held release with `kind: "large"` is a sure match over `ask_first_above_gb` waiting for the user's OK ([decisions/196](decisions/196-a-download-over-the-ask-first-size-waits-for-the.md)) |
| `POST` | `/api/v1/reviews/{id}/accept` | `handleReviewAccept` | `daemon.AcceptHeld`: one episode through `ManualDownloadEpisodeWithMagnet`, a pack or movie through its own range, recording **only** the episodes it was held for; the title becomes a learned alias ([decisions/173](decisions/173-an-anime-s-aliases-are-searched-last-and-matched.md)) and the other held releases of that title leave the list. Origin `review` in the `releases` table. 404 `REVIEW_NOT_FOUND`. CLI `reviews accept`. A `large` one keeps no alias and records origin `approved` |
| `POST` | `/api/v1/reviews/{id}/reject` | `handleReviewReject` | `{remember_release, remember_title}`, both optional and independent; neither only takes it off the list. CLI `reviews reject --release --title`. On a `large` one, `remember_release` is Skip: the pass then leaves that release out (`daemon.withoutUserSkipped`). CLI `reviews skip` |
| `DELETE` | `/api/v1/reviews/rejections?anime=&name=\|title=` | `handleReviewRejection` | undoes one rejection. CLI `reviews unreject` |
| `GET` | `/api/v1/found-files` | `handleFoundFiles` | `endpoint_found.go` — the found files (the `found_files` table) and the running or last scan ([decisions/215](decisions/215-a-file-already-on-disk-is-tied-to-its-nyaa.md)). CLI `found list` |
| `POST` | `/api/v1/found-files/scan` | `handleFoundScan` | `{folder}`, absolute, any folder; 202, the scan runs in the background (`daemon.StartFoundScan`); 409 `SCAN_RUNNING`. Scanning a folder again queues its unmatched and failed files again: each is read again against its anime's candidates, and a walked category that didn't ask for its episode is searched again for it ([decisions/287](decisions/287-a-file-that-joins-a-fresh-candidate-set-is-read.md)). CLI `found scan` |
| `POST` | `/api/v1/found-files/{id}/anime` | `handleFoundAnime` | `{anime_id, same_folder}`: the anime by hand (every file of the folder not adopted with `same_folder`); 404 `ANIME_NOT_FOUND` when AniList has none. CLI `found anime [--folder]` |
| `POST` | `/api/v1/found-files/{id}/torrent` | `handleFoundTorrent` | `{nyaa}`: a Nyaa id or `/view/<id>` address the file came from, tried alone with no search; needs the anime first. CLI `found torrent` |
| `POST` | `/api/v1/found-files/{id}/retry` | `handleFoundRetry` | an unmatched or failed file waits again, with a new search. CLI `found retry` |
| `DELETE` | `/api/v1/found-files/{id}` | `handleFoundForget` | takes the entry off the list; the file, and an adopted torrent and its records, stay. CLI `found forget` |
| `GET/POST/DELETE` | `/api/v1/animes/{id}/aliases` | `handleAnimeAliases` | `endpoint_anime_aliases.go` — in `anime_settings`; POST adds a **typed** alias, 409 `TYPED_ALIASES_OFF` while `typed_aliases` is off, 409 `ALIAS_EXISTS`; DELETE `?name=` removes any. CLI `animes aliases` |
| `GET/POST` | `/api/v1/blacklist` | `handleBlacklist` | `endpoint_blacklist.go` — the app's blacklist, newest first; POST `{"media_id":21}` blacklists and pauses the anime's unfinished torrents (`daemon.BlacklistAnime`). CLI: `blacklist`, `blacklist add` |
| `DELETE` | `/api/v1/blacklist/{id}` | `handleBlacklistRemove` | `endpoint_blacklist.go` — lifts it and resumes what it paused (`daemon.LiftBlacklist`); 404 `NOT_BLACKLISTED`. CLI: `blacklist remove` |
| `GET/POST` | `/api/v1/queues` | `handleQueues` | `endpoint_queues.go` — GET: the download queues in their order, each with `id`, `name`, `default`, `animes` (media ids; `[]` on the default queue, which holds every other anime) `priorities` (the default queue's are `config.json`'s) and `nyaa_sections` (the queue's own Nyaa categories; null follows `config.json`'s, always on the default queue). POST `{"name"}`: a new queue at the end, ranking as a copy of the default's; 409 `QUEUE_EXISTS` for a name already used (case ignored). 503 `QUEUES_UNAVAILABLE` without a store ([decisions/164](decisions/164-download-queues-search-in-their-order-and-rank.md)). CLI `queues`, `queues add` |
| `PUT` | `/api/v1/queues/order` | `handleQueueOrder` | `{"ids": [...]}`, every queue once, first to search first. CLI `queues order` |
| `PUT/DELETE` | `/api/v1/queues/{id}` | `handleQueue` | PUT `{"name"}` renames (the id stays). DELETE moves the queue's anime to the default queue (`{"moved_to_default": N}`); 400 `DEFAULT_QUEUE` for the default. CLI `queues rename`, `queues delete --yes` |
| `PUT`/`DELETE` | `/api/v1/queues/{id}/nyaa-sections` | `handleQueueNyaaSections` | `endpoint_queue_sections.go` — PUT `{"categories": [...], "trusted_only"}` gives the queue its own Nyaa categories (saved in the fallback order; an empty list is 400, an unknown name 400); DELETE follows `config.json`'s `nyaa_sections` again. `default` is 400 `DEFAULT_QUEUE_IS_GLOBAL`: it is the global setting. `GET /queues` lists each queue's `nyaa_sections` (null = global) ([decisions/180](decisions/180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)). CLI `queues categories set/global` |
| `PUT`/`DELETE` | `/api/v1/queues/{id}/right-away` | `handleQueueRightAway` | `endpoint_procurement.go` — PUT `{"on": bool}` gives the queue its own right-away download for airing anime (Nyaa's RSS feed on every check), DELETE follows `config.json`'s `right_away_airing`; `default` is 400 `DEFAULT_QUEUE_IS_GLOBAL` ([decisions/193](decisions/193-the-right-away-download-reads-nyaas-rss-feed-on.md)). CLI `queues right-away set/global` |
| `PUT`/`DELETE` | `/api/v1/queues/{id}/limits` | `handleQueueLimits` | `endpoint_queue_limits.go` — PUT `{"max_episode_torrent_size_gb", "max_batch_torrent_size_gb", "min_seeders"}` (each optional) gives the queue its own hard limits, DELETE makes it follow `config.json`'s; 400 `DEFAULT_QUEUE_IS_GLOBAL` for the default queue. Every path that judges an anime does it with `DownloadQueue.Limited(configs)` ([decisions/197](decisions/197-the-pack-ceiling-is-a-queues-own-when-it-has-one.md)) |
| `GET`/`POST` | `/api/v1/lists` | `handleLists` | `endpoint_lists.go` — every list with `members` (the media ids it holds now, `daemon.ListMembers`); POST `{"name"}` makes an empty one (409 `LIST_EXISTS` on a name taken, case-insensitive). CLI `lists`, `lists add` ([decisions/199](decisions/199-a-list-made-in-the-app-is-its-sources-plus-the.md)) |
| `PUT`/`DELETE` | `/api/v1/lists/{id}` | `handleList` | PUT saves the **whole** list (name, sources, anime, except; the id stays), refusing a bad source (`ListSource.Validate`); DELETE removes it. CLI `lists rename`, `lists source add\|remove`, `lists anime add\|remove`, `lists except add\|remove`, `lists delete` |
| `GET`/`POST` | `/api/v1/filters` | `handleFilters` | `endpoint_filters.go` — every filter; POST `{"name"}` makes one enabled, priority 0, on no list (409 `FILTER_EXISTS`). CLI `filters`, `filters add` ([decisions/200](decisions/200-a-release-is-taken-by-the-highest-priority-filter.md)) |
| `PUT`/`DELETE` | `/api/v1/filters/{id}` | `handleFilter` | PUT saves the **whole** filter (`Filter.Validate`; every list it names must exist, 400 `LIST_NOT_FOUND`); DELETE removes it. Deleting a list takes it out of every filter (`daemon.DropListFromFilters`). CLI `filters rename\|enable\|disable\|priority\|lists\|set\|delete` |
| `GET` | `/api/v1/animes/{id}/filters` | `handleAnimeFilters` | `{lists, filters}`: the lists that hold the anime now and the enabled filters that apply to it, best priority first (`daemon.AnimeListsAndFilters`). CLI `filters for` |
| `PUT`/`DELETE` | `/api/v1/queues/{id}/op-ed` | `handleQueueOPED` | `endpoint_oped.go` — PUT `{"on": bool}` gives the queue its own creditless opening/ending download, DELETE follows `config.json`'s `download_op_ed`; `default` is 400 `DEFAULT_QUEUE_IS_GLOBAL`. `GET /queues` lists each queue's `op_ed` (null = global) ([decisions/211](decisions/211-a-finished-animes-creditless-openings-and-endings.md)). CLI `queues op-ed get/set/global` |
| `GET`/`POST` | `/api/v1/animes/{id}/op-ed` | `handleAnimeOPED` | `endpoint_oped.go` — GET (`daemon.GetOPEDStatus`): `enabled` and `source` (`anime`, `queue`, `global`), `inherited` (what the anime gets without its own), the `record`, `in_library` (its torrent is in qBittorrent or released), `in_pack`, and the search queue's OP/ED entry (`queued`, `next_search_at`, `last_search_at`). POST (`daemon.GetOPEDNow`): searches now, outside the queue and its budget, whatever the setting, and adds the torrent with only its creditless files; 200 `{found, release, hash, files, candidates, checked}` (`found: false` is no error), 409 `OP_ED_TAKEN` / `OP_ED_IN_PACK`, 503 `OP_ED_UNAVAILABLE` ([decisions/211](decisions/211-a-finished-animes-creditless-openings-and-endings.md)). CLI `animes op-ed status/get` |
| `GET`/`POST` | `/api/v1/sweep` | `handleSweep` | `endpoint_procurement.go` — GET: the last sweep (`read_at`, `rows`, `requests`, `oldest`, the categories it couldn't read), `next_at` (null while the loop is stopped), `running`, the `categories` the next one reads. POST: a sweep now, in the background, then a check; 409 `SWEEP_RUNNING` ([decisions/190](decisions/190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)). CLI `sweep`, `sweep run` |
| `GET` | `/api/v1/search-queue` | `handleSearchQueue` | `endpoint_procurement.go` — `budget`, `period`, `used`, `budget_left`, `spacing_seconds`, `next_search_at` (null with nothing waiting or the loop stopped), `open` (a window holds now), `running`, `last_search_at`, `entries` oldest first ([decisions/191](decisions/191-the-search-queue-runs-the-online-searches-on-its.md)). CLI `search-queue` |
| `PUT` | `/api/v1/queues/{id}/priorities` | `handleQueuePriorities` | The queue's ranking, decoded over its saved one; for `default` it writes `config.json`'s `priorities` through `savePart`, like `PUT /config/priorities`. CLI `queues priorities set` (one queue or several) |
| `PUT` | `/api/v1/animes/{id}/queue` | `handleAnimeQueue` | `{"queue": "<id>"}` (`default` or `""` for the default queue); the anime need not be tracked. 400 `QUEUE_NOT_FOUND`. CLI `animes queue` |
| `GET/PUT` | `/api/v1/animes/{id}/settings` | `handleAnimeSettings` | `endpoint_anime_settings.go` — partial PUT: `progress`, `shoko` (a Shoko match by hand: `series_id`+`offset`, `none`, or `auto` to clear), `shoko_pack_episodes` (`download`, `remove`, or `default` to clear), `root` (a download folder's name, `""` to drop it, [decisions/154](decisions/154-several-download-roots-each-placement-records-its.md)), and `op_ed` (`on`, `off`, or `default` to follow the queue, [decisions/211](decisions/211-a-finished-animes-creditless-openings-and-endings.md)). CLI: `animes settings` |
| `GET` | `/api/v1/animes/{id}/releases` | `handleAnimeReleases` | `endpoint_anime_releases.go` — one card per torrent the anime's episode records point at, joined by hash with the `releases` table and the client's list (state: downloading, queued, seeding, stopped, released, missing), then, with `keep_removed_release_cards`, the recorded torrents of the anime nothing points at any more (`removed`). `recorded: false` = added before the store existed: name and size from the client, tags parsed from that name. CLI: `animes releases` |
| `POST` | `/api/v1/animes/{id}/debug` | `handleAnimeDebug` | `endpoint_anime_debug.go` — the `--debug-anime` pass run by the live daemon; trace goes to the daemon log, summary in the response. Minutes long: `Client.RunAnimeDebug` uses its own timeout, not the client's 30s |
| `GET` | `/api/v1/animes/{id}/episodes` | `handleAnimeEpisodes` | `endpoint_anime_episodes.go` — `in_shoko`/`shoko_file` per episode and a `shoko` block (status, series, offset, by hand), both from the last pass's `ShokoService.AnimeStatus`, `handed_to_shoko` from the record (downloaded into Shoko's drop folder, "Waiting for Shoko" until `in_shoko`, [decisions/152](decisions/152-a-library-that-is-a-shoko-drop-folder-releases.md)), and in the `shoko` block the pack choice (`pack_episodes`, `keep_pack_episodes`, `keep_pack_episodes_default`, [decisions/153](decisions/153-a-packs-episodes-already-in-shoko-are-removed-for.md)); `accounts` is every configured account that has the anime, in **any** list status, each with its own status/progress/score (the "On lists" panel). The top-level `status` is one arbitrary account's: read `accounts` instead. `score` is 0–10 whatever the account's own format; `score_raw` + `score_format` are the same score in the account's own format (MAL: always `POINT_10`), absent when the format is unknown (old cache snapshots), and the screen then falls back to `score`. Only `getMediaListEntry` asks for them (`score(format: POINT_10_DECIMAL)`, `rawScore: score`, `user { avatar mediaListOptions { scoreFormat } }`); every other query leaves them empty. `waiting` (`sweep`\|`queue`) marks an aired, unwatched, missing episode not in Shoko or blocked, with `next_sweep_at`, only on a daemon with the sweep and for an anime the last check followed ([decisions/209](decisions/209-get-now-takes-a-waiting-episode-the-way-the-check.md)) |
| `GET` | `/api/v1/animes/{id}/torrent-candidates?q=` | `handleTorrentCandidates` | `endpoint_torrent_candidates.go` — ranked whole-title list, cap 8. Empty `items` is 200 (`[]`, not null). `{id}` need not be tracked. `q` skips title variants and season/part. `queue` searches and ranks as that download queue would (its Nyaa categories too), for Add anime before the anime is in it ([decisions/164](decisions/164-download-queues-search-in-their-order-and-rank.md)); every item carries its Nyaa `category`, which the add sends back; without it, the anime's own queue ranks, as the pass does. Does not fetch `/view/<id>`. `media` is the AniList identity already fetched for the search (title, `cover_image` medium, format, episodes). 502 `NYAA_UNAVAILABLE`. 404 `ANIME_NOT_FOUND` |
| `GET` | `/api/v1/animes/{id}/episodes/{episodeNumber}/torrent-candidates?q=` | `handleEpisodeTorrentCandidates` | `endpoint_torrent_candidates.go` — the single-episode picker: `daemon.PreviewEpisodeTorrents` runs the pass's own `searchNyaaForSingleEpisode` (or `q` through `nyaa.ScrapNyaa` with the episode number), ranked by `rankResults`, cap 8, with **no** size or seeder filter: a hand pick ignores them ([decisions/160](decisions/160-a-manual-episode-download-ignores-the-size-and.md)). The pick goes through `POST …/episodes/{episodeNumber}/replace`. CLI `animes episode-candidates` |
| `GET` | `/api/v1/animes/{id}/torrent-candidates/{nyaaId}` | `handleTorrentCandidateDetail` | sanitised Nyaa page + file list. `{nyaaId}` digits only. `{id}` is the seed of the `mapping`: with two videos or more, `daemon.MapTorrentFiles` places them on `{id}`'s franchise group (`megapack: true` when two entries get files; absent when AniList can't give the group, the rest of the detail still answers). `files` is `[]` not null. 404 `TORRENT_NOT_FOUND`. CLI `animes candidate` |
| `POST` | `/api/v1/animes/{id}/episodes/{episodeNumber}/download` | `handleDownloadEpisode` | `endpoint_episode_actions.go` |
| `POST` | `/api/v1/animes/{id}/episodes/{episodeNumber}/redownload` | `handleRedownloadEpisode` | `endpoint_episode_actions.go` |
| `DELETE` | `/api/v1/animes/{id}/episodes/{episodeNumber}` | `handleDeleteEpisode` | `endpoint_episode_actions.go` |
| `POST` | `/api/v1/animes/{id}/episodes/batch-delete` | `handleBatchDeleteEpisodes` | `endpoint_episode_batch.go` — `{"episodes":[…]}`, same result as N single deletes in ONE `RemoveEpisodesWithLinks`. Parallel single deletes could each see the other episodes of a shared pack and leave it on disk. An episode not downloaded → 404, nothing removed |
| `POST` | `/api/v1/animes/{id}/episodes/batch-redownload` | `handleBatchRedownloadEpisodes` | `endpoint_episode_batch.go` — removes the downloaded ones in one call (aborts on failure, like the single redownload), then downloads each; a failure does not stop the rest. Answers `{redownloaded, failed}`. One Nyaa search per episode: `Client.sendSlow` |
| `POST` | `/api/v1/animes/{id}/episodes/{episodeNumber}/release` | `handleReleaseEpisode` | `endpoint_episode_actions.go` |
| `POST` | `/api/v1/animes/{id}/episodes/{episodeNumber}/replace` | `handleReplaceEpisodeWithMagnet` | `endpoint_episode_actions.go` — `{magnet}` plus the picker's `name`, `nyaa_id`, `size_bytes` and `category`. 409 `EPISODE_FILE_UNTICKED` when the magnet is a torrent the app already has with this episode's file unticked: it is ticked again from Downloads ([decisions/165](decisions/165-a-torrents-files-are-chosen-with-qbittorrents-file.md)) |
| `POST` | `/api/v1/animes/{id}/episodes/{episodeNumber}/find-again` | `handleFindAgainEpisode` | `endpoint_find_again.go` — `daemon.FindAgainEpisodeNow`: the check's single-episode search, limits included, best release by the queue ranking; answers `{episodes:[{episode, outcome: replaced\|added\|same\|none, name}]}`. The old release stays until the new one is organized ([decisions/208](decisions/208-find-again-keeps-the-old-release-until-the-new-one.md)). CLI `animes find-again <id> --episode N` |
| `POST` | `/api/v1/animes/{id}/episodes/{episodeNumber}/get-now` | `handleGetEpisodeNow` | `endpoint_find_again.go` — `daemon.GetEpisodeNow`: an aired episode the app waits for (the next sweep or the search queue) is searched now and its best release downloads as the check's own record, never replacing; 409 `EPISODE_NOT_WAITING` for one downloaded, blocked, watched, not aired or in Shoko, or of an anime the last check didn't follow (`FollowedByCheck`) ([decisions/209](decisions/209-get-now-takes-a-waiting-episode-the-way-the-check.md)). CLI `animes get-now <id> <episode>` |
| `POST` | `/api/v1/animes/{id}/find-again` | `handleFindAgainAnime` | `endpoint_find_again.go` — `daemon.FindAgainAnimeNow`: one anime search, each aired episode's best release (pack or single), missing ones added; same answer. CLI `animes find-again <id>` |
| `POST` | `/api/v1/animes/{id}/replace` | `handleReplaceAnimeWithMagnet` | `endpoint_episode_actions.go` — `{magnet}`, plus the torrent picker's `name`, `nyaa_id`, `size_bytes` and `category` (as `POST /standalone-animes`): with a Nyaa id the release is recorded as a pick with its Nyaa page, without one as a pasted magnet ([decisions/150](decisions/150-what-a-torrent-was-is-recorded-once-per-info-hash.md)). `skip_files` as on `POST /standalone-animes`, checked before the anime's episodes are deleted (CLI `animes replace --skip-file`) |
| `POST` | `/api/v1/check` | `handleCheck` | `endpoint_check.go` |
| `POST` | `/api/v1/library/adopt` | `handleLibraryAdopt` | `endpoint_library.go` — the user's word that the folder at `completed_anime_path`, held because it isn't the library on record (its marker gone), is the new library: marked, the swap latched, a check started (200 `{path}`). 409 `LIBRARY_NOT_HELD` when it already is the library, 409 `LIBRARY_UNAVAILABLE` when missing or not writable. CLI `library adopt --yes` ([decisions/290](decisions/290-a-library-folder-that-isnt-the-library-on-record.md)) |
| `POST` | `/api/v1/daemon/start` | `handleDaemonStart` | `endpoint_daemon_start.go` — 400 `ALREADY_RUNNING` only while the loop is started (`loopStarted`), never on the status alone: a manual check with the loop stopped reads `checking`, and Start then starts the loop ([decisions/274](decisions/274-start-and-stop-decide-on-whether-the-loop-is.md)). CLI `loop start` |
| `POST` | `/api/v1/daemon/stop` | `handleDaemonStop` | `endpoint_daemon_stop.go` — 400 `ALREADY_STOPPED` whenever the loop is not started (`loopStarted`), never on the status alone: a manual check with the loop stopped reads `checking`, Stop has nothing to stop, and the answer says the running check finishes on its own (the web UI shows it as the error toast, the CLI as its error) ([decisions/274](decisions/274-start-and-stop-decide-on-whether-the-loop-is.md)). CLI `loop stop` |
| `GET` | `/api/v1/logs?lines=&file=` | `handleLogs` | `endpoint_logs.go` — `{lines}`, oldest first, raw (the user's own viewer; the export is what gets redacted). `file` reads an older, rotated file by its name from `/logs/files` (`diagnostics.TailDaemonLogFile`, decompressed): only a listed name is read, anything else is 404 `LOG_FILE_NOT_FOUND`. CLI `logs [--file NAME]` |
| `GET` | `/api/v1/logs/files` | `handleLogFiles` | `endpoint_logs.go` — `diagnostics.DaemonLogFiles`: `daemon.log` (`current`), then lumberjack's `daemon-<time>.log.gz` newest first, each with `size` (on disk) and `ended` (from the name; daemon.log's modification time). CLI `logs files` |
| `GET/POST` | `/api/v1/folders?path=` | `handleFolders` | `endpoint_folders.go` — the folder picker: GET lists a folder's folders on the daemon's machine (the container's, in Docker or an LXC), hidden ones left out, sorted, with `parent` (`""` at a root) and `writable` (`files.CanWriteDir`: `access(2)`, nothing written; [decisions/224](decisions/224-the-folder-picker-lists-the-daemons-whole-file.md)); no path is `/`, the drives on Windows. 400 `INVALID_PATH` (relative, or a file), 404 `PATH_NOT_FOUND`, 403 `PERMISSION_DENIED`. POST `{"path"}` creates one in an existing parent (409 `FOLDER_EXISTS`). CLI `folders [PATH]`, `folders create PATH` |
| `GET` | `/api/v1/logs/export?titles=&since=` | `handleLogsExport` | `endpoint_diagnostics.go` — a zip download, not the JSON envelope: `diagnostics.ExportLogs` (README.txt, report.md, `logs/daemon.log` with every rotated file and the request lines, the crash files, and with titles the qBittorrent, Firefox and KasmVNC logs). Reads files only, like the report; the journal is listed as missing because the service's user can't read it. `since` is `24h`, `90m` or `7d`; 400 `INVALID_PARAMETER` otherwise. CLI `logs export` ([decisions/222](decisions/222-the-log-level-is-a-config-field-applied-while-the.md)) |
| `GET` | `/api/v1/diagnostics?titles=<bool>&error=&context=&anime=` | `handleDiagnostics` | `endpoint_diagnostics.go` — `{bundle, environment}`. `titles` defaults to on; `error`/`context`/`anime` are the error toast's, echoed into the bundle's Context section after redaction |
| `DELETE` | `/api/v1/diagnostics/crash` | `handleDiagnosticsCrash` | `endpoint_diagnostics.go` — moves `crash-pending.log` to `crashes/`. Idempotent; answers the usual 200 envelope, not 204, because `apiRequest` always parses the body |
| `POST` | `/api/v1/notifications/webhooks/preview` | `handleNotificationWebhookPreview` | `endpoint_notifications.go` — renders the preset in the BODY (the unsaved form) with the test fire's sample values; sends nothing and reads no config |
| `POST` | `/api/v1/notifications/webhooks/{name}/test` | `handleNotificationWebhookTest` | `endpoint_notifications.go` |
| `GET` | `/api/v1/torrents` | `handleTorrents` | `endpoint_torrents.go` — `status` is qBittorrent's state mapped by `qbitStatusSlug` (`queued` is qBittorrent's own queue: the app has none). `status: "moving"` with `move_progress` (0–1) is qBittorrent's `moving` state, a finished staged torrent going from the incomplete folder into the library; `withMoveProgress` measures the bytes already at the final paths ([decisions/145](decisions/145-with-qbittorrent-a-staged-torrent-downloads-into.md)). There is no `stopping` slug. Each row's `kind` is `book` (a `book_downloads` record or a book placement, with `book_title` and `book_id`) or `anime`: the Downloads page lists the switcher's section only ([decisions/295](decisions/295-books-folders-are-set-apart-from-anime-each-taking.md)) |
| `POST` | `/api/v1/torrent-client/test` | `handleTorrentClientTest` | `endpoint_torrent_client.go` — signs in to qBittorrent, reads its versions and writes a probe file in the library to check qBittorrent sees it (`torrents.TestQBittorrent`, through `app/getDirectoryContent`). Optional body: the qBittorrent settings being edited (`qbittorrent_url`, user, password, key, `qbittorrent_path_map`, `completed_anime_path`), so the web UI tests before saving; a secret sent as the placeholder uses the saved one. 502 `TORRENT_CLIENT_UNREACHABLE` when it can't connect or sign in; 200 with `problem` when connected but too old or not seeing the library. Also answers qBittorrent's own download queue (`queueing_enabled`, `max_active_downloads`) and `disk_io_type` (absent when it didn't answer its preferences), `sign_in` (`api_key` or `password`), and with `incomplete_path` a second probe there (`incomplete_checked`, `incomplete_visible`, `incomplete_path`). The body takes `incomplete_path` too. Saves nothing. CLI: `torrents test` |
| `POST` | `/api/v1/shoko/login` | `handleShokoLogin` | `endpoint_shoko.go` — `{url, username, password}`: signs in to Shoko (`shoko.Login`) and saves only `shoko_url` and the API key Shoko returns, never the password. 400 `SHOKO_LOGIN_REFUSED` on a refused login, 502 `SHOKO_UNREACHABLE`. CLI: `shoko login` (password on stdin) |
| `GET` | `/api/v1/shoko/status` | `handleShokoStatus` | `endpoint_shoko.go` — on/off, signed in, the last sync and full sync, the last error, how many series and owned episodes of followed anime, and the event watcher (`watching`, `last_event`, `watch_error`); the last import request (`last_import_request`, `import_error`), Shoko's import folders as last read (`import_folders`, each with `app_path` through `shoko_path_map`; `import_folders_error`), and each saved anime download folder (books folders are not Shoko's) and the Shoko folder holding it (`download_roots`: `in_shoko`, `folder_id`, `folder_name`). Never the key. CLI: `shoko status` |
| `POST` | `/api/v1/shoko/sync` | `handleShokoSync` | `endpoint_shoko.go` — starts a check pass that syncs first; `{"full": true}` reads all of Shoko again (`ShokoService.RequestFullSync`). 202; 503 without the service. CLI: `shoko sync [--full]` |
| `POST` | `/api/v1/torrents/redownload-missing` | `handleTorrentsRedownloadMissing` | `endpoint_torrents.go` — every finished placed torrent whose files are gone (`files_missing`) downloads them again into the same paths (`daemon.RedownloadMissingFiles`, decisions/139). Optional body `{"hashes":[…]}` narrows it (the web UI's dialog lists them all ticked and the user can untick some; an empty list is 400). Answers `{redownloaded, skipped_no_space}`; the disk guard counts each torrent's missing bytes on top of what the session still has to write. qBittorrent rechecks each torrent in place (`RedownloadPlacement`: the download path cleared, the placement reopened, a recheck first), so it fetches only what is missing (decisions/140, decisions/145). CLI: `torrents redownload-missing [hash…]` (slow timeout) |
| `POST` | `/api/v1/torrents/{hash}/pause` | `handleTorrentPause` | `endpoint_torrents.go` |
| `POST` | `/api/v1/torrents/{hash}/resume` | `handleTorrentResume` | `endpoint_torrents.go` |
| `POST` | `/api/v1/torrents/{hash}/announce` | `handleTorrentAnnounce` | `endpoint_torrents.go` |
| `POST` | `/api/v1/torrents/{hash}/prioritize` | `handleTorrentPrioritize` | `endpoint_torrents.go` |
| `GET` | `/api/v1/torrents/{hash}/files` | `handleTorrentFiles` | `endpoint_torrents.go` — files inside the torrent, in metadata order; `skipped` marks one that is not downloaded (unticked, or in Shoko) |
| `PUT` | `/api/v1/torrents/{hash}/files` | `handleTorrentFiles` → `chooseTorrentFiles` | `endpoint_torrents.go` — `{skip, want, block}` by GET's paths: `daemon.ChooseTorrentFiles` sets qBittorrent priority 0 or 1, deletes a skipped file already on disk (a finished one in Shoko's folders stays), drops the records of the episodes left with no file (blocked with `block`) and writes back those a wanted file brings. 409 `FILES_NOT_PLACED` (no metadata yet, or a torrent with no placement), 400 `UNKNOWN_FILE`, 404. Answers `daemon.FileChoiceResult` ([decisions/165](decisions/165-a-torrents-files-are-chosen-with-qbittorrents-file.md)). CLI `torrents skip` / `torrents want` |
| `POST` | `/api/v1/torrents/prioritize` | `handleTorrentsPrioritize` | `endpoint_torrents.go` — batch, body `{"hashes":[...]}`, applied in the order received; unknown/completed hashes ignored |
| `DELETE` | `/api/v1/torrents/{hash}?keep_data=<bool>&block=<bool>` | `handleTorrentDelete` | `endpoint_torrents.go` |
| `GET` | `/api/v1/browser` | `handleBrowser` | `endpoint_browser.go` — `browser.Status`: whether KasmVNC, Firefox (ESR or not) and the window manager were found (`missing`, looked for again on every call), running, viewers, GPU render node, `sandboxed`/`sandbox_note`, uBlock Origin's version or why it's missing, the settings it starts with, `last_error`. No CLI (decisions/185), as every `/browser` endpoint |
| `POST` | `/api/v1/browser/start` | `handleBrowserStart` | `endpoint_browser.go` — optional body `{"pixel_ratio": 2}`, the viewer screen's devicePixelRatio (1 when absent; kept 1–4, `browser.NormalizeScale`): Firefox draws at it (`layout.css.devPixelsPerPx` in `user.js`), and the status says it (`scale`). Starts KasmVNC, the window manager and Firefox and answers the status once Firefox was started (~1.6 s, the first start downloads uBlock Origin); running already: the status, after restarting **only Firefox** when it draws at another scale (`Manager.rescale`; the watcher starts it again, tabs restored). The Browser page calls it on open when the running scale differs from its screen's. 409 `BROWSER_NOT_INSTALLED` / `BROWSER_UNSUPPORTED` (not Linux), 400 `VALIDATION_ERROR` for the LAN switch without an own password, 500 `BROWSER_START_FAILED` with the reason (see `browser/run/kasmvnc.log`) |
| `POST` | `/api/v1/browser/stop` | `handleBrowserStop` | `endpoint_browser.go` — the profile stays |
| `POST` | `/api/v1/browser/pages` | `handleBrowserPages` | `endpoint_browser.go` — the gathering add-on posts each page here (`browser.PagePost`: title, every link, a Nyaa page's release rows, a clicked magnet), up to 8 MiB. Answers `browser.AddResult` and broadcasts `browser_gathered` |
| `GET/DELETE` | `/api/v1/browser/gathered?q=&limit=` | `handleBrowserGathered` | `endpoint_browser.go` — releases (clicked first, then last seen) and pages (latest first) whose text holds every word of `q`; `limit` caps each, `total_*` count before it. `DELETE` clears every page and every unstarred release |
| `GET` | `/api/v1/browser/gathered/page?url=` | `handleBrowserGatheredPage` | `endpoint_browser.go` — one page with its links. 404 `PAGE_NOT_FOUND` |
| `GET/PATCH/DELETE` | `/api/v1/browser/gathered/releases/{id}` | `handleBrowserGatheredRelease` | `endpoint_browser.go` — `PATCH {starred, sent_to}` stars or marks sent to an anime (media id). 404 `RELEASE_NOT_FOUND` |
| `GET` + `WS` | `/browser/vnc/…` | `Manager.ProxyHandler` | `browser/proxy.go` — KasmVNC's web client and its WebSocket, outside `/api/` (no JSON middleware), registered only with a `Server.Browser`. 503 while the browser is stopped |
| `WS` | `/api/v1/ws` | `handleWebSocket` | `websocket.go` — besides `status_update`, `browser_status` (a `browser.Status` on every start, stop and viewer change) and `browser_gathered` (`BrowserGatheredEvent`) through `WebSocketManager.Broadcast` |

## Version Injection

Version injected at build time via ldflags:
```bash
go build -ldflags "-X github.com/taurzon5/Nyaanchiver/src/internal/version.Version=v1.2.0" ./src/cmd/daemon
```
Defaults to `"dev"` if not injected. `nyaanchiver-daemon --version` prints it and exits before
taking the data folder's lock: the updater's runner asks it, as root, to refuse a downgrade
([decisions/281](decisions/281-root-never-acts-as-root-where-the-service-user-can.md)).

## Debug Mode

`cmd/daemon/main.go` accepts `--debug-anime <anilistId>`: runs `daemon.RunAnimeDebug` (see `daemon/debug.go`) and exits, skipping the PID file / API server / tray / loop entirely. See [Commands](commands.md) and the [debug-anime skill](../../.claude/skills/debug-anime/SKILL.md).

The same `RunAnimeDebug` is also reachable on a running daemon through `POST /api/v1/animes/{id}/debug` (CLI `animes debug <id>`). Two entry points, one pass: the flag writes `.debug_<id>_N/`, the endpoint logs into the daemon's log and answers the summary.

`RunAnimeDebug` mirrors `processAnimeEpisodes`: episode selection (`daemon.EpisodeList(anime, firstEpisodeToConsider(anime, nil))`, which is `anilist.EpisodeList` plus a movie's episode 1 ([decisions/242](decisions/242-a-movie-is-searched-only-when-the-selection-wants.md))), the pack search/selection (`partitionSearchResults` + `pickBatches`) that lifts the per-anime limit when it resolves, and the per-episode `searchSingleEpisode` fallback when no batch/movie/single magnet was found — so the debug pass reports the pipeline the daemon actually runs (see [decisions/058](decisions/058-runanimedebug-mirrors-processanimeepisodes.md)). The one deliberate difference: it searches every uncovered episode, without the miss backoff of [decisions/100](decisions/100-an-empty-per-episode-search-waits-before-repeating.md).

`scripts/robustness-animes.txt` (curated media IDs, one per line) + `scripts/debug-batch.sh` (`make debug-batch`) run that pass over the whole list and write a triaged `.debug_batch/report.md`.

The same pass is also the search/match regression suite: `daemon/golden_test.go` replays recorded
AniList/Nyaa responses through `RunAnimeDebug` and compares each episode's `Picked` (the top
candidate, also in `summary.json`) with `testdata/golden/<case>/case.json`. A change to
`RunAnimeDebug` therefore moves the suite too — see [Testing](testing.md#the-searchmatch-golden-set).

---

## File map — what lives where and what bites

### `src/internal/daemon/` — the pass

**There is no `daemon.go`.** The orchestrator is split: `loop.go` (the goroutine), `verification.go`
(the pass), `episodes.go` (per-episode selection and removal), `search.go` (Nyaa search + filters),
`coverage.go` (ownership by coverage), `helpers.go` (config/disk guards), `stalled.go` (torrent
with no peers), `manual_download.go` (downloads coming from the API), `standalone.go` and
`preview.go`.

**One pass at a time**: `AnimeVerification` takes `verificationMu.TryLock()` and returns immediately
if another is already running (decisions/067). The search queue's worker takes the same mutex
(waiting for it) for each search, so a queued search never overlaps a check; a check refused
meanwhile (a sweep's kick, an add's local look) is kicked again when the search lets go. The user's
download actions wait for it the same way, on their request's context, from their reads to their
save: Get now, Find again, Download now, the review accept (`AcceptHeld`) and a standalone added
with a magnet inside their `daemon` functions, Download, Redownload and Replace in their API
handlers (`holdCheckLockFor` → `daemon.HoldCheckLock`), so a check's final
save never takes their episode
([decisions/243](decisions/243-a-users-download-action-waits-for-a-running-check.md)). A check
refused by another check gets one kicked check when that check lets go (`releaseVerification`),
however many were refused. The book check (`BookVerification`) runs right after each anime check
(from the loop and `POST /check`) and takes the same mutex with `TryLock`: busy, it skips that round
([decisions/230](decisions/230-the-book-check-runs-right-after-each-anime-check.md)).

**One library gate** (`library_gate.go`,
[decisions/284](decisions/284-every-path-that-adds-a-torrent-into-the-library.md)): `LibraryReady`
is the check's library gate, and nothing adds a torrent into the library without it. The download
actions call `readyToAdd` (the gate, then `Ensure`) where a bare `Ensure` used to be:
`ManualDownload*`, `findEpisodeNow`, `FindAgainAnimeNow`, `acceptPack`, `DownloadStandaloneAnime*`,
`searchOPED`, `searchOneAnime`; `RedownloadMissingFiles` runs the gate itself, and the API handlers
that delete the current download first (Redownload, Replace, the batch redownload) run it before
they delete (`libraryReadyFor`). Refused, the error is `ErrLibraryUnavailable` with the gate's own
message, 409 `LIBRARY_UNAVAILABLE`. `searchQueueStep` runs it at each look: refused, the found
files and the anime and OP/ED entries wait, charged nothing, logged once (`noteQueueLibrary`), and
the book entries still run; a library gone between that look and the search leaves the entry the
same way (`heldForLibrary` in `runQueuedSearch`/`runQueuedOPEDSearch`). It holds back new torrents
only: one already in qBittorrent when the drive goes is not stopped. **A new path that adds a torrent into the library uses `readyToAdd`,
never a bare `Ensure`.** Books are not gated by it: their folders have their own (`bookRootOrder`
leaves out one that isn't there).

**Found files** (`found.go`, [decisions/215](decisions/215-a-file-already-on-disk-is-tied-to-its-nyaa.md))
run on the search queue's worker, not on the check: `searchQueueStep` calls `foundStep` first with
no slot (a torrent the user named, the stored sweeps, candidates already searched — kept 12 h in
the `found_candidates` table, so a restart doesn't search again), and again with the slot when no queue entry is due, which
then spends it (`spendSearchSlot`). A Nyaa request of theirs that gets no answer (a `.torrent`
file, or a category of the online search) stops the found files for `queueErrorWait`
(`foundNyaaDownUntil`, in memory) and marks nothing unmatched. The online search
(`searchFoundAnime`) is not the pass's search: no pack ceiling, seeders floor or anime filter
decides which category's releases come back ([decisions/269](decisions/269-the-found-files-search-ignores-the-download-limits.md)),
and its scopes keep what the ignore list drops (`categoryFallback.noIgnoreList` →
`Scope.WithoutIgnoreList`, [decisions/288](decisions/288-the-found-files-online-search-skips-the-release.md)).
It is the anime search (`searchAnime`) asked for the episodes the unmatched files' names give
(`foundFileEpisodes`), so their singles come back beside the packs. `categoryFallback.packsOnly`
counts only the packs, toward the pagination floor and as found for the category walk, so the
pages and categories it reads stay the packs' alone, and `run` carries the singles of every
category it walks past ([decisions/278](decisions/278-the-found-files-online-search-keeps-the-singles-of.md)).
Its category walk doesn't end where the check's does: once a category's candidates are all read,
`foundStep` searches the next category not in the set's `walked` (`foundCategoriesLeft`), in a
later slot of its own, unless a torrent the online search brought matched a file
(`foundCandidates.matched`, `noteMatch`); `categoryFallback.walked` is how `run` reports the
categories Nyaa answered for ([decisions/279](decisions/279-the-found-files-category-walk-goes-on-while-a.md)).
What was read is kept per file (`foundCandidates.tried`, by the file's id, in memory), not per
candidate: a file that joins the set later, or comes back to waiting through a scan or Set anime
(`OfflineTried` off, so the sweep step `forget`s it first), is read against every candidate, from
the kept `.torrent` files. Before the walk goes on, a walked category whose searches didn't ask for
a waiting file's episode (`asked`, `unasked`) is searched again for it, one category per slot
([decisions/287](decisions/287-a-file-that-joins-a-fresh-candidate-set-is-read.md)).
Only `adoptFound` takes `verificationMu` (`holdCheckLock`, the
same holder the queued search uses). The anime guess is a hint for the search, never the match.
With Shoko on, the scan asks Shoko first (`found_shoko.go`, at scan time only, not on the worker):
a file Shoko recognized gets the anime its series maps back to through the Shoko match's rules
([decisions/270](decisions/270-a-found-file-shoko-recognized-takes-its-anime-from.md)); this is
the one place the app goes from a Shoko series to an AniList anime, everywhere else it goes the
other way (`shoko.MatchEntry` per anime).
"Adopt" here is not `adoptCoveredEpisodes` (`coverage.go`), which records a pack downloaded under
another cour. A found placement's root is the files' own folder's parent and has no series id, so
`pinSeriesDir`, `rootOrder` and `followMovedRoots` never use it.

**The check doesn't search Nyaa.** Each anime's searcher is `checkRows.offlineSearcher`
(`sweep_match.go`): the same searches over the last day's stored sweep (`categoryFallback.offline`
→ `nyaa.Scope.WithOffline`), every stored sweep instead for an anime the queue hasn't seen, the
sweeps of the last two days plus the wait for an airing anime with `airing_pick: "wait"`
(decisions/192), and the RSS feed on top for an airing anime with right-away on. Only **without a sweep store** (the tests, which
never call `SetSweepStore`) does the check search online as before, so the golden set and the
orchestration tests still exercise the online searches. After the anime loop `observeQueue`
writes what stays missing into the `search_queue` table. Three goroutines run beside the loop and stop
with it: `runSweepScheduler` (`sweep.go`, the sweep at `sweep_hour` and the catch-up at start, then
`KickCheck`), `runSearchQueueWorker` (`searchqueue.go`) and the loop itself, which a `checkKick`
wakes early. **Two unrelated "queues":** the download queues (`queues.go`, the `queues` table, the
user's, order and rank) and the search queue (`searchqueue.go`, the `search_queue` table, the budget).
A queued search (`searchOneAnime`) writes new records and held releases only, never deletes:
deleting is the check's ([decisions/191](decisions/191-the-search-queue-runs-the-online-searches-on-its.md)).
The hand actions (picker, manual episode download, `debug-anime`, an add with "Download now") still
search Nyaa directly and skip the queue.

**Creditless openings and endings** (`oped.go`, [decisions/211](decisions/211-a-finished-animes-creditless-openings-and-endings.md))
are a search of their own, never the pass's packs. After the check, on the reloaded
the `downloaded_episodes` table, `observeOPED` gives a finished anime with everything in the library one search
queue entry with the reason `op_ed`; `runQueuedSearch` hands it to `runQueuedOPEDSearch`, and the
button to `GetOPEDNow`. Both end in `searchOPED` → `addOPED`, the third add path
(`registerPlacement` before `backend.Add`, every other file in `Skip`). What bites: an anime can
have an episode entry **and** an OP/ED entry in the `search_queue` table, so every reader of the entries
that means "the anime's episode search" filters on the reason (`observeQueue`,
`applySearchResult`, `QueuedEpisodes`, `splitWaiting`); an OP/ED torrent has **no episode
record**, so organize (`organizeTorrent` → `organizeOPED`), reconcile (`reconcileOPED`), the
orphan sweep (`opedReferencedHashes`), the blacklist's pause (`unfinishedOPEDOf`), the failure
handler (`HandleTorrentFailure` → `forgetFailedOPED`) and the cleanup (`pruneOPED`, end of pass)
each read the `op_ed` table instead.

**Queues inside the pass** (`queues.go`): the pass's anime run in `queueGroups`, one download queue
after the other, waiting for a group before the next; each anime's searcher carries its queue's
ranking (`nyaaSearcher.ranking`, nil for the default queue) and its Nyaa categories
(`queueSearcherFor`, `searchSections`: the queue's own `nyaa_sections`, else config.json's). The manual
download, the standalone add, the debug run and the pickers find the anime's queue with
`queueRanking` / `animeSearcher` / `animeSections`. A torrent's start doesn't follow the queue:
downloads share `max_concurrent_downloads`
([decisions/164](decisions/164-download-queues-search-in-their-order-and-rank.md)).

**The category fallback sits above the title variants** (`categoryFallback.run` in `search.go`,
`previewInSections` in `preview.go`): every category runs every title variant (and, for an episode,
the offset and split-entry fallbacks) before the next category starts. Inverting the loops would
let a raw found under the romaji title beat an English release under the English title. "Found
nothing" means no row passing the pass's seeders floor and size ceilings (`fallbackFor`), checked
again here because the daemon's filters run later, at four places. A category Nyaa didn't answer
for ends the walk, which is why `searchNyaaWithVariants` also returns whether any variant got an
answer
([decisions/180](decisions/180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)).

**Two blacklists, two behaviors.** `excluded_lists` names AniList custom lists: the anime stays in
the pass, `shouldSkipEpisode` stops new downloads and its daemon-downloaded episodes are deleted
([decisions/121](decisions/121-the-blacklist-deletes-what-the-daemon-downloaded.md)). The app's
blacklist (`blacklist.go`, kept in `anime_settings`) takes the anime out of the pass before
anything runs (no standalone fetch, no list-status query, no search, no status vote; its records
still seed the series index, for coverage), `keepBlacklistedPaused` re-pauses its torrents that
run again, and `handleSavedEpisodes` drops its keys, so it keeps every file ([decisions/155](decisions/155-the-apps-blacklist-stops-checking-and-downloading.md)).
`is_blacklisted` on `GET /animes` is either one; `app_blacklisted` is only the second.

**Download priority order** (in `processAnimeEpisodes`) — the project's central flow:

0. **Ownership by coverage** (`adoptCoveredEpisodes`, before any search): an episode already contained
   in a pack on disk, under **any** `anime_id` of the same series, becomes a record pointing at that
   hash — no download and no Nyaa (decisions/078)
1. **Movie** → `resolveMovie` → `skipSubfolder=true`, only when the selection wants its episode 1:
   one saved, in qBittorrent, released or watched is never searched again, and a movie AniList lists
   no episode for gets an episode 1 from `daemon.EpisodeList` ([decisions/242](decisions/242-a-movie-is-searched-only-when-the-selection-wants.md))
2. **Packs**, resolved before the episode loop, covering the window from the first pending episode
   → `partitionSearchResults` + `pickBatches`/`assignBatches`. Eligibility comes from the search
   **result** (size, seeders, covered range), never from the anime's metadata
3. **Single episode**, per still-uncovered episode. An episode can skip this search without
   any Nyaa line in the log: after an empty search it waits 1h→24h before the next one, and the
   episodes after the first miss of the pass skip it too (`searchMisses`, in memory,
   [decisions/100](decisions/100-an-empty-per-episode-search-waits-before-repeating.md)).
   The manual download (`DownloadStandaloneAnime`) and `RunAnimeDebug` don't apply it.

All three go through the `min_seeders` floor (`filterSearchResults`).

**Unsure rows never download.** The scrapers keep a name one word off the searched title as
`TorrentResult.Unsure` ([decisions/172](decisions/172-a-close-but-unsure-name-is-held-for-review.md));
`searchNyaaWithVariants` searches every title variant, ranks the union
([decisions/076](decisions/076-searchnyaawithvariants-stops-at-the-first-variant.md)), and judges the
unsure rows again against every name of the anime (other titles, native, aliases outright; synonyms
only hold). Every
consumer splits them off (`splitUnsure`) before ranking: the pass holds the ones for still-missing
episodes (`heldRows` → `animeProcessResult.held` → `syncHeld` into the `reviews` table), the pickers, the
manual episode download and `RunAnimeDebug` drop them. A new consumer of the search functions must
split too, or an unsure row becomes a candidate. Aliases reach the search through
`defaultNyaaSearcherFor` ([decisions/173](decisions/173-an-anime-s-aliases-are-searched-last-and-matched.md)).

**Invariants that hurt to break:**

- `DownloadStandaloneAnime` **must never** call `handleSavedEpisodes`. With only one anime's
  episodes in hand and `delete_watched_episodes` on, `identifyEpisodesNotInWatching` would delete
  the rest of the library ([decisions/049](decisions/049-standalone-anime-tracked-by-the-list-is-the.md))
- `DownloadStandaloneAnimeWithMagnet` adds the torrent, then the standalone id, then coverage
  records — inverting that leaves a tracked id with no torrent
  ([decisions/108](decisions/108-empty-first-search-skips-the-picker-custom-q-drops.md)).
  An unknown pack range writes **no** episode records, not `1..total` (decisions/084). It also
  must never call `handleSavedEpisodes`.
- `max_episodes_per_anime` is lifted **only after** a pack was actually chosen; without a pack, the
  limited selection stands and the oldest episodes are the ones that stay. `selectEpisodes` runs
  twice in the pass, and `dropAdopted` must run at **both** points — the function is pure, the
  second pass would bring the adopted ones back
- `firstEpisodeToConsider` walks back to the smallest already-saved episode. Without that walk-back,
  a save below progress is not "checked" and the prune would delete it, ignoring
  `watched_episodes_to_keep`
- A pack range that neither the name nor the file list resolved is recorded as **zero**, not as
  `1..total`: both sources failed and "I don't know" is the only honest record (decisions/084)
- The "unknown range" sentinel is the **end** (`BatchEnd`). A start of 0 or negative is a legitimate
  range ("00 ~ 12", or a season pack recorded under a later cour)
- `checkRootBudgetSpace` bars a download, **never** the verification pass. A `statfs` error does not
  block. It receives the torrent size and is called **per candidate**: the second in the list may
  fit where the first did not, and the size trigger still applies with the GiB floor off
  ([#93](decisions/093-the-disk-guard-has-two-triggers-and-the-size-one.md)).
  In the pass it goes through a per-pass `diskBudget` (`diskbudget.go`): the size is checked on top
  of what the session's incomplete torrents and this pass's adds still have to write
  ([#101](decisions/101-the-disk-guard-counts-what-the-queue-still-has-to.md)).
  A pack that passes `packsThatFit` and then loses at `reserve` is dropped and the choice runs
  again ([#111](decisions/111-a-pack-that-loses-at-reserve-does-not-keep-the.md))
- The pack size ceiling is applied **twice**: in the Nyaa search and again in the daemon filter
  (decisions/080). Changing only one of the two does not change the behavior. The search no longer
  drops a pack above it: it keeps it flagged `AboveCeiling`, uncounted for the pagination floor,
  for the picker's "download anyway"; the ceiling comes with each search's `Scope`, a download
  queue's own when it has one, and every path that judges an anime does it with
  `queue.Limited(configs)` ([decisions/197](decisions/197-the-pack-ceiling-is-a-queues-own-when-it-has-one.md))
- With `disk_check` off, `checkRootBudgetSpace` keeps only "bigger than all the free space"
  ([decisions/198](decisions/198-with-the-disk-check-off-only-the-wont-fit-rule.md))
- **Filters** (`filters.go`, [decisions/200](decisions/200-a-release-is-taken-by-the-highest-priority-filter.md)):
  `queueSearcherFor` (and the sweep's `offlineSearcher`) builds the anime's `animeFilters` once:
  `nyaaSearcher.filters` for the pass and `categoryFallback.counts` for the search, which only
  decides what counts toward the pagination floor (`Scope.floorCount`) and what counts as "found
  something" for the category walk. `processAnimeEpisodes` applies them after the ranking and
  before the size and seeders limits, on the anime search, the per-episode search and the movie;
  `apply` keeps the accepted releases sorted by the best accepting filter's priority; a pack that
  covers the window keeps its episodes whatever their own releases' filters, and the unsure rows held
  for review go through the filters too. A store that can't be read keeps its last good read
  (`loadFilters`, `loadLists`, `standaloneIDs`). A nil
  `animeFilters` (no filter, or the anime in none of their lists) changes nothing. A name that
  doesn't say its subtitle languages ("Multi-Subs", a Non-English one naming none) is read from its
  Nyaa description when a filter reads subtitles: `viewOf` asks `describedLanguages`, which fetches
  only inside `apply` and the picker (`withReads`, 4 a judging) and never from `counts`, which runs
  inside the scrape ([decisions/216](decisions/216-a-name-that-doesnt-say-its-subtitle-languages-is.md)). The lists'
  "added by hand" source reads the standalone file through `SetStandaloneSource`, since
  `processAnimeEpisodes` has no FileManager
- **Ask first** (`askfirst.go`, [decisions/196](decisions/196-a-download-over-the-ask-first-size-waits-for-the.md)):
  in `processAnimeEpisodes` the best candidate over `ask_first_above_gb` is held (`holdForApproval`,
  a `large` row in the review store) and the episode waits; it is checked before the per-episode
  search and again after it. A release the user skipped is dropped before the pack window is chosen
  (`withoutUserSkipped`) and from an episode's candidates. `chooseCoveringPacks` reserves no disk for
  a pack that will ask. `syncHeld` sends `approval_needed` for what `Sync` newly held

**Network cost.** `packSet` resolves a pack's range **on demand** — from the name when the name
carries it, otherwise from the detail page — and memos **including failure**; without that,
`assignBatches`, which walks the packs once per episode, would become one request per episode. Cap
of `maxPackDetailFetches` (3) detail pages per anime per pass. See [decisions/084](decisions/084-a-pack-without-a-range-in-its-name-gets-its.md).

**`preview.go`** — `PreviewWholeTitleTorrents` is the picker list: the same search + filter +
partition as the pass, capped at 8, **without** adding a torrent, writing a standalone id, or
fetching `/view/<id>`. Range comes from the name (`ExtractBatchInfo`); unknown stays 0. A custom `q`
skips title variants and season/part. Empty list is not an error; Nyaa transport failure wraps
`ErrNyaaUnavailable`. The pass helper `searchNyaaWithVariants` still swallows total failure — the
preview has its own loop so "Nyaa down" is not an empty list. The picker **does not persist**: this
function is request-scoped; candidates live in a frontend memory cache for one navigation; a reload
of `#/add/:id/torrents` fetches again; custom `q` is not saved
([decisions/108](decisions/108-empty-first-search-skips-the-picker-custom-q-drops.md)).

**Numbering axes.** `packAxis` are the hypotheses for how much to add to the entry's **local**
number: relative (0, always first), continuous across the season (`ComputeEpisodeOffset` — the gate
requires `part >= 2` and PREQUEL `TV`/`TV_SHORT`, or `ONA` when the entry is an ONA and has no TV prequel, [decisions/009](decisions/009-prequel-offset-gate-requires-part-2.md)
and [decisions/133](decisions/133-an-ona-entry-counts-its-ona-prequel-in-the-season.md)) and absolute across the series
(`anilist.Series.Offset`). The zero-value = relative only, the old behavior ([decisions/079](decisions/079-pack-choice-asks-does-it-cover-the-window-not-is.md)).
Among the hypotheses that cover the episode, the winner is the one that makes the pack **end** on
the entry's last episode — tie-break by count, see `sources.md`.

**`coverage.go`** — the unit of ownership stops being `files.EpisodeKey{AnimeID, Episode}` and
becomes the range the torrent covers on the **series' absolute axis** (decisions/077). That is
what stops cour 2 from re-downloading from Nyaa the season pack that is already on disk under
cour 1. The daemon seeds the index (`resolveSeriesIndex`): the ids of the pass **plus** the
`anime_id`s from the `downloaded_episodes` table — the previous cour, already `COMPLETED`, left the pass universe,
and it is its offset that converts the range (decisions/078). A resolve error is logged, it
does not abort.

**Reconciliation** (`reconcileLibrary`, `verification.go`) — on boot and periodically, enqueues an
`organize` job for every completed torrent whose episode is not yet in the library. The criterion is
empty `LibraryPaths`, not a file missing from disk (decisions/029); `clearLibraryPathsAfterRootSwap`
is the only exception, when the user adopted a replaced library and the check consumes the swap
(decisions/034, [decisions/290](decisions/290-a-library-folder-that-isnt-the-library-on-record.md)). With `disable_seeding` on,
every completed torrent with records is enqueued, organized or not: that is how the setting stops
the torrents that were seeding before it was turned on. `reconcileUnfinalized` sends back a
completed placed torrent with **no** episode record while its placement isn't finalized (a
standalone pack whose range stayed unknown writes none, decisions/084): organize gives its files
their final names without a record, or they stay `.part` forever.

**`stalled.go`** — called at the top of the pass, right after `backend.List()`. A torrent at zero
peers for more than an hour **leaves qBittorrent** through the same `HandleTorrentFailure` as a
torrent qBittorrent stopped with an error: no new path, and the next pass searches Nyaa again
([#94](decisions/094-a-stalled-torrent-is-dropped-through-the-failure.md)).
The clock is package-level (`stalledTorrents`), in memory, and is **not** the frontend's
`stallTracker.ts` — that one paints the "no seeds" chip at 10 minutes and does not talk to the
daemon. The snapshot passed into the function is not rebuilt after the drop: whoever left is
searched again only on the next pass.

**`webui.go`** — what the process calls a "port" is actually the `http.Server` **Addr** (`":8091"`).
`WebUIURL` strips the leading colon: interpolating the raw value produces `http://localhost::8091`,
an invalid host. The conversion used to be written in three places and the newest copy forgot the
strip. `WaitForListener` exists because `apiServer.Start()` runs in a goroutine and logs "API
server started" **before** the socket is bound — whoever opens the browser right after loses the
race and gets `ERR_CONNECTION_REFUSED`.

**`jobs.go`** — a persisted job queue, to decouple organizing into the library from the verification
loop. A single idempotent job, `organize` (replaced the old poll-based `rename_file` /
`move_to_completed` / `notify_on_complete`). 5s tick, backoff `30s * 2^(n-1)` up to 10min, max 20
attempts, persisted in the `pending_jobs` table. Idempotence: an episode with `LibraryPaths` already
filled counts as done — no second finalize and no re-firing the webhook — so the completion event and
the reconciliation pass can both enqueue without fear. `organizeTorrent` only knows placed torrents:
one with no placement (added by hand in qBittorrent's category) logs once and does nothing; there
is no hardlink branch. Created in `main.go` before `NewServer`, wired
to the backend/librarian by `SetOrchestration`.

**`disable_seeding` has two halves, in two packages** ([decisions/119](decisions/119-disable-seeding-means-no-upload-at-all-and-a.md)). `releaseTorrent` also has two
callers outside it: `releaseMovedByShoko` (decisions/152) and `dropPackFiles` (decisions/153).
The client half is in `torrents`: `SetUploadDisabled` → an upload limit per torrent
(`qbittorrent_disable_seeding_upload_kib`), applied by the poll loop (decisions/144). Call it
BEFORE `Ensure`, like `SetMaxActiveDownloads`. The library half is in `jobs.go`: `organizeTorrent`
→ `releaseTorrent` marks the records `TorrentReleased` and then removes the torrent from
qBittorrent with `keepData` (its files are the library; the placement stays). `daemon.RetireRain`
marks the built-in client's finished records the same way. From then on the episode exists only as
its library files, and every reader of "is the torrent in the
client" has to read `TorrentReleased` first: `selectEpisodes` (or the pass downloads it again),
`removeEpisodesAndLinks` (nothing to remove), `clearLibraryPathsAfterRootSwap` (the library is
gone, the flag goes too). `findCoveringPack` deliberately does NOT: a released pack is not on
disk to be adopted. The pass takes the client snapshot BEFORE loading the `downloaded_episodes` table: release writes the
flag and then removes, so that order is what keeps a just-released episode from reading as lost.
A queued search (`searchOneAnime`) and Download now (`DownloadStandaloneAnime`) read in the same
order: they run beside the job queue that releases.

**`retire_rain.go`** — `RetireRain`, at boot when `<data dir>/session.db` exists (an install that ran
the built-in client): records in the library become `TorrentReleased`, unfinished ones are dropped
(their placements marked Kept, so their files stay and a re-add resumes into them), the hardlink
copies in `.torrents` that are a second name of a library file are removed, then `session.db` is
renamed `session.db.retired`, so it runs once. `torrent_client: "qbittorrent"` in the old config
(`FileManager.LegacyTorrentClient`, read raw before anything rewrites the file) means the records
are qBittorrent's already: only the rename runs. A failure is retried by the pass, which **refuses
to run** until it worked (`retryRainRetirement`): a pass reading rain's records as missing would
download the whole library again. Nothing is re-added to qBittorrent.

**`migration.go`** — runs on boot **and** at the top of every pass. `verification.go` reloads the
config right after calling it, because the migration persists a changed config that the rest of the
pass needs to see. The `save_path` migration that lived here was removed along with the field
(decisions/031).

**`report.go`** — detail fields are flattened with `omitempty`, **never** a `map[string]any`: that
does not generate a usable TS type. The precedence cascade of the three search problems is in
decisions/081.

**`state.go`** — `SetLastCheckError` **clears** `lastCheckReport`. Consequence: `SetLastCheckReport`
must be called after the pass-end `SetLastCheckError(nil)` (decisions/082).
`GetLastCheckReport` returns a **value**, so the handler can fill `pass_error` without writing to
the shared object.

**`passerror.go`** — the backend sends a **code**, the frontend builds the phrase (the same
boundary as `lib/domain/checkIssue.ts`); before that the banner dumped raw `error.Error()`,
sometimes AniList JSON. The code travels **inside** the error, wrapped at the abort site — not as a
new `SetLastCheckError` parameter. A new site that forgets to wrap falls into `PassErrUnknown`,
which has its own phrase: it degrades, it does not break.

**`debug.go`** — mirrors `processAnimeEpisodes` (enumeration, pack resolution, single fallback) so
the debug pass reports the pipeline production actually runs
([decisions/058](decisions/058-runanimedebug-mirrors-processanimeepisodes.md)).
No torrent backend and no episode records; the state it reads (anime settings, Shoko) is read-only
(`state.SetReadOnly`: it never creates `state.db` nor imports a JSON file, since it may run beside an
installed daemon of another version, [decisions/218](decisions/218-app-state-lives-in-one-sqlite-database-one-row-per.md)); output goes to `.debug_<animeId>_<N>/` in the caller's
cwd, **not** in `~/.nyaanchiver`.

### `src/internal/files/` — persistence

**Every store here keeps its records in a table of `state.db`** (`internal/state`, below), except
`config.json`. The constructors still take the old JSON file's path (`NewReleaseStore(path)`,
`NewManager(fs, configPath, episodesPath, …)`): its folder picks the database, its name the table,
and the file itself is what the table imports once. `FileManager`'s imports read and rename through
its `FileSystem`, so a test's `MockFileSystem` can hold the old file; the database itself is always
on a real disk, in the folder of the state paths.

**There is no `save_path`, no `Config.DownloadPath()` and no `library_mode`.** Backends are
`Ensure`d with `completed_anime_path` itself; `LegacyDownloadDirName` (`.torrents`) exists only so
the sweep and `RetireRain` can find the hardlink era's folder. An old config's `library_mode:
"hardlink"` turns `auto_delete_downloads` on once, at load (decisions/159).

**`EpisodeKey{AnimeID, Episode}` is an episode's identity** across the app — episode file,
blocked list, API routes.

**Trap:** `SaveEpisodesToFile` only **appends** the new ones and **silently discards** an update to
an existing id (decision 27). To rewrite a record — for example to write `LibraryPaths` after
organizing — use `UpsertEpisodes`. To change a record's anime id, which is part of its key, use
`RekeyAnimeIDs` (the migration's one save, settings and mark included): an upsert would add the
record beside the old one ([decisions/043](decisions/043-an-animes-identity-is-mediaid-status-is-a-per.md),
[decisions/263](decisions/263-the-anime-id-migration-is-marked-done-in-statedb.md)).

**`FileManagerInterface` is declared twice**, in `api/server.go` and `daemon/helpers.go`. A new
method on `files.FileManager` → update **both** (see `conventions.md`).

**`mkv.go`** — `VideoCodec` reads the codec from the file **header**, not from the name:
`nyaa.ExtractCodec` reads from the release name and a large share of uploads never write it
(Erai-raws does not; a lot of BD rips neither). Matroska is EBML (RFC 8794), and the codec sits on
a short, fixed path **before** the Clusters (`Segment → Tracks → TrackEntry → {TrackType, CodecID}`),
so the read costs a few KB and a few seeks, never the whole file. `TrackType` is checked because an
anime `.mkv` carries video, audio and several subtitles — blindly taking the first `TrackEntry`
would report the audio codec. `CodecID`s are mapped to the **same vocabulary as `nyaa.ExtractCodec`**
(`HEVC`, `H.264`, `AV1`), otherwise the panel and the priorities screen would name codecs
differently. Returns `""` — **never** an error — for every unanswered case. Matroska only: MP4 would
have an analogous structure but would need a second parser, and anime in practice is `.mkv`.

**`librarian.go`** — what is left of the library code: `RemoveFromLibrary` (a file and its `.nfo`
sidecar), `RemoveFolderIfNoVideo` and `WriteShowNFO` (`tvshow.nfo` with the AniList id, so the
Jellyfin plugin matches by id, not by folder name). **There is no `Organize`, `OrganizeRequest` or
`ProbePath`**: the files are placed by `torrents` before the add and qBittorrent writes them in
place; organize is `daemon.organizeTorrent`. `BackfillShowNFOs` is **not** on the `Librarian`
interface — `main.go` holds the concrete `*organizer` — and only runs when
`MigrateAnimeIDsToMedia` succeeded.

**`parser.go`** — reads the old `downloaded_episodes` file for its one-time import: JSONL, one object
per line. Nothing writes JSONL any more. The legacy text format (`id:hash:name`) was removed
along with `EpisodeID`: with no anime id and no episode number, that record has no key
(decisions/052).

**`filesystem.go`** — the `FileSystem` interface exists for tests (`MockFileSystem`). It has no
`Link`, and there is no cross-device check: nothing in the app makes a hardlink.

### `src/cmd/cli/` — daemon CLI

Split by resource, same package `main` (`main_test.go` keeps testing unexported helpers): `main.go`
holds the app, global flags, `start` / `stop` / `open` / `loop`; `args.go` reorders flags that
follow positionals before urfave parses ([decisions/109](decisions/109-flags-after-positionals-are-reordered-before.md))
— tests must call `run`, not `newApp().Run`; `help.go` keeps urfave/cli **v3** printing and
scoping like v2 (local flags, v2 help templates and flag lines, usage errors on stdout in v2's
words), and `keepV2Behavior` panics on a flag type it doesn't handle, so a new kind of flag goes in
its type switch ([decisions/217](decisions/217-the-cli-runs-on-urfavecli-v3-but-keeps-v2s-help.md)); `config.go`, `status.go`,
`animes.go`, `torrents.go`, `logs.go`, `report.go`, `notifications.go` hold the matching trees.
There is no root `episodes` command and no `GetEpisodes` — `GET /api/v1/episodes` is gone; listing
is `animes episodes <id>`. `animes`' filters (`--account`, `--name`, `--unwatched`, `--type`,
`--sort`) live in `animes_filter.go`, a hand port of the dashboard's `lib/utils/status.ts`
(`scopeToAccounts`, `filterAnimes`, `sortAnimes`) — `/api/v1/animes` takes no filter
([decisions/125](decisions/125-the-dashboard-user-filter-re-projects-progress.md)),
so a change to one must be made in the other.

`report` and `report crash-ack` call `diagnostics.Build` / `ArchivePendingCrash` against
`datadir.Find()` (through `localDataDir`) and never the HTTP client, so they work with the daemon dead. `--yes` is a CLI
gate: the API has no confirmation parameter ([decisions/104](decisions/104-yes-is-a-cli-gate-the-api-keeps-its-query-defaults.md)).

### `src/internal/api/` — HTTP

Handler pattern, response envelope and the new-endpoint checklist live in
[conventions.md](conventions.md), not here.

**`auth.go` is the door, `endpoint_auth.go` the sign-in.** `SetupRoutes` puts `guard` in front of
everything but the web UI's files: the API, `/api/v1/ws` and the in-app browser's proxy. A new
route is closed by default; only `openPaths` answers without a sign-in. The guard first refuses a
change or WebSocket from another site's page (`sameOrigin`), with or without the login (`Server.Auth`
nil in most tests); then `authorize` tries, in order, the tray's internal token, the API key
(`X-Api-Key` or `Bearer`), the session cookie, and "this machine" in `disabled_for_local`
(`isLocalRequest`). A wrong token or key is refused, not passed on to the next way. The gathering
add-on's token (`addonRequest`) opens `POST /browser/pages` only. **There is no CORS** anywhere:
`corsMiddleware` is gone. The WebSocket's own origin check is off (`InsecureSkipVerify`) because
the guard's knows reverse proxies ([decisions/234](decisions/234-the-app-has-one-login-account-in-authjson-signed.md)).

**`client.go` is the HTTP client _for_ the daemon API, used by the CLI binary** (`cmd/cli`) — the
daemon does not use it. Confusing the two leads to looking for business logic in it. There is no
`GetEpisodes`.

**`endpoint_animes.go`** — the two filters (`DownloadStatuses` server-side, `DownloadMediaStatuses`
client-side) only bar **new** entries: an anime that already has a downloaded episode never leaves
the list, whatever its current status. For those orphans, `refreshOrphanAnimes` reloads
cover/progress/blacklist in at most two batch queries; failure only blanks the AniList-sourced
fields, instead of dropping the anime or failing the request. `countPendingEpisodes` counts by
**episode number**, not `released - downloaded`, because a watched episode can still be saved
(`watched_episodes_to_keep`).

**`endpoint_anime_episodes.go`** — `AnimeEpisodeInfo` **does not carry an episode name**: AniList
does not expose a per-episode title (`AiringNode` only has number and time) — decisions/052.
`animeId` is the **media** id, the same one as the `anilist.co/anime/{id}` link; there is no
separate `anilistId` field.

**Vocabulary — never call a standalone anime "manual".** Standalone = tracked without being on any
AniList list. "Manual" already means something else: the user touched that episode by hand
(`ManuallyManaged`, `ManualDownloadEpisode`). The files are `standalone.go`, `standalone_guard.go`,
`endpoint_standalone_animes.go` and `endpoint_anilist_search.go`. `standaloneGuard` is **one
blocking rule with two consumers** (the `POST` and the search handler), so "the front does not let
you click" and "the back returns an error" agree by construction.

**`endpoint_torrent_candidates.go`** — the picker **does not persist**. Candidates live in a
frontend memory cache for one navigation; a reload of `#/add/:id/torrents` fetches again. Custom
`q` is not saved. The daemon has no picker session
([decisions/108](decisions/108-empty-first-search-skips-the-picker-custom-q-drops.md)).

**`endpoint_torrents.go`** — a file's `path` is the **raw** path from the metadata and is never
rewritten to "Ep NN": the point of the panel is reading fansub/resolution/codec off it. `Progress`
falls back to the piece ratio (`PiecesHave/PiecesTotal`) when `BytesCompleted` reads 0 with a
non-zero total. `DELETE` is registered on the **same** mux pattern as pause/resume/announce — a
Go 1.22+ pattern with no method prefix matches every verb — so the method check inside the handler
is what separates the two.

### `src/internal/anilist/`

**`EpisodeList` is the only source of "which episodes exist".** It synthesizes the list, using the
real `airingSchedule` node when one exists, because AniList only keeps a window of the schedule.
`AiringNode.ID` is the schedule-node id and **does not identify** an episode. Not to be confused
with `daemon.EpisodeList`, which is this list plus, for a movie AniList lists no episode for, its
episode 1: the check, a new anime's local look, the anime page, its per-episode buttons and its
anime-level Replace with a magnet read that one ([decisions/242](decisions/242-a-movie-is-searched-only-when-the-selection-wants.md)).

**Identity: `Media.Id`, never `MediaList.Id`.** The same anime on several accounts appears once per
account, each with its own `MediaList.Id`/`Progress`/`Status`, but the same `Media`. `Media.Id` is
what the `downloaded_episodes` table, `anime_settings`, the `/animes/{id}/*` routes and the AniList link use
([decisions/043](decisions/043-an-animes-identity-is-mediaid-status-is-a-per.md)).
Older installs are converted by `MigrateAnimeIDsToMedia`, with the pass aborting until it succeeds.

**`DedupeByMedia` collapses entries by `Media.Id` and keeps the **smallest** `Progress`** — an
episode is only "watched"/deletable when every account has seen it. The one field that is **not**
winner-takes-all is `MediaList.Accounts` (`json:"-"`, never from AniList): the caller that knows
whose list it fetched stamps it with `StampAccount`, and the dedupe unions it. An unstamped list
(the daemon pass) just carries nil. Each `AccountEntry` copies that account's own status,
progress, score and avatar — the per-account answer the surviving entry no longer has. The surviving entry's `Status`
**must not be read**: it belongs to an arbitrary account. Status is per account:

- **Download — OR**: one account having the anime in a `DownloadStatuses` status is enough
- **Deletion — AND** (`allAccountsAgreeOnDelete`): every account that *has* the anime needs it in
  some `DeleteStatuses` status (they need not be the same). An account that does not track it does
  not vote; an account in a neutral status (`PLANNING`) **vetoes**, and so does an account whose
  list failed to fetch. The statuses come from `fetchListStatuses`, which asks each account only
  about the animes **on disk** — never the delete-status lists whole, which blew the rate limit
  every pass ([decisions/130](decisions/130-status-deletion-asks-anilist-only-about-the-animes.md))

<a id="media-status-filter"></a>**Two status filters, similar names, different things**:
`Config.DownloadStatuses` filters by **list** status (`MediaListStatus` — the user's relationship with
the anime, e.g. `CURRENT`) and is applied server-side by AniList (`status_in`). `Config.DownloadMediaStatuses`
filters by **media** status (`MediaStatus` — the anime's airing state, e.g. `RELEASING`); AniList
doesn't accept that one in the same filter, so both consumers apply it client-side via
`anilist.MediaStatusAllowed`: `searchAnilist` (`daemon/verification.go`, the download pipeline, right
after the per-account fetch and before the dedup) and `fetchAniListEntries` (`api/endpoint_animes.go`,
the frontend listing). **Neither filter hides an anime that already has a downloaded episode**,
whatever its current status — see `endpoint_animes.go` above.

**A download custom list bypasses the list-status filter, not the media-status one.** For an AniList
account with `download_custom_lists`, membership comes from `anilist.GetCustomListMembers`
(`MediaListCollection` in chunks of 500, ids, status and progress only, cached 5 minutes), and the
anime in a status outside `download_statuses` get their media from `GetMediaByIDs`: `customListExtras`
in the pass, `customListEntries` for the frontend listing and the standalone guard (through
`fetchAniListEntries`; a failed read there makes coverage unknown). Being in the list also vetoes
status deletion (`withoutCustomListed`). Not `status_in` over the other statuses: that is a full
paginated fetch per pass and per poll ([decisions/162](decisions/162-a-download-custom-list-brings-its-anime-whatever.md)).

**Every query declares a `Priority`, and there is no default on purpose**: a new query does not
compile until someone decides the criticality. The budget gate (`health.go`) refuses
`PriorityDisposable` with `ErrBudgetLow` when AniList quota is low — nothing goes out, and the
package health does not change (decisions/072). The limit is 30 req/min per IP.

**Health is exposed as a code, never a ready-made phrase** — the frontend owns the wording, in its
message file (decisions/066, decisions/156; same reason as `daemon/passerror.go`). It is written by **every** response that goes through
`sendAnilistRequest`, and AniList returns 200 with an error in the body, so the envelope is read
too (decisions/065 and decisions/066).

**Caches** (`ttlCache[T]`, all in memory; the ones below also go to an on-disk snapshot, see
`persist.go`): `GetFrontendAnimeList` 60s per `username+statuses` — the `/api/v1/animes` poll, 30s
per open tab, is what used to blow AniList's quota (decisions/046); `customLists` 5min
(decisions/011); `mediaByIDCache` 60s per media id (standalones); `seriesCache` 24h; `searchCache`
10min per `lowercase-term+includeUnreleased` and `bookSearchCache` 10min per lowercase term (the books
search, [decisions/229](decisions/229-book-titles-are-anilist-manga-media-kept-in-tables.md)) —
**the only two with a free-text key**, which is why they are the only ones with a cap
(`searchCacheMaxEntries`, `bookSearchMaxEntries`, total drop, not LRU) and the only ones
`ttlCache.size()` serves. `bookByIDCache` 1h per MANGA media id, `readingListCache` 30min per source + user + statuses (the
books' reading lists), `malMangaListCache` 30min per MAL user and `malMangaIDMapCache` 24h per MAL
manga id: in memory only, never in the snapshot
([decisions/230](decisions/230-the-book-check-runs-right-after-each-anime-check.md)). `passListCache` and `mediaEntryCache` are **fallback only**: written with
TTL zero, never consulted by `get`.

**Three list fetches with similar names, and the fields are NOT the same** — this is the
disambiguation that bites most here:

| function | who calls | has `relations`? | has entry `status`? | has `coverImage`? |
|---|---|---|---|---|
| `GetFrontendAnimeList` | `/animes` poll | ✗ | ✗ | ✓ |
| `GetAllCurrentAnime` | daemon pass | ✓ | ✓ | ✗ |
| `getMediaListEntry` (`mediaByIDFields`) | `/animes/{id}/*`, manual download | ✓ | ✓ | ✓ |

That is why the detail screen **must not** be served from the frontend cache: it would lack
`relations`, and that is where the manual-download Nyaa search comes from. It is also why there are
three `MediaList` caches instead of one (decisions/092).

**`persist.go` — the on-disk snapshot (`anilist_cache`, in the config folder).** It exists for one
thing: screens and the pass keep standing with AniList down, restart included. **The invariant that
hurts to break:** `MediaList` collections come back from disk with **TTL zero** (`restore(..., 0)`),
so only `getStale` sees them and only the failure path serves them — restoring with a live TTL
would make every screen show yesterday's list without even trying the network. `seriesCache` is the
exception (immutable by construction, comes back with a full TTL). Negative fact: there is **no**
cache mode, offline flag or repository layer — `ttlCache` remains the only read front.

**`ErrFromCache` accompanies the value, it does not replace it.** Whoever does not check
`errors.Is` sees `err != nil` and behaves as before the cache existed, which is the safe default;
whoever opts in to using the value writes that at the call site. `/animes` uses it to **refuse** the
orphan refresh (that would be the #65 burst against a dead API); `verification.go` uses it to
**accept** the list, status-based deletion included — with the risk recorded in decisions/092.
`timeUntilAiring` is relative to the fetch, so write and read go through `stampAiringAt`/`rebaseAiring`;
without that, a pass served from cache would forever conclude that nothing new has aired.

**`series.go` — the series' absolute axis.** The continuous numbering that crosses cour and part,
which a large share of groups use in file names. AniList **has no franchise id**: the `PREQUEL`
chain is the only source (decisions/071), and because one query only expands 2 levels of
`relations`, resolving the chain is a BFS, not a read (decisions/077). Each fetched media teaches
**two** links (levels 0 and 1, the only ones in an authoritative position); the grandparent, whose
`relations` came cut, goes back to the frontier instead of becoming a root. The seed comes ready
from the caller because **`anilist` cannot import `files`** — and only the daemon knows the right
set.

**`franchise.go` — the franchise group, not the series.** Two "franchise" ideas live in this
package and must not be merged: `Series` (above) is the TV-only `PREQUEL` chain whose offsets are
the episode axis; `Franchise` is every anime a megapack can hold (TV, movies, OVAs, ONAs, specials),
reached through seven relation types **and** kept only when its name is similar to the seed's
([decisions/163](decisions/163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)). Only the
picker's mapping uses the group today; it is cached in memory (a day, an hour while an entry is
airing or uncounted) and not in the snapshot.

**`mal.go` — MyAnimeList, as a list source only.** It lives in `anilist` on purpose (it needs
`ttlCache`, the snapshot, `sendAnilistRequest` and `GetMediaByIDs`); there is **no** `internal/mal`
package and no `Account` type. A MAL entry becomes the same synthetic `MediaList` a standalone anime
gets, so `MediaList.Id == 0` means "standalone **or** MAL" and nothing can tell them apart by it.
What bites: `ErrMALEmpty` is a **failure** — every caller must treat it like a failed fetch, or the
account loses its deletion veto; and the status filter must run **before** `GetMediaByIDs`, or the
frontend poll hydrates the whole list every minute. The MAL account loops live next to the AniList
ones in `daemon/verification.go` and `api/endpoint_animes.go`/`api/standalone_guard.go`, keyed
`"mal:" + user` in `listStatuses`
([decisions/095](decisions/095-myanimelist-is-a-list-source-not-a-metadata-source.md)).

### `src/internal/nyaa/`

**`ScrapNyaaForAnime` returns packs and episodes in the _same_ list** — what splits them is
`daemon.partitionSearchResults`. It is the single search behind pack + episode resolution.

**Each scrape reads one category** (`Scope`, built by `searchURL` in `categories.go`): there is no
`c=1_0` search, since the parent category buries raws and non-English releases under English
seeders (sources.md). Every result records its `Category`. Which categories, and in which order,
is the daemon's (`Sections.Scopes`).

**The pack path needs more than one pending episode — except a one-episode entry**, which
`daemon.packsForWindow` lets through with **unlabeled packs only**: its release usually names no
number, so it is neither an episode nor a labeled pack
([decisions/123](decisions/123-a-one-episode-entry-covers-episode-1-even-when-the.md)).
`ExtractSeason` never reads "Cour N" (a part, [decisions/010](decisions/010-cour-n-treated-as-part-n-not-as-a-distinct-concept.md));
`reCourMarker` is only a cut point for `firstMarkerIndex`.

**Every scrape judges `Row`s** (`rows.go`): `fetchSearchPages` turns each page into rows
(`listRows`) before the scrape's own checks, and a scope carrying stored rows (`WithOffline`)
fetches nothing and hands every row of its category to the same checks
([decisions/190](decisions/190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)). The plain
listing (`ReadListing`, newest first, no query) is what the sweep reads: unlike a search it isn't
cut at 1000 results. `ReadFeed` is the RSS feed of the right-away download. The title check
caches each name's tokens (`name_cache.go`): without it a check over a month of rows spends
seconds per anime in regexes.

**`book.go` reads Literature names** (the books spec's step 2), for the book check and the book
endpoints (step 3). It is a parser of its own, not `ParseRelease` with more fields: a
book name has volumes and chapters, not episodes, and none of the anime readers (`ExtractEpisodeNumber`,
`IsBatch`, `extractFansub`) are safe on it. A bare number comes out `Unmarked` rather than as a
volume or a chapter
([decisions/226](decisions/226-a-book-releases-bare-number-is-left-unmarked-the.md)). Its golden
set is `testdata/book-names.json` (testing.md).

**`oped.go` is the one search that reads `c=1_0`**, Nyaa's whole anime section, Anime Music Video
included, and never `fetchSearchPages` (page 1 only, no scope, no offline rows): the standalone
creditless releases live in `1_1`, which the episode searches leave out. Its file test
`IsCreditlessOPED` is narrower than `IsCreditlessOrMenu` (no menus, previews or promotional
videos, no episode titled "The Ending"); the two are not interchangeable
([decisions/211](decisions/211-a-finished-animes-creditless-openings-and-endings.md)).

**Adaptive pagination** (`fetchSearchPages`, shared by the three searches): page 1, and it only
walks further while accepted candidates are below `enoughCandidates` (3) and the page has rows, up
to `ActiveMaxSearchPages()`. An error is only an error on page 1.

**Every Nyaa HTML request must go through `fetchNyaaPage`** — search pages and the `/view/<id>`
detail page alike. That is where `nyaa_request_delay_seconds` waits for the one global request
slot (`pacing.go`, [decisions/135](decisions/135-the-nyaa-request-gap-is-one-global-slot-held.md));
a new direct `httpGet` against Nyaa would skip the gap. `httpGet` itself goes through `nyaaClient`,
whose 30 s timeout covers reading the body: a Nyaa request with `http.Get` or a client of its own
would have none, and a stalled answer would hold the check and its lock until a restart.

**Episode search drops batches and movies, and the right guard is `hasMovieMarker`, not `isMovie`**
(decisions/053) — two similar functions and only one is safe here. A long series (>100 episodes)
**also** gets the 3-digit zero-padded variant, never in place of the plain one, and what unlocks it
is `LastAiredEpisode` (decisions/056).

**`ExtractPart` returns `nil` when the name declares two parts** ("(Part 1 + Part 2)", "(Season 4 Part
03+04)"): it covers both halves, and the first match would lie.

**The range read from the name is the first _plausible_ match, not the first match**
(decisions/083): it rejects a resolution tag (`[720-1080p]`), an inverted range
(`"Euphonium 2 - 01 ~ 13"` → `2..1`), a release year (`(2021-2022)`) and a season range (`S01-05`).

**A number the title owns before the episode is neither its season nor a batch**
([decisions/251](decisions/251-a-number-the-title-owns-before-the-episode-is.md)): "Kaiju No. 8 -
05", "Level 99 - 05", "Part 2 - 01", "22-7 - 05" and "[Erai-raws] 86 - 05" (a number that opens
the name is the title) have no season (`seasonMatch` skips the "2 - 07" match), and `IsBatch` counts
a number pair only when it goes up, so "Mob Psycho 100 - 05" is an episode. "Machikado Mazoku 2 -
07" is still season 2.

**`PackFileRange`** reads the range the pack actually carries from the detail-page file list, on the
same ruler as the name (decisions/084). Min-max **skips OP/ED, `S00E`, OVA/OAD, `.5` and episode 0**; an
isolated unmarked `total+1` drops when the AniList total is passed in; a contiguous run past the
total stays
([decisions/113](decisions/113-packfilerange-min-max-skips-extrasova-an-isolated.md)).
Restart-per-season packs (S01E01–12 + S02E01–12) **flatten onto the concatenated axis** (1–24)
so `#74`/`#78` treat them like a continuous pack; season folders already on one axis (Anime Time
AoT 01–87) keep min-max
([decisions/116](decisions/116-restart-per-season-packs-flatten-onto-the.md)).
**`IsVideoFile` lives here, not in `files`**, because both
read the same pack file list (the placement and the Librarian after download, `PackFileRange` before) and `files`
already imports `nyaa` — the other way would be a cycle. **`IsLeftoverMetadataOnly`** (`.nfo` files and a `.chapters`
folder are leftovers) lives here for the same kind of reason: the library sweep in `files` and a
deleted torrent's own folder pruning in `torrents` must apply one rule, and `torrents`
may not import `files` (`tests/unit/architecture_test.go`). The loose-number-before-extension pattern
is compiled from `videoExtensions`
([decisions/112](decisions/112-the-loose-episode-number-before-an-extension-is.md)):
adding an extension to the map is what numbers `Anime 01.<ext>`. Do not add `\.` to the dash
terminator (`- 17.5` would become 17).

**`detail.go` — view-page scrape for the picker.** `FetchTorrentDetail` builds the URL through
`ViewURL` (the `NYAA_URL` override lives only in `getNyaaBaseURL`) and **never takes a URL from the
caller**
([decisions/105](decisions/105-fetchtorrentdetail-builds-the-view-url-itself-it.md));
HTTP 404 is `ErrTorrentNotFound`, any other transport/non-200 is `ErrNyaaUnavailable`. Live Nyaa
stores the description as markdown source (`markdown-text`, newlines as `&#10;`); we render it
with goldmark and then sanitise
([decisions/115](decisions/115-nyaa-descriptions-are-markdown-source-render-then.md)).
Movie rows fill `DetailURL` the same way pack rows do — the description pane needs it.
`PackFileRange` still takes an absolute URL plus the AniList entry total (isolated `total+1`);
daemon callers that only have an id use `ViewURL`.

**`megapack.go` — names that propose, file lists kept forever.** `MegapackSignals` reads a name
(season range, "Complete Series", "+ Movies"); it only drives the picker's chip. A torrent's file
list is kept in the `nyaa_files` table of `state.db` once read (`SetFileListCacheDir`,
set in `cmd/daemon/main.go`; unset in tests and the debug run, which then read Nyaa every time).
`FetchTorrentDetail`, `PackFileRange` and the description read write it, `PackFileRange` reads it; an
empty list is never kept.

**`description_subs.go` — the description's subtitle languages.** `DescriptionSubtitleLanguages`
keeps its readings **in memory only** (by Nyaa id, for the run; a failed read isn't kept), unlike the
file lists above: there is no `nyaa-files/*.subs` file. It reads the description's subtitle segments,
not the whole text ([decisions/216](decisions/216-a-name-that-doesnt-say-its-subtitle-languages-is.md)).
The cache is keyed by Nyaa id only, so a sandbox pointed at a mock Nyaa must use its own data folder
(it does). The mapping of files onto entries is **not** here: `daemon/megapack.go` (`MapMegapack`)
needs AniList's group and the series axis
([decisions/163](decisions/163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)). The pass
reads none of it: the pack-path season filter still drops a season-range pack for a later season
(decisions/083).

**Sorting** (`priorities.go`): one comparator, `compareReleases`, for every kind of release:
uncensored, then resolution (the shared list), then the source family's place in `Families`
(`ReleaseFamily`: BD, WEB, DVD & TV; no source is WEB), then that family's own criteria in its order
([decisions/195](decisions/195-a-release-is-ranked-by-uncensored-then-resolution.md)). The `health`
criterion compares the **band** (`healthTier`, floors `10/50` seeders), not the raw score
(decisions/055). There is no FINISHED-only or movie-only sort: `SortTorrentResults` sorts with the
active ranking inside the scrape, `SortTorrentResultsBy` with a download queue's, and the daemon
sorts again only when the anime's queue has a ranking of its own (`rankResults` in
`daemon/search.go`). `Priorities.UnmarshalJSON` merges over what is already there (the partial
PUTs, decisions/161) and migrates the old one-ranking keys into the families. The `language`
criterion (`ReleaseLanguage`: dual, en, ja) is added to a ranking stored before it by
`UpgradeLanguage`, which runs only on stored data (`LoadConfigs`, `QueueStore.loadLocked`), never
in `UnmarshalJSON`: there it would undo every PUT that unticks it
([decisions/233](decisions/233-the-audio-language-ranks-first-in-every-family.md)). The ignore
list is only ever the active one (`ShouldIgnore`, inside the scrape: through `Scope.ignores` in
the three scope scrapers, where a scope `WithoutIgnoreList`, only the found files' online search's,
skips it, [decisions/288](decisions/288-the-found-files-online-search-skips-the-release.md); directly
in `ScrapNyaaForOPED`, which takes no scope). `SetPriorities` and
`SetMaxSearchPages`/`SetMaxBatchTorrentSizeGB` use the same atomic+restore pattern, pushed by
`files.LoadConfigs` on every successful load.

Resolution is canonicalized **in the extractor**, and codec presets are a reordering done in the
frontend (decisions/070).

**Title matching** (`nyaa_match.go`): technical tokens are stripped, the name is cut at the first
season/episode marker, and the Jaccard threshold depends on query length — `0.8` for ≤3 tokens
(stops "SAO" matching "SAO Alternative Gun Gale Online"), `0.4` for ≥4 (a fansub that embeds both
title translations). Only if the truncated name fails is each alternative title written **after**
the marker tried on its own (decisions/075). Each attempt is retried with a standalone "x" dropped
from both sides, so "Spy x Family", "SPY×FAMILY" and "Spy Family" match one another (decisions/166).
A query in Japanese, Chinese or Korean script (the native title, searched **last** by
`GenerateSearchTitleVariants`) compares only the name's words in that script (`cjkTitleTokens`, cut
at a Latin or a Japanese marker such as `第01話`/`#547`); a Latin query still ignores them, so no
existing match moves ([decisions/170](decisions/170-the-native-title-is-matched-on-its-own-script.md)).
A name with **no** marker (a whole-series release, old anime mostly) gets a second attempt of its
own, `unmarkedCandidates`: its `|` segments and each `(…)`/`{…}` group with title words, one at a
time; DVD-era tags (and "H.264", "10-bit" glued) are no title words, in every attempt and query
([decisions/171](decisions/171-a-name-with-no-episode-marker-gets-a-second.md)).
A plain number is never a title word, except for a title with no letter at all ("22/7", "86"): it is
matched on its numbers, and any other title with nothing to match matches **no** release, never
every release
([decisions/250](decisions/250-a-title-made-only-of-numbers-is-matched-on-its.md)).

**`nyaa_regex.go`** is package-level precompiled regex, so it is not recompiled inside a
per-torrent loop. `videoExtEpisodeRegexp` is the one builder (from `videoExtensions` at init).

### `src/internal/shoko/` — the Shoko Server client

Reads a Shoko library (v3 API, measured against v5.3.3: the facts are in the Shoko spec's "Measured
against v5.3.3"; Shoko 6.0.0 works too: its renamed folder endpoint and hub events are read in
`client.go` and `watch.go`, [decisions/148](decisions/148-shokos-change-events-refresh-only-the-series-they.md)); it never writes to Shoko beyond signing in and `ImportNewFiles`, the drop
folder's "import new files" request. It imports no internal package but `state`, where `store.go` keeps its synced state.
`client.go` is the API; `match.go` is `MatchEntry`/`OwnedOf`, the AniList-to-Shoko match through
the MAL id ([decisions/146](decisions/146-an-anilist-entry-matches-a-shoko-series-through.md)); `store.go` is the synced state in the `shoko` table, one full sync then
only files imported since the newest seen (`NewestImport`, `NewestImportIDs`); `watch.go` is the
SignalR client for Shoko's change events (`/signalr/aggregate`; the `shoko` feed on Shoko 5, the
`release` and `file` feeds on Shoko 6, whose events name AniDB anime and files that the daemon turns
into Shoko series), and `Store.RefreshSeries` re-reads the series an event names ([decisions/148](decisions/148-shokos-change-events-refresh-only-the-series-they.md)).

The daemon half is `daemon/shoko.go`, `ShokoService`, held by the `State` (`SetShoko` in
`cmd/daemon/main.go`; nil in tests): `ForPass` runs once per pass after the anime list is built,
syncs when due, matches each anime (MAL ids from `anilist.MALFactsOf`, a query of its own) and
hands `processAnimeEpisodes` each anime's owned episodes, which leave the list both selections walk
([decisions/147](decisions/147-episodes-already-in-shoko-leave-the-list-both.md)). The anime page reads the last pass's outcome (`AnimeStatus`); there is no
per-request match. `RunAnimeDebug` takes the service too and drops the episodes in Shoko from the
last sync on disk, as the pass would. `ShokoService.Watch` (a goroutine from `main.go`) keeps the store current between
passes: an event refreshes its series and works the matches out again (`rematch`) without a pass. Manual downloads (`ManualDownloadEpisode`) don't look at Shoko: the user picked
the torrent.

**A download folder in one of Shoko's import folders** (the folders read from Shoko and kept in
the `shoko` table, `Store.ImportFolders`; `ShokoService.ShokoFolder` matches a root through
`shoko_path_map`; `jobs.go`'s `shokoTakesTorrent` asks it for the torrent's root,
`Placement.RootOr`, before the organize) is spread over three files, and none of them calls Shoko synchronously
([decisions/152](decisions/152-a-library-that-is-a-shoko-drop-folder-releases.md)):
`jobs.go`'s organize marks the records `HandedToShoko` (the torrent keeps seeding), then
`processDueJobs` calls `ShokoImporter.RequestImport` once per tick that organized such a torrent
(`executeJob` reports it); `shoko_import.go` coalesces
those into one `ImportNewFiles` per `importSettle`, the pass (`ForPass` → `retryImport`) sends a
failed one again, and `releaseMovedByShoko` releases a handed-off torrent whose files Shoko moved;
`episodes.go`'s `removeEpisodesAndLinks` never deletes a handed-off torrent's files (a seeding one
leaves Kept with `keepData`, a released one's placement is forgotten), and that check comes before
the placement lookup, or a pack's second record would find the placement forgotten and delete its
file by its library path. The queue gets the service through `JobQueue.SetShoko` before `Start`
in `main.go`; the `State` holds the same one. There is no setting naming Shoko's folders: the app
reads them from Shoko, and only a torrent in a folder inside one of them is handed off. `GET
/shoko/status` answers per saved download folder; the settings page shows that answer and never
works it out itself.

**Removing a pack's episodes already in Shoko** (`shoko_packs.go`, `dropShokoPackFiles`, run by the
pass after `ForPass`, [decisions/153](decisions/153-a-packs-episodes-already-in-shoko-are-removed-for.md)):
for an anime that doesn't keep them (`Config.KeepsShokoPackEpisodes`), the files
`nyaa.FilesInPackWindow` maps to its episodes in Shoko with no record of the app are marked
`PlacedFile.Skipped` through `TorrentBackend.SkipPlacedFiles` (qBittorrent: `filePrio` 0 by file
index) and deleted once the placement is `Completed`, while qBittorrent keeps seeding the rest.
Everything that checks a placement's files on disk must skip `Skipped` ones.

### `src/internal/torrents/` — the qBittorrent backend

`QBitBackend` (`qbittorrent.go`, `qbit_client.go`) behind the `TorrentBackend` interface: the
user's own qBittorrent 5.0+ through its Web API, the app's **only** torrent client
([decisions/021](decisions/021-embedded-torrent-client-hardlink-into-library.md),
[decisions/142](decisions/142-qbittorrent-stops-each-placed-torrent-at-its.md)). Tests use the
in-memory `FakeBackend`; `cmd/daemon` `newTorrentBackend` always builds `QBitBackend`. Negative
facts that save a search: **there is no built-in client** (rain, `SessionManager`, `session.go`,
`staging.go` are gone since 2026-11), **no app-side download queue** (no `queue.go`, no
`queue.json`: `queued` and the download order are qBittorrent's own queue), **no hardlinks and no
`.torrents` download copy**, and no `torrent_client` or `library_mode` config key. `torrents`
doesn't import `files`: `daemon.QBitSettingsFrom` converts the config, and `keep_found_files`
is pushed by `files.ApplyNyaaSettings` (`SetKeepFoundFiles`). Every add is a magnet except a found
torrent's, uploaded from its `.torrent` file (`AddMetafile`, multipart `torrents/add`), which also
refuses a hash qBittorrent already has in any category. An add qBittorrent took is added, listed
or not, and an add call that broke on the way back first asks qBittorrent whether it has the
torrent: an error sends the caller to its next release, and the first one would download with no
record ([decisions/272](decisions/272-a-torrent-qbittorrent-took-is-added-even-when-it.md)). `metainfo.go` reads `.torrent` files
(exact lengths, piece hashes, `VerifySample`); `MakeMetafile` builds them for tests. A placement
with `Existing` (found files) keeps those paths, skips the rest, is `Completed` once planned, and is
`Protected` while `keep_found_files` is on: `RemovePlacedFiles` and `Remove` then delete nothing
([decisions/215](decisions/215-a-file-already-on-disk-is-tied-to-its-nyaa.md)).

**What the daemon sees comes from one poll loop on `sync/maindata`** (2 s): `List`/`Get` read its
merged snapshot, filtered to the app's category; a change into complete or into
`error`/`missingFiles` fires the callbacks (none for a torrent first seen complete). Nothing under
the backend's lock (`QBitBackend.mu`) touches the disk: a download folder on a network share can
hang a stat, so the poll works out the stop errors (`stopError`, which stats folders) and the
missing folders of `guardStaging` without it, and `List`/`Get` read the stop errors it kept. A
placement's folder is its download root, or the library when it has none (`Placement.RootOr`):
`missingFolder` and `stopError` take the library's path, so a torrent in a library whose drive went
away is stopped and waits like one in a missing root ([decisions/284](decisions/284-every-path-that-adds-a-torrent-into-the-library.md)).
Every restart of a stopped torrent that needs a check is a start, then a recheck (`startThenRecheck`):
qBittorrent 5.3.0 stops a torrent rechecked while stopped once the check ends, and swallows a start
sent meanwhile ([decisions/289](decisions/289-a-stopped-torrent-is-started-before-qbittorrent.md)). `Ensure`
connects (Web API 2.11+, the category) or, when connected with unchanged settings, only pings: a
qBittorrent that went away fails the pass, with the `torrent_backend` pass error. The same poll
keeps the app's limits on every torrent of the category (`enforceLimits`): no share limit
(qBittorrent's global one could remove the library's files) and, with `disable_seeding`, the
upload floor. qBittorrent's queue is global, so `SetMaxActiveDownloads` reaches it only with
`qbittorrent_manage_settings` (`syncManagedSettings`, on every `Ensure` and on the next poll after
a change, which also turns off the ".!qB" extension and moves memory-mapped disk I/O to pread).
`Remove` deletes `.!qB` names too, whichever way the extension is set. Both in
[decisions/144](decisions/144-with-qbittorrent-the-apps-torrents-never-have-a.md). The incomplete
folder is qBittorrent's per-torrent download path: qBittorrent moves a finished staged torrent
into the library itself, `FinalizePlacement` waits for that and clears the path, and a redownload
happens in place, by a recheck ([decisions/145](decisions/145-with-qbittorrent-a-staged-torrent-downloads-into.md)).
Progress stands in for piece counts (`qbitProgressScale`): the failure handler keeps data on
`PiecesHave > 0`. The status slugs (`status.go`, `qbitStatusSlug`) are a contract with the web UI;
there is no `stopping` slug.

**Download-folder identity** (`rootmarker.go`): `.aad_root` lives **inside** the library
(`<library>/.aad_root`) and travels with it; `download_root.id` lives in the config folder, which
the user does not move. The pair is how a moved/deleted/swapped library is detected
(decisions/034). With no id recorded (first run or upgrade) it is **never** a swap, and a marker
still in `<library>/.torrents/` (hardlink era) is read when the new one is missing, then written
anew. The markers never create the library folder, and the id is recorded only once the library
holds its marker. A library folder that isn't there is **not** a swap either (`readMarkers`), so a
connect while the drive is away latches nothing that outlives the drive's return
([decisions/276](decisions/276-a-library-on-record-that-is-missing-stops-the.md)). A folder that is
there without the recorded marker is **held**, never swapped on its own: the check's gate refuses
it (`torrents.ErrLibraryNotOnRecord`, pass error `library_not_on_record`), qBittorrent's poll stops
the torrents in it (`libraryAway`), and nothing marks it. Only the user's word, `AdoptLibrary` (POST
`/library/adopt`, or a settings save that sets a new library path), marks it and latches the swap
([decisions/290](decisions/290-a-library-folder-that-isnt-the-library-on-record.md)). The swap is
read by `ConsumeRootSwap` in the check, because the manual-download endpoints also call `Ensure`. The `placements` table lives **outside** the library (in `state.db`), so
it survives a library-path swap.

**Placement** (`placement.go`): every torrent the app adds is placed — its files' library paths
decided before the add — and qBittorrent applies it: a placed torrent is added at its root and
stopped at its metadata; the poll loop's `applyPlacement` freezes the file map, renames every file
to its planned path (`.part` while downloading) and only then starts it, so qBittorrent never
writes a byte under the torrent's own names. What bites:

- **The daemon registers the placement BEFORE `backend.Add`** (`daemon/placement.go`,
  `registerPlacement`, called in `attemptDownloadWithRetries`, `addAndPrioritize` and `addOPED` — the only three
  adds). The backend applies the placement it finds when the metadata arrives; one registered
  after the add may be too late. A new add path must call it too.
- **The file map is frozen once made** and `register` keeps a hash's first placement: nothing ever
  moves a seeding file ([decisions/136](decisions/136-direct-mode-places-a-torrent-before-the-add-and.md)).
- **The store writes one row per change, never its whole map**, and a change made after a wait
  goes through `change` on the placement as it is now. A table that couldn't be read at start
  (`PlacementsReadable` false) knows only this run's placements: a whole-map save would delete the
  rest, and the staging sweep would read every download as abandoned, so it doesn't run
  ([decisions/246](decisions/246-the-placements-table-is-written-one-row-per-change.md)).
- **Stored paths are relative to the library root** (`completed_anime_path`, what `Ensure` is
  given). `Placement()` / `Placements()` hand them back resolved; the store, `planFiles` and
  `ownerOf` work relative. Anything that deletes or opens must use a resolved placement —
  `pruneOrphanPlacements` skips unresolved ones, which would otherwise resolve against the
  process's working directory. `Resolve` copies each `PlacedFile` whole and only rewrites its
  `Path`: rebuilding it field by field dropped `Skipped` (decisions/153).
- **A placement may live in another download root** (`download_roots`,
  [decisions/154](decisions/154-several-download-roots-each-placement-records-its.md)):
  `RootPath` set, `Resolve` uses it instead of the library, and `ownerOf` claims a path per root. A
  placement in the library keeps `RootPath` empty, so a moved library still carries it. Anything
  that joins a root to a stored relative path by hand must use `Placement.RootOr(library)`.
  qBittorrent adds a placed torrent with its root as save path. The root is chosen by the daemon's
  disk budget (`reserve(…, rootOrder(…))` returns it), never by the placement code; the folder-swap
  marker still watches the library only.
- **Book titles search through the anime search queue's table** ([decisions/232-a-book-titles-missing-volumes-are-picked-by-the.md](decisions/232-a-book-titles-missing-volumes-are-picked-by-the.md)):
  `SearchReasonBook` entries, kept by `observeBooks` and left alone by `observeQueue`; `dueEntry`
  runs them after the anime entries (checked against the followed titles, not the anime snapshot)
  when `book_search_queue` is on, and the books worker (`runBookSearchWorker`) from its own daily
  budget. An entry leaves only for what is known: a title that is followed with nothing to search,
  or one not followed after a book check that read every list. AniList down keeps every schedule
  ([decisions/239](decisions/239-a-book-titles-search-queue-entry-outlives-an.md)). The book check also
  matches the daily sweep's English Literature rows offline. The fixed rule is `pickBookReleases`.
- **A book torrent is the OP/ED pattern again** ([decisions/231-a-book-torrent-follows-the-oped-pattern-and-lands.md](decisions/231-a-book-torrent-follows-the-oped-pattern-and-lands.md)):
  `PlacementBook` puts every taken file flat in `<books folder>/Manga|Light Novels/<Series>/`
  (Komga reads a subfolder as a series), and its `book_downloads` record stands in for episode
  records in organize (`organizeBook`, never Shoko), `reconcileBooks`, the orphan sweep, the failure
  path, the removal and the disk budget. A title's next release joins its folder through
  `bookPlacementOf`, not `pinSeriesDir` (which keeps the base name only).
- **A followed title may not be AniList's** ([decisions/296](decisions/296-a-book-title-can-be-followed-without-anilist-under.md)): its id is then
  the app's own (`files.IsOwnBookID`, from a billion up), and its record its media (`ownBookMedia` in
  `books_follow.go`). Anything about to ask AniList for a book by id checks that first (`bookViews`,
  `bookMedia`, `FollowBook`). `books_scan.go` follows nothing: following is the user's, in `books.go`
  and `books_follow.go`.
- **A book title without an AniList id is its name** ([decisions/291](decisions/291-the-daily-book-scan-judges-each-sweep-once-and.md)):
  the daily scan (`books_scan.go`, run by `BookVerification` once per sweep) leaves the followed
  titles' releases to `matchSweptBooks` (but those it would miss, decisions/296), and takes one that
  isn't AniList's (`book_scan_anilist`)
  with media id 0 and its Kitsu title, else its name's, as `Name`.
  `sameBookTitle` is what `bookPlacementOf`, `bookRootOrder` and `bookDownloadsOf` compare with: the
  id, or the name (case and punctuation left out) when neither is AniList's. Comparing ids alone would
  put every unknown series in one folder. Such a title is followed by nothing and has no title page
  until the user follows it (then these releases are its own); its downloads show on Downloads and in
  `books daily`.
- **Two book scans, one judge** ([decisions/292](decisions/292-the-past-book-scan-reads-english-literature-by.md)):
  `bookJudge` (`books_scan.go`) reads rows (`judge`, no lock) and adds by the fixed rule (`take`).
  The daily scan runs both in the book check, under the check lock; the past scan
  (`books_past_scan.go`, started by hand) reads `nyaa.LiteratureBySeeders` page by page, at most
  `nyaa.LiteratureMaxPages` (Nyaa answers 403 past page 100), judges each page without the lock and
  takes `holdCheckLock` only for its adds. Its verdicts live in memory (`GetPastScan`); there is no
  table for them.
- **Three ways to list the download folders, and `Roots()` is the one that leaves some out**
  ([decisions/228](decisions/228-a-download-folder-has-a-kind-anime-torrents-go-to.md)):
  `Config.Roots()` is anime's (the `kind: books` folders skipped, the library when no anime folder is
  listed), `BookRoots()` the books folders, `AllRoots()` both. Picking a torrent's folder reads
  `Roots()` (anime) or `BookRoots()` (books), never `AllRoots()`. What checks every folder reads
  `AllRoots()`: the disk status, qBittorrent's test and path map, the incomplete probe,
  `RootNamed`, `RootMinFreeGB`.
- **A Kept placement's files belong to the user** (`SetPlacementKept`, and `KeepPlacements` for
  `daemon.RetireRain`'s unfinished downloads): neither the orphan sweep nor a removal before the
  metadata deletes them ([decisions/137](decisions/137-direct-mode-deletes-through-the-torrent-and-keep.md)).

Organize (`daemon.organizeTorrent`) renames the `.part` files or waits for a staged torrent's move
(`FinalizePlacement`) and records the placed video paths; deletion is `Remove(hash, false)`, which
deletes the placed files; `RemovePlacedFiles` deletes a released placement's files by hand (and a
leftover rain `<file>.aad-moving`) ([decisions/137](decisions/137-direct-mode-deletes-through-the-torrent-and-keep.md)).
A finished placement's file deleted outside the app is never recreated on its own: qBittorrent
reports `missingFiles`, the torrent stays stopped with `ErrPlacedFileMissing`, the
deleted-outside-the-app warning ([decisions/139](decisions/139-a-direct-mode-file-deleted-outside-the-app-is.md)).
The way back is `RedownloadPlacement`, which reopens the placement and has qBittorrent recheck and
fetch what is missing in place ([decisions/140](decisions/140-redownloading-missing-files-adds-the-same-torrent.md)).
The staging root is never created (`ErrIncompleteFolderUnavailable`, guarded by `guardStaging`):
don't `MkdirAll` it, and don't drop a torrent stopped with that error. A moved incomplete folder is
followed by `daemon.adoptMovedStaging`, and `pruneStagingLeftovers` never removes an unfinished
torrent's folder, whatever root it names. `TorrentInfo.DataDir` is the torrent's save path (the
series folder), not a folder holding the torrent's raw paths: anything joining `DataDir` with a
`FileInfo.Path` must go through `Placement.Files` instead (`api.videoCodecOf` does).

### `src/internal/notifications/`

`Notify` fires in goroutines; `Flush` fires the pending one **synchronously** and only returns when
the requests have finished — it is called on shutdown, where a goroutine would be the same as not
sending.

`NewEpisode` only fires when there is **at least one magnet to try**. An episode with no search
result fires **nothing** — not found is waiting, reported by `episode_stuck` after 48 h — and neither
does an add refused for a full disk (`disk_low`'s `blocked` level). `DownloadFailed` is a real
failure only (add refused, torrent dropped), once per (episode, infohash) via `firstFailure`
([decisions/128](decisions/128-download-failed-reports-a-real-failure-once-per.md)).

**One torrent is one notification.** A pack's records reach the template as ONE `Episode` with
`PackSize` = its record count (`daemon.episodeItems`, `torrentItem` in `processAnimeEpisodes`), so
a pack is one push and one Jellyfin/Plex scan for `new_episode`, `download_failed`,
`download_completed` and `episode_deleted`. A pack's text names only the anime and its
`{{episode}}` is blank — the variable is never a range. `NotifyAll` with the window off fires one
webhook **per item** (two animes deleted together are two pushes). In `processAnimeEpisodes` the
loop meets a pack once per episode: `new_episode` goes out on the first one, keyed by the first
candidate's magnet; `download_failed` waits for the loop to end and goes out only if no episode
got the torrent added ([decisions/124](decisions/124-a-torrent-is-one-notification-a-pack-goes-out-as.md)).

**Per-webhook anime filter (`anime_sources`).** The package doesn't know AniList or the standalone
file: the daemon injects `daemon.NotificationSources` with `SetSourceResolver` at boot. The
resolver makes **no network call**: it reads `passLists`, the per-account lists the last pass
fetched (download statuses in `searchAnilist`, delete statuses of the animes on disk in
`fetchListStatuses`), plus the
standalone file. Each filtered webhook gets its share of the items, with the template built from
that share. An anime no list holds is **unknown and fail-open**: it reaches every filtered webhook,
and so does everything when no resolver is wired ([decisions/126](decisions/126-a-webhooks-anime-filter-is-resolved-when-it-fires.md)).

**Two per-account records of the same fetch, not one:** `passLists` (`notification_sources.go`)
is which anime each account holds, for the webhooks; `passMembership` (`lists.go`) is which anime
each account's **status lists and custom lists** hold, for the lists made in the app. Both are
written in `searchAnilist` from the same answers, both keep a failed account's previous answer, and
neither is stored on disk ([decisions/199](decisions/199-a-list-made-in-the-app-is-its-sources-plus-the.md)).

**Alert events** (`isAlert`: `library_missing` onward) are about the library or the daemon, not
one episode being fetched. Their items carry `Text` — the line, verbatim, no episode-run grouping —
and the title comes from `alertTitle`. The text and the edge tracking that keeps a state from
firing every pass live in `daemon/health.go`; `notifications` only delivers and keeps the
`notification_state` store (`UpdateState`). `check_failing` is counted from a defer in
`AnimeVerification`, not in the loop: a `POST /check` pass counts, a cancelled one doesn't
([decisions/127](decisions/127-a-state-alert-fires-on-the-edge-and-remembers-it.md)).
The alerts about a **finished** pass are evaluated in `alertsAfterPass`, called right after
`SetLastCheckReport` with the aggregated `problems`/`limits`: an aborted or cancelled pass has no
report and evaluates none of them. `disk_low` there is not the `/status` `disk_low` flag (the
Status banner, `daemon.DiskLow`): the banner asks "would a 0-byte add be refused now", the event
has its own warning floor (2 × `min_free_disk_gb`) and a `blocked` level fed by the pass's
`IssueDiskFull` problems.

`episode_stuck`'s clock is per (anime, episode), in `notification_state`. Three feeds: the pass's
problems (`trackEpisodeStuck`, awaiting-earlier and awaiting-approval left out), `HandleTorrentFailure`
(`recordTorrentDrop`, every record of the hash — a dead torrent's add → stall → drop loop never
reaches the report, because every add succeeds), and organize (`clearStuck` in `jobs.go`, the only
thing that ends a run). A clock fires only while its last problem is under `stuckRecent` (3 h) old:
an episode found late that then downloads slowly is not "stuck". Clocks of an anime outside the
pass's `watching` set are dropped.

The library alerts (`season_complete` onward) read the `downloaded_episodes` table **again** after
`handleSavedEpisodes`, not the start-of-pass snapshot: what the pass's own cleanup deleted is never
reported. The `seeded` flag ([decisions/127](decisions/127-a-state-alert-fires-on-the-edge-and-remembers-it.md)) keeps the first pass after the
upgrade from announcing the whole library (`episode_limit_reached`, `season_complete`).
`leftover_files` is skipped on a pass where some configured list account did not answer
(`passLists.allRecordedSince`, from the per-account record times): `accountLists` keeps a failed
account's previous list for the source filter, so "is the anime off the lists" can't be read from it
on such a pass. With batching off, an alert's items from one evaluation still go
out as **one** webhook (`NotifyAll`). System alerts carry
`AnimeID == 0`, which `itemsFor` lets through every `anime_sources` filter.

**A webhook's URL and headers are secrets** (the ntfy Bearer, the Discord/Slack path, Telegram's
`bot<token>`). `fireWebhook` passes every net/http error through `redactURLError` (scheme + host
only) before logging or returning it — a raw `*url.Error` prints the full URL into `daemon.log` and
the Test toast. The CLI's `config set` doesn't echo a value under `notifications`/`notifications.webhooks`.
`config get` and `notifications preview` do print them: showing them is what those commands are for.

**A webhook's name is its identity** — `FireTestWebhook` fires the *first* webhook with that name.
Only the web form (`Notifications.svelte`, `nameTaken`) refuses a name that is already taken; the
backend does not validate it, so `config set` can still save two webhooks with the same name.

Notifications are grouped by window, and JSON escaping happens **only in the body and only when the
preset declares `Content-Type: application/json`** (decisions/047).
Header values have `\n`/`\r` stripped: `net/http` rejects the whole request with them, and ntfy
uses a header for the title.

Template variables (URL, headers and body): `{{title}}`, `{{message}}`, `{{anime_name}}`,
`{{episode}}`, `{{reason}}`, `{{anime_id}}`, `{{torrent_hash}}`, `{{count}}`. In a window with N > 1,
`{{message}}` becomes one line per run of consecutive episodes of the same anime and reason —
episodes are sorted before collapsing, because organize fires in completion order.

### `src/internal/browser/` — the in-app browser

The design and its measurements: [the spec](../superpowers/specs/2026-11-27-in-app-browser-design.md).
A `Manager` (one per app, made in `main.go`) runs zero or one browser; a `Store` keeps the gathered
list. Nothing here runs at boot: the Browser page's `POST /browser/start` starts it.

- **Start** (`Manager.Start` → `launchInstance` in `process_linux.go`): finds the parts on `PATH`
  (`install.go`: `Xkasmvnc`, else an `Xvnc` that says KasmVNC — TigerVNC's `Xvnc` has the same
  name; `kasmvncpasswd`; `/usr/share/kasmvnc/www`; `firefox-esr` before `firefox`;
  `matchbox-window-manager`, optional; `bwrap`, optional; the first writable `/dev/dri/renderD*`),
  writes the profile (`profile.go`), then starts KasmVNC on the first free display from `:20` and a
  free 127.0.0.1 port, the window manager, and Firefox, each in its own process group with
  `Pdeathsig`, so a crashed app leaves none behind. **Not Windows or macOS**: `process_other.go`
  answers `ErrUnsupported`.
- **Firefox is restarted when it closes** (its last tab closed, a crash) by `watchFirefox`; five
  closes within a minute stop the browser with `last_error`. KasmVNC dying stops everything.
- **Without a window manager Firefox doesn't fill the display** (it opens at 1280×810 on 1600×900)
  and doesn't follow the web client's resizes; matchbox maximizes it and follows them. Hence
  `window_manager` in `missing`, though the browser starts without it.
- **The profile is the only place extensions go** (decisions/186). The first start opens
  `https://nyaa.si/`; later ones restore the session (`hasSession`), since "restore the last session"
  with none opens a blank tab.
- **Viewers and the idle stop**: every WebSocket the proxy tunnels is a viewer
  (`ViewerJoined`/`ViewerLeft`); with none, the browser stops after `browser_idle_stop_minutes`.
  The page's frame is one viewer, a LAN client another.
- **Access** (decisions/187) and **bubblewrap** (decisions/188).
- **Sharpness** (decisions/187, 2026-11-28 amendment): the page's frame asks KasmVNC's client for
  `browser_quality`'s preset and, on a scaled screen, `enable_hidpi`, so the display has the
  screen's real pixels; Firefox then draws at the same scale (`pixel_ratio` on start), or it would
  be half size. A few seconds after a fresh start the client can shrink its display; the page
  checks every 3 s and sends the frame a resize event (`frameNeedsResize`). A restart for a new
  scale isn't counted as a close by `watchFirefox` (`instance.rescaling`).
- **The gathered list** (`gathered.go`): the add-on (`addon/`, embedded and zipped into the profile
  with the app's address in `config.js`) posts each page; `Store.Add` keeps the page's links and
  lifts the releases — a Nyaa row (named, sized, with seeders and its magnet) or any magnet or
  `.torrent` link — keyed `nyaa-<id>`, else `btih-<info hash>`, else `url-<hash of the .torrent
  URL>`. A release seen again keeps its star and sent marks. The `gathered` table is saved (the
  rows that changed) 3 s after a change and at shutdown (`Flush`). **Sending** a release to an anime is not here: the web UI hands
  its magnet to the torrent picker, which adds or replaces through the usual endpoints, then marks it
  sent.

### `src/internal/kitsu/` — the books' details site

`Search` is Kitsu's public manga search (no key; it answers 406 without its
`application/vnd.api+json` Accept type), cached a day in memory. The book scans call it for a
title they don't match to a followed one or to AniList: its canonical name files the release, its
volume count (once finished) and one-shot kind number it. Add book searches it beside AniList, and
following a title without AniList reads it once (`Search`, or `Get` by id;
[decisions/296](decisions/296-a-book-title-can-be-followed-without-anilist-under.md)). `KITSU_URL`
overrides its address ([decisions/294](decisions/294-the-book-scans-file-a-release-by-its-kitsu-title.md)).
It is not a metadata source for the reader and stores nothing.

### `src/internal/vpncheck/` — the live tests' VPN guard

Used only by the live tests and `--debug-anime`: `Guard` fails unless the traffic to each host
leaves through a tunnel interface, asked of the kernel so WireGuard's policy routing counts, then
swaps `http.DefaultTransport` for one that checks every connection the same way
([decisions/293](decisions/293-every-live-test-and-live-debug-tool-refuses-to-run.md)). The daemon,
the CLI and the web UI never call it. It must not import `nyaa` (the nyaa package's own live tests
import it); Nyaa's host comes from `nyaa.BaseHost()` at the call site.

### `src/internal/updates/` — update check and the built-in updater's daemon side

Two halves, not to be confused: `updates.go` **checks** (asks GitHub), `install.go` **installs**
(asks the updater the zip's Makefile installed next to the app). Neither replaces a binary.

**The check.** `Start` (from `main.go`) asks GitHub 2 min after boot, then every 24 h, and at once
after `Recheck` (a changed `update_channel`, `check_for_updates` turned back on). A `dev` build
never starts it; `check_for_updates` and the channel are read before **every** check, so turning it
off stops the requests and clears `Latest()` without a restart. The channel in effect is
`EffectiveChannel`: empty follows the running version, pre-release on an rc. `stable` reads
`releases/latest`, which never returns a pre-release, so a stable install is never offered one
([decisions/221](decisions/221-a-tag-with-a-hyphen-is-a-github-pre-release-that.md));
`pre-release` reads `releases?per_page=20` and takes the highest version, drafts left out
([decisions/282](decisions/282-the-update-channel-follows-the-running-version.md)). Every failure
(network, non-200 — the 60/h unauthenticated rate limit included —, an unparsable tag) is a `Debug`
line and another try next tick: never a pass error, never a notification. `Newer` is a hand-rolled
X.Y.Z compare (no semver dependency): a prerelease is older than its release and `rc.N` orders rcs;
the runner's bash `newer` is the same rule and must stay so. The announcement is deduped by the
daemon (`daemon.NotifyUpdate`, `update_announced` in `notification_state`), not here; `main.go`'s
`onNewer` also hands the version to `Installer.AutoRequest` when `auto_update` is on.

**The updater** ([decisions/280](decisions/280-the-daemon-never-replaces-its-own-binary-it-writes.md)).
The flow crosses three files outside Go: the daemon writes the tag into `<data folder>/update-request`
(`Installer.Request`, temp file + rename) → `nyaanchiver-update.path` (`PathExists=` that file)
starts `nyaanchiver-update.service` → the runner `nyaanchiver-update` (`infra/linux/nyaanchiver-update.sh`)
reads and removes the request, checks the tag, downloads `install.sh` **of that tag** and runs it
with `--version <tag>` (`--system` for a system install) → `install.sh` checks the zip, runs `make`,
which stops, replaces and restarts the daemon, then refreshes the installed components
([decisions/283](decisions/283-an-app-install-updates-the-in-app-browsers-parts.md)) → the runner
writes its result. System install: units in `/etc/systemd/system`, the runner as root, the result
in `/var/lib/nyaanchiver-update/update-result` (root's folder,
[decisions/281](decisions/281-root-never-acts-as-root-where-the-service-user-can.md)). User install:
user units, the runner as the user, the result in `<data folder>/update-result`. `install-global`
has none. What bites:
- `Installer.Support` offers it only when a path unit's `PathExists=` is **this** daemon's request;
  a container (`/.dockerenv`, `/run/.containerenv`), Windows, another OS and a `dev` build never.
- `Status` reads files only: the daemon is restarted in the middle of an update, and the new one can
  come up while the runner still updates the browser's parts (still `running`). A result `running`
  for over 35 min reads as failed (the unit's timeout is 30 min).
- The result is `key=value` lines, a blank line, then the output's tail, not JSON: the runner is
  bash. `readResult` parses it; change both together.
- The runner asks the installed daemon `--version` (`cmd/daemon/main.go`, before the data-folder
  lock) to refuse a downgrade; an install from before that flag would read as unknown and refuse.
  The installers ask the CLI's `--version` instead, which every release has.

### `src/internal/diagnostics/` — bug report

`logfiles.go` is the odd one out: the log viewer's file list and reader (`DaemonLogFiles`,
`TailDaemonLogFile`) serve the log **raw**, like the live log has always been, because the viewer is
the user's own screen behind the login. What leaves the machine (the report, the export) is what
gets redacted; don't route the viewer through the redactor. A rotated file's name is lumberjack's
UTC stamp (`backupTime`).

Builds the report bundle from **the data dir only** — config, `anime_settings` (the table of `state.db`
through `state.Existing`, which never creates the database; the file on an install this version never
started),
`daemon.log` (or the newest `daemon-*.log.gz` after a rotation), `crash-pending.log` — and never
asks the running daemon. That's what lets the CLI `report` command build the same bundle
with the daemon dead. The config is read as a raw map, **not** through `LoadConfigs`: a config that
fails to load is exactly what a report must still carry. Nothing is ever sent; the user attaches
the file by hand ([decisions/102](decisions/102-the-bug-report-has-no-backend-consent-is-the-act.md)).

- **Redaction is by log key** (`redact.go`, `keyClasses`): keep / drop / pseudonymize (usernames →
  `userN`) / title (`<title-N>` when titles are off). A key missing from the table is treated as a
  title at runtime, and `keys_test.go` fails the build for any `.Str("key", …)` in the source that
  isn't classified ([decisions/103](decisions/103-log-redaction-is-by-key-and-a-test-forces-every.md)).
  On top of the keys, free text is scrubbed: webhook URLs/headers anywhere → `<webhook-N>`, the
  home dir → `~`, URLs to hosts outside the allowlist → `<url>`. `"HTTP request"` lines are dropped
  whole (they carry the LAN IPs)
- **Crash lifecycle** (`crash.go`): the runtime writes a fatal panic to `crash.log`; the next boot
  (`StartCrashCapture`) promotes a non-empty one to `crash-pending.log`; handling it in the UI
  (`DELETE /diagnostics/crash`) moves it to `crashes/`, newest 5 kept. An older pending crash
  nobody handled is archived before a new one takes its place, so none is lost. `StartCrashCapture`
  returns `promoted`; `main.go` holds it until the config can be read and then fires
  `daemon_crashed` (`daemon.NotifyPreviousCrash`) — capture runs before the logger and the config
- `environment.go` reads the OS through a `host` struct (goos/getenv/readFile) so the docker,
  systemd and desktop detection is testable without the real machine

### `src/internal/state/` — the app state

One SQLite database per data folder, `state.db`, through `modernc.org/sqlite` (pure Go: the builds
stay `CGO_ENABLED=0`). Every store of the process shares one `*DB` per folder (`Open` keeps the
map; one connection, so in-process transactions never fail busy) and has one `Table`
([decisions/218](decisions/218-app-state-lives-in-one-sqlite-database-one-row-per.md)).

- **A store keeps its whole-map logic.** `Rows` reads every row, `Save(rows)` makes the table hold
  exactly those rows in one transaction, writing only what changed (a `List` table keeps its order
  in `pos`, with gaps). `Put`/`Get`/`Delete` are for the folder stores (sweeps, file lists), whose
  records are big and read one at a time, and for the placements store, which writes the one row a
  change touched so a table it couldn't read keeps its rows
  ([decisions/246](decisions/246-the-placements-table-is-written-one-row-per-change.md)).
  `Encode`/`Decode`/`EncodeMap`/`DecodeMap`/`LoadDoc` turn
  records into rows and back.
- **The import is lazy and runs once.** A `Table` does no I/O until first used; then it creates its
  table and, unless `imports` names it, reads the old file with the store's own parser, writes the
  rows and the mark in one transaction, and only then renames the file `<name>.migrated`. A missing
  file marks it too. A file that fails to read or parse is left, unmarked, and `Rows`/`Get` return
  that error for the process (writes still go through). **Trap for tests:** a JSON file written
  after the store's first use is never read — write it before, or go through the store.
- **`SetReadOnly`** is the debug run's: reads only, from an existing `state.db` or else the old
  file in memory; never creates the database, never imports, a write fails.
- **There is no migration of a table's shape**: every table has the same three columns, and a
  store's record format changes the way it always did, in its JSON. `schema_version` is for the
  database's own tables.
- `browser/gathered.json` is imported into the **data folder's** database (`InDatabaseOf`), not a
  second one in `browser/`; `sweeps/` and `nyaa-files/` are folder imports (`ForFolder`), one row per
  file, into the database of their parent.

### Small packages

- **`backup/`** — the backups ([decisions/261-backups-are-one-zip-of-configjson-authjson-and.md](decisions/261-backups-are-one-zip-of-configjson-authjson-and.md)). `Create` zips the two files and a
  `state.DB.SnapshotTo` copy; `RunScheduled` makes one only when `Due` (interval passed **and** the
  `Fingerprint` changed, so most half-hours write nothing); `BeforeUpgrade` once per version, before
  the first `LoadConfigs`. `RestoreConfig` is safe while running; `RestoreOffline` is the CLI's,
  under the data folder's lock. Nothing is deleted: `SetAside` renames. **Startup order in
  `cmd/daemon/main.go` matters:** the login and the backup manager come before `config.json`, the
  upgrade backup before `LoadConfigs`, and an `UnreadableConfigError` (or a config.json missing
  next to state.db, `missingConfigWithRecords`) runs `runRecovery`, which serves `RecoveryRoutes`
  on the app's port and returns when the user chose; the upgrade backup then runs if it couldn't
  before, and a fresh start leaves the loop stopped

- **`auth/`** — the login's state (`Store`) and the sign-in throttle (`Limiter`), see `auth.json`
  above. Sessions are signed with `session_secret` and stored nowhere: `SetPassword` makes a new
  secret, which is what signs everyone out. The setup code and the tray's internal token live in
  memory only, made at each start ([decisions/234](decisions/234-the-app-has-one-login-account-in-authjson-signed.md))

- **`datadir/`** — `Path()`: the data dir, created if missing. Not cached: it's a stat and a
  `MkdirAll`, and callers run once at boot. **`Path` moves, `Find` only looks:** when
  `.nyaanchiver` is missing and `.autoAnimeDownloader` (the name before the rename) exists, `Path`
  renames the old one first, and a failed move is an error, not an empty new folder. Only the
  daemon calls `Path`. The CLI calls `Find` and `In`, which return the old folder while it is the
  only one, because an older daemon may still be using it
  ([decisions/227](decisions/227-the-rename-to-nyaanchiver-moves-the-old-data.md))
- **`env/`** — `Get(name)` reads `NYAANCHIVER_<name>`, then `AAD_<name>`; `Names(name)` gives both
  for urfave/cli's `EnvVars`. Every variable of the app's own goes through it: the CLI's and the
  live tests'. `ENVIRONMENT`, `PORT`, `LOG_CONSOLE_LEVEL` and the entrypoint's never had the prefix
- **`logger/`** — zerolog, console + rotating `daemon.log`. `InitDebug` sends the trace to another
  file, so that `--debug-anime` never touches `~/.nyaanchiver`. The level that counts is
  zerolog's **global** level (`Configure`, from `log_level` on every config read); the logger itself
  is at trace, so `Logger.GetLevel()` says nothing. daemon.log is written through a `swapWriter`
  that a new rotation replaces. Trace ids: `check_id` on every line while a check runs (a
  process-wide atomic, so lines of the sweep, the search queue and API requests logged during a
  check carry it too), `search_id` on a variant search's lines, `request_id` on each API request's
  line and in `X-Request-Id` ([decisions/222](decisions/222-the-log-level-is-a-config-field-applied-while-the.md))
- **`version/`** — `Version`, `"dev"` by default, overridden by ldflags
- **`cli/`** — daemon lifecycle control for the CLI binary (`cmd/cli` is the only importer). Two
  paths, in this order: a systemd **user** unit and, if it isn't installed, a PID file. **There is no
  Windows Service Manager integration** — it existed, calling `sc`/`net`, but nothing in the repo
  installs that service (`development.md` says a Windows service isn't supported) and
  `package-windows` doesn't even ship the CLI binary, so all three paths were unreachable in every
  published artifact. On Windows the PID file applies
- **`tray/`** — build-tagged: the real implementation needs CGO, so `tray_stub.go` keeps the
  CGO-less build compiling (CI enforces it in `build.yml`). On Linux the daemon only starts the
  tray with a non-empty `DISPLAY`. "Report a problem" opens `#/report` in the browser
- **`frontend/embed.go`** — `//go:embed dist/*`. `dist/` has to exist **before** `go build`, which
  is why the frontend always builds first

### `src/internal/frontend/src/` — Svelte 5

**Every page's title and actions are `components/shell/PageHeader.svelte`,** pinned to the top
of the pane: Save, Check now and the page's buttons sit there, never at the bottom. It must be a
direct child of the page's own container, or it scrolls away with its wrapper
([decisions/235](decisions/235-a-pages-actions-live-in-a-header-pinned-to-the-top.md)). Leaving a
page with unsaved changes opens `UnsavedChangesDialog.svelte` (Save / Exit anyway), mounted in
`App.svelte` ([decisions/129](decisions/129-unsaved-changes-means-different-from-what-was.md)).

**The login gate is `App.svelte`.** The shell (`AppShell`), the router and the WebSocket mount only
once `stores/auth.ts` says the daemon authorized this browser; before that it shows
`components/auth/Setup.svelte` (no account) or `SignIn.svelte`. A 401 `AUTH_REQUIRED` from
`apiRequest` is not an error: it fires `AUTH_REQUIRED_EVENT`, skips the toast and the backend-health
count, and the gate asks `/auth/status` again. The sign-in calls (`lib/api/auth.ts`) don't go
through `apiRequest` ([decisions/234](decisions/234-the-app-has-one-login-account-in-authjson-signed.md)).

There is no component library: daisyUI was removed (decisions/091). Button, modal, checkbox,
chip and the like live in `components/ui/`; color comes from `lib/design/tokens.css`, which is the
single source of truth and switches themes through its own `[data-theme]`.

**Routes** (hash router, svelte-spa-router 5): screens read the route through the `location` and
`querystring` stores of `lib/stores/route.svelte.ts`, not the router's rune state, and import
`push`/`pop`/`replace` from `svelte-spa-router` itself
([decisions/220](decisions/220-the-route-reaches-the-screens-as-stores-read.md)).
`Status.svelte` (`#/`), `AddAnime.svelte` (`#/add`), `TorrentPicker.svelte`
(`#/add/:id/torrents` and `#/status/:id/torrents` — longer paths are registered first in
`App.svelte` or svelte-spa-router would let `/status/:id` swallow the picker), `Downloads.svelte`
(`#/downloads`), `AnimeDetail.svelte` (`#/status/:id`), `Config.svelte` (`#/config`),
`Priorities.svelte` (`#/priorities`), `Logs.svelte` (`#/logs`: a page around
`components/LogViewer.svelte`, which Configuration → Logs shows too, outside its form,
[decisions/273](decisions/273-configurations-log-viewer-sits-outside-the.md)), `Notifications.svelte`
(`#/notifications`), `Report.svelte` (`#/report`), `Browser.svelte` (`#/browser`) and
`Gathered.svelte` (`#/gathered`) — the in-app browser: the first frames KasmVNC's client from
`/browser/vnc/` (`lib/domain/browserFrame.ts`, with the WebSocket `path` it needs) and lists the
gathered releases beside it; both follow `browser_status`/`browser_gathered` through
`onWsMessage` (`lib/websocket/shared.ts`). "Send…" (`components/SendToAnimeDialog.svelte`) searches
AniList and pushes the **picker** with `?gathered=<id>`: the add picker for an anime with no
`block_reason`, the replace picker otherwise (`lib/domain/gathered.ts`); the picker puts that
release first ("From the browser", its Nyaa twin dropped from the search, its Nyaa category kept for
the add, decisions/181), shows no Nyaa detail for
a release from another site, and marks it sent after the download. Config, Priorities and Notifications
ask before leaving with unsaved changes (`stores/unsavedChanges.ts`, installed in `App.svelte`
before `<Router>`); a new page with a Save button joins by calling `setUnsaved` against a
`snapshot` baseline ([decisions/129](decisions/129-unsaved-changes-means-different-from-what-was.md)). The picker cache (`stores/pickerCache.ts`) is
**in-memory**: Add fills it before navigating so the first paint is free; a reload of the picker
URL fetches; confirm clears it. Add's first search (`getTorrentCandidates` with no `q`) decides
the route: empty `items` POSTs today's add and stays (same toasts, no picker); a non-empty list
or `NYAA_UNAVAILABLE` pushes `#/add/:id/torrents` without POSTing; any other GET error toasts and
stays
([decisions/108](decisions/108-empty-first-search-skips-the-picker-custom-q-drops.md)).
AnimeDetail's header "Replace torrent" pushes `#/status/:id/torrents` — there is **no**
whole-title magnet modal; the per-episode magnet modal stays. The description pane is on-demand
(`GET …/torrent-candidates/{nyaaId}`), never bundled into the list. There is **no** page-level
sticky footer: **Download this** lives in the list-card footer and **Download magnet** in the
magnet strip below the grid; a paste does not override the list button
([decisions/114](decisions/114-two-picker-confirms-a-paste-does-not-override.md)).
A reload of the picker URL reads identity from `media` on the candidates payload — Add has not
written a tracked anime yet, so `GET /animes/{id}` cannot be the source.

**The Books section** (the books spec, section 10) has its own routes, registered before
`/books/:id` so it can't swallow them: `Books.svelte` (`#/books`), `AddBook.svelte` (`#/books/add`),
`BooksDaily.svelte` (`#/books/daily`, the daily scan's last verdicts), `BooksPastScan.svelte`
(`#/books/past`, the past scan: its form, Start/Stop in the header, polled every 2 s while it
runs), `BookReleases.svelte`
(`#/books/:id/releases`: a release's files, ticked or not, sent as `skip_files`) and
`BookDetail.svelte` (`#/books/:id`). Which section's pages the rail, the tab bar and the More menu
list is `stores/section.ts` (`sectionNavItems` in `lib/navItems.ts`): a per-browser choice made in
`components/shell/SectionSwitcher.svelte`, at the top right of `AppShell`, and set by the route
itself (`sectionOfPath`), so a link to `#/books/12` shows the Books navigation. Downloads, Settings
and the More menu's own pages belong to neither section and keep the one chosen; the first two
show that section's content
([decisions/295](decisions/295-books-folders-are-set-apart-from-anime-each-taking.md)):
`Downloads.svelte` lists its torrents (`sectionTorrents`, by the row's `kind`), and `Config.svelte`
its groups and the shared ones (`GROUP_SECTIONS`; `goToGroup` moves to the other section for one of
its groups, as a save's missing field does). The books settings are Configuration → Books
(`?group=books`), the books folders included, edited there apart from the anime ones in Library
though `config.json` keeps both in `download_roots`; `book_formats` has no field there, only
`config set`.

**Negative facts that save a search:**

- **Status and the anime list are one screen.** There is no separate "Library" route
- **There is no `Layout.svelte`** — it was deleted; the shell is `AppShell.svelte`. It wrote the six
  navigation links twice, a desktop block and a mobile one
- **There is no health-check endpoint.** `stores/backendHealth.ts` derives backend health inside
  `apiRequest`, from the responses the app already makes
- **There is one toast store**, `stores/toast.ts`. A second one (`toasts.ts`) used to receive the
  client's automatic error toasts and nothing rendered it — every one of them was silently lost
- `AnimeDetail` has no `#` column: it repeated, in another font, the number the episode title
  already carries
- **No screen opens its own WebSocket.** There is one connection for the app,
  `lib/websocket/shared.ts`, opened by `AppShell` on mount: the connection dot (NavRail/MoreMenu)
  is on every screen, so the socket has to outlive any one of them. Screens subscribe with
  `onDaemonStatus` and call `ensureWsConnected()` on mount, which starts over at once when the
  client reports `disconnected`; the client itself never stops retrying, waiting up to 30 s
  between tries ([decisions/258](decisions/258-the-websocket-never-stops-reconnecting-the-wait.md)). When each screen owned a socket and closed it in `onDestroy`, leaving
  Status turned the dot red and landing on `#/config` showed it red with the daemon fine.
  `wsConnectionState` starts at `'connecting'`, not `'disconnected'`, for the same reason

**Structure:** `components/shell/` (AppShell, NavRail, NavTabBar, MoreMenu, SystemBanner),
`components/ui/` (primitives), `lib/domain/` (pure logic, no Svelte import, covered by vitest),
`lib/stores/`, `lib/utils/`, `lib/api/client.ts` (typed wrappers per endpoint),
`lib/websocket/` (`client.ts`, the socket; `shared.ts`, the one app-wide connection) and `lib/report.ts` (links to the report screen and to GitHub; `REPO_URL`
lives only there).

**UI layer rules:**

- **No `ui/` component contains a hex literal** — they all consume the semantic Tailwind names
  backed by `lib/design/tokens.css`, which `src/app.css` maps to Tailwind in its `@theme` block
- **`space-y-*` follows Tailwind 3's rule, not Tailwind 4's** (a margin-top on all but the first
  child), restored by the `@utility space-y-*` block in `src/app.css`: about 20 containers have an
  inline child, which Tailwind 4's margin-bottom would move ([decisions/219](decisions/219-the-tailwind-4-build-keeps-tailwind-3s-look-space.md))
- `lib/navItems.ts` is the **single source** of the navigation list, read by `NavRail`/`NavTabBar`/`MoreMenu`
- `AppShell` picks `NavRail` vs `NavTabBar` by `matchMedia` in JS, **not** by `hidden md:flex` — the
  CSS version would keep both mounted, duplicating ids
- `torrentStatus.ts` has to be kept in sync by hand with the slugs in
  `src/internal/torrents/status.go` and `qbitStatusSlug()` in `torrents/qbittorrent.go`
- **A banner is degraded state; a toast is a failed action.** `lib/domain/systemBanner.ts` picks ONE
  banner by precedence (backend unreachable → backend 5xx → AniList down → rate limit), never stacks
  them (decisions/066). Client errors become a `toast.error` unless the caller passes `silent`.
  A reportable banner's "Report" link opens `#/report` too, pre-filled with the banner's kind and
  detail — not a bare GitHub link.
  An **unexpected** failure (5xx, network, unreadable response — not a 4xx, not an abort) gets a
  10 s toast with a Report link to `#/report` pre-filled with the error. `toast.ts` skips a toast
  identical to one already on screen, because most pages also toast the same `err.message` in
  their catch — the client's one, with the link, wins
- **Crash → report screen.** `SystemBanner` polls `/status` every 30 s; a new `pending_crash_at`
  opens `#/report?crash=1` on a fresh page load and only toasts in a tab that was already open (a
  route change could throw away an unsaved form). The last crash reacted to is remembered in
  `localStorage` (`aad.lastPendingCrash`)
- **Every `localStorage` touch is caught.** Firefox with site storage blocked throws on a read, and
  a store that read it at module load blanked the whole app: stores go through
  `lib/utils/browserStorage.ts` and keep the value in memory when storage refuses
  ([decisions/260](decisions/260-a-store-reads-and-writes-localstorage-only-through.md))
- Progress comes from **one** `Stats()` per torrent, pulled only while a screen is open
  (decisions/030) — `speedHistory` and `stallTracker` don't poll on their own: the owning screen pushes them
