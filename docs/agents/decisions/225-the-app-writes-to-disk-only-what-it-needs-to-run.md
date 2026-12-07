# 225. The app writes to disk only what it needs to run: the console gets warnings only, and nothing is written that didn't change

**Location:**
- `internal/logger/logger.go` — `Init`; `internal/logger/settings.go` — `minLevelWriter`,
  `consoleLevel` (`LOG_CONSOLE_LEVEL`).
- `internal/anilist/persist.go` — `flushCache`, `contentSum`, `persistRefresh`.
- `internal/files/probe.go` — `CheckWritable`, `CheckIncompleteFolder`, `probeNowAndThen`,
  `reprobeEvery`; `canwrite_unix.go` / `canwrite_windows.go` — `CanWriteDir`.
- `internal/browser/profile.go` — the cache and session prefs in `userJSBase`.

Tests: `TestConsoleGetsWarningsOnlyInProduction`, `TestInit_ConsoleGetsWarningsDaemonLogGetsAll`,
`TestUnchangedSnapshotIsNotWrittenAgain`, `TestCheckWritable_ProbesNowAndThen`.

**What it looks like:**
- In production, `journalctl -u nyaanchiver` and `docker logs` show only warnings and
  errors, while `daemon.log` has every line at `log_level`.
- An AniList fetch that brought the same data doesn't save the cache.
- A check doesn't write its probe file into the library each time.
- The in-app browser's Firefox keeps no disk cache.

**Why it's right:** the user asked on 2026-12-03 that the app write nothing to disk beyond what it
needs to run, downloads aside. It runs on SSDs in LXC containers and on a Proxmox host, around the
clock.

**Measured** on the test instance (2026-12-03, 5 anime, nothing downloading):
- Idle, it wrote nothing for 9½ minutes.
- A check wrote 57 KB: 1.5 KB of `daemon.log`, and 45 KB because the AniList cache's single row
  was rewritten whole with the same content and a new `SavedAt`.
- The probe file it created and removed in the library each check doesn't show in those bytes. It
  is still journal and metadata writes, and it wakes a sleeping hard disk.

**The log.**

- **The console was a second copy of the log.** Under systemd, stderr goes to the journal, which
  Debian keeps on disk. In Docker it goes to Docker's own log file. Every line was written twice.
- **`daemon.log` is the copy that is kept.** The Logs page, `logs`, `logs export` and the bug report
  all read it.
- **Warnings and errors stay on the console**, so a daemon that fails at start, before anything
  opens the web UI, still says why in `journalctl` or `docker logs`.
- **A dev run** keeps everything on the console. `LOG_CONSOLE_LEVEL` (debug, info, warn, error)
  brings lines back for whoever wants them in the journal.
- **With no `daemon.log`** (no data folder), the console gets every line: it is then the only copy.

**The AniList cache.** `flushCache` hashes the snapshot (`contentSum`) without what changes on
every fetch while the data doesn't:
- its `SavedAt`;
- every `timeUntilAiring`, a countdown relative to the fetch
  ([#92](092-the-on-disk-anilist-cache-restores-with-ttl-zero.md)), which is new on every fetch of an
  airing anime;
- every `airingAt`, which the app works out from that countdown and which drifts by a second.

When the hash matches what is on disk and that was written less than `persistRefresh` (24 h) ago,
it writes nothing. It still moves the in-memory date the web UI shows for served-from-cache data
("cache from …"), since the data on disk is the data as of now. Only a restart reads back the
older `SavedAt`, at most a day old. A rescheduled episode alone doesn't count as a change: the
daily rewrite brings it to disk, and the snapshot only serves while AniList is down.

**The write probe** of [#26](026-the-hardlink-probe-runs-on-every-verification-pass.md): a real
write the first time a check meets a folder after a start and once a day; `access(2)` in between.
The limit, accepted: a network share whose server turned it read-only while its permissions still
say writable (SMB) passes the checks in between for up to a day. On Windows, where the system only
says "it exists", every check probes for real, as before.

**Firefox** (the in-app browser, only while it runs): `browser.cache.disk.enable` false (the memory
cache stays), and `browser.sessionstore.interval` 5 minutes instead of 15 seconds. A crash loses
at most 5 minutes of tabs. Safe Browsing's lists are left alone: turning them off would trade
protection for a few MB a day.

**What is left, needed to run:**
- `daemon.log` at the chosen level;
- `state.db` rows that changed (the diff-save of
  [#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md) writes nothing for an unchanged
  row);
- the daily sweep;
- Shoko's state on its refresh and on its events;
- the probe file once a day;
- `daemon.pid` and `crash.log` once per start; `download_root.id` and the library's `.aad_root`
  only when the id changes, through a temp file
  ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md));
- a backup zip per `backup_interval_hours` only when the settings, the login or the records
  changed (caches don't count), one per new version, and `backup-location` only when the backup
  folder changes ([#261](261-backups-are-one-zip-of-configjson-authjson-and.md)).

**Don't "fix" by:**

- **Sending every line to stderr again** "so journalctl shows everything". Use
  `LOG_CONSOLE_LEVEL=info` in the service instead.
- **Dropping the console entirely.** A start failure would leave no trace outside `daemon.log`.
- **Putting a "last checked" time into a stored record** that changes on every check. The
  diff-save then rewrites it each time. Keep such times in memory.
- **Writing the AniList cache on every fetch** "to keep its date fresh".
- **Probing the library for real on every check.**
- **Replacing `zerolog.MultiLevelWriter` with `io.MultiWriter`** in `logger.Init`, as a cleanup. The
  console's filter lives in `WriteLevel`, which `io.MultiWriter` never calls: every line would
  reach the journal again. `TestInit_ConsoleGetsWarningsDaemonLogGetsAll` catches it.
- **Hashing the AniList snapshot with its countdowns.** Every check with an airing anime would
  write it again.
