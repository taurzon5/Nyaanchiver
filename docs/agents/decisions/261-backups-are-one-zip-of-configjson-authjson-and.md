# 261. Backups are one zip of config.json, auth.json and state.db, made when something changed, and a broken config.json opens a recovery page instead of starting

**Location:**
- `internal/backup/backup.go` — `Manager`:
  - making a backup: `Create`, `RunScheduled`/`Due` (with the `Fingerprint`), `BeforeUpgrade`;
  - finding them: `List`, `Find`, `KnownFolders` with `backup-location`;
  - restoring: `RestoreConfig` (live), `RestoreOffline` (daemon stopped), `SetAside`.
- `internal/state/db.go` — `SnapshotTo` (`VACUUM INTO`).
- `internal/files/filemanager.go` — the `backup_*` fields with their defaults, `BackupSettings`, and
  `UnreadableConfigError` (the line and column for the recovery page).
- `cmd/daemon/main.go` — the order: the login and the backups before config.json, `BeforeUpgrade`
  before the first `LoadConfigs`, `runRecovery` on an `UnreadableConfigError`, and the loop left
  stopped after a fresh start. `cmd/daemon/backups.go` — `backupSettingsFromFile`,
  `runBackupSchedule` (every 30 minutes), `runRecovery`.
- `internal/api/endpoint_backups.go`:
  - `GET/POST /backups`, `GET /backups/{name}/download`, `POST /backups/{name}/restore-settings`;
  - `GET/POST /recovery`, and `RecoveryRoutes` (the whole app while config.json can't be read).
- `internal/api/endpoint_config.go` — `validateBackupSettings`; `keepBookSettings` keeps the backup
  fields a body leaves out.
- CLI: `cmd/cli/backup.go` — `backup list|create|download|restore-settings|restore`, and
  `recovery status|restore|fresh`.
- Web UI: `components/Recovery.svelte` (gated in `App.svelte`), `routes/Backups.svelte`, and the
  General group of `routes/Config.svelte`.

Tests:
- `internal/backup/backup_test.go`, `TestSnapshotTo` (`internal/state`);
- `TestBackups_*` and `TestRecovery_*` (`internal/api/endpoint_backups_test.go`);
- `TestBackupRestoreOffline` (`cmd/cli`);
- the web UI's `Recovery.test.ts` and `Backups.test.ts`.

Amends [#254](254-an-unreadable-configjson-stops-the-daemon-and-is.md).

**What it looks like:**
- **A daemon that, with its settings file broken, serves a web page and waits** instead of exiting.
- **A backup holds the login and the records too,** not only the settings.
- **Most half-hours, the scheduled backup writes nothing.**
- **Two restores,** one while running and one that refuses unless the daemon is stopped.
- **`backup-location`,** a one-line file in the data folder that only names a folder.

**Why it's right:**

The user asked on 2026-12-07, about #254's choice (stop on a broken config.json): "add backup
option to automatically backup configs and related for migration and easy restore and redundancy,
also warn about the broken config.json, giving user choice to restore, if there are any backups or
start fresh".

What a backup is:
- **One zip, three parts:** config.json (the settings), auth.json (the login) and state.db (every
  record, placement, queue, cache). "And related … for migration": moving the app to another
  machine needs all three. A restore picks the parts it puts back.
- **state.db is copied with `VACUUM INTO`:** a consistent copy taken while the daemon writes, WAL
  included. Copying the file would catch it mid-write.
- **The zip is 0600 in a 0700 folder,** since it holds the qBittorrent password and the login.

When one is made:
- **On a schedule:** every `backup_interval_hours` (default 24), only when the data folder changed
  since the newest backup ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)).
  The check is a fingerprint: the two small files' bytes and the records' sum
  (`state.DB.ContentHash`), which leaves out the tables that change on their own (`volatileTables`:
  the AniList cache rewritten daily by #225, Nyaa's sweeps and file lists, the found files'
  candidates, the search queue's counters, the job queue, the alerts' memory). With the database's mtime instead, that daily cache
  write made nearly every day a backup. The sum is read only once the interval has passed.
- **Before a new version's first run,** before `LoadConfigs` and the records' migrations run, even
  with scheduled backups off: one per version, and the migrations are what a backup is most often
  needed for. This version's backup is skipped once one exists; `dev` builds never make one.
- **Before every restore from the Backups page or the CLI,** as a safety backup. The recovery page
  makes none: the settings are the broken file, which it keeps as a copy, and nothing else
  changes.
- **By hand,** from the page or the CLI.
- **Retention:** `backup_keep` newest (default 10; 0 keeps all) per folder.
- **`backup_folder`** puts them on another disk, for redundancy ("redundancy"). Its path is also
  written to `backup-location` (only when it changes), so the recovery page finds the backups even
  though `config.json`, which names the folder, is the broken file.

How a restore works:
- **Settings only, while running:** every reader of the settings reads the file anew. A safety
  backup comes first, a copy of the current file is kept as `config.json.replaced-<time>`, and the
  new file replaces it in one rename. config.json is never missing for an instant: a reader in
  between would write a file of its own there, the defaults before
  [#262](262-a-configjson-that-vanishes-while-the-daemon-runs.md) and the settings it last read
  since, and could undo the restore.
- **The login and the records need the daemon stopped:** it holds `auth.json` in memory and
  state.db open. So that restore is the CLI's (`backup restore`), which takes the data folder's lock
  for the whole restore ([#255](255-one-daemon-per-data-folder-the-daemon-holds.md)), after asking
  `daemon.pid` too, for a daemon from before the lock. It closes the database after the safety
  backup, before setting it aside (Windows refuses to rename an open file). It also takes a zip
  from another machine. Each replaced file is set aside, the database with its WAL and
  shared-memory files, never deleted.

The recovery page ("warn … giving user choice"):
- **When it opens:** an empty or unparseable config.json no longer stops the daemon. It serves
  `RecoveryRoutes` on its port: the sign-in, `/recovery` and the web UI's files. Every other API
  route answers 503 `RECOVERY_REQUIRED`.
- **What it shows:** the file, the line and column, the error, and every backup holding a
  config.json. It offers **Restore this one** or **Start fresh**.
- **The broken file is kept** either way, as a copy, `config.json.broken-<time>`.
- **Then the daemon goes on starting** in the same process; the page waits for it and reloads.
- **Start fresh writes the defaults with no library, connects nothing and leaves the loop
  stopped.** The defaults name a library (`~/Animes`): connecting with it marks a library swap,
  and the next pass clears every record's library paths
  ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)). With `completed_anime_path` empty
  the app asks for the library as on a first run, and `ensureStartupSession` is skipped.
- **Behind the login** ([#234](234-the-app-has-one-login-account-in-authjson-signed.md)), so
  auth.json is opened before config.json. A broken auth.json still stops the daemon; the CLI's
  `backup restore --parts auth` brings it back.

The download sends the secrets: the zip holds config.json unmasked and auth.json (the password
hash, the API key, the session secret). That is the point of a backup, and the route is behind the
login like every other; it is the one exception to
[#143](143-the-qbittorrent-password-and-api-key-come-back.md)'s "not sending them out".

Config saves:
- **A body without the `backup_*` keys keeps the saved values** (a tab from before the setting would
  otherwise turn backups off).
- **An interval of 0 is the default:** a body decoded whole from an older struct sends 0.

**Don't "fix" by:**
- **Exiting on a broken config.json again, or starting on the defaults:** the first leaves a
  headless install with no way back but a shell; the second loses the settings and can clear the
  library paths.
- **Starting the loop, or connecting, after a fresh start, or giving it the default library:** see
  #34 above.
- **Renaming config.json away before writing the restored one:** see the restore above.
- **Fingerprinting the database by its mtime:** the daily cache write makes every day a backup.
- **Copying state.db with a file copy:** a backup taken mid-write is a corrupt database.
- **Backing up on every interval whether or not something changed:** a write a day for nothing,
  and ten identical backups pushing the useful ones out.
- **Restoring the login or the records while the daemon runs:** it would write over them from
  memory, or read a database swapped under its open connection.
- **Deleting a replaced or broken file instead of setting it aside.**
- **Leaving `backup-location` out:** with a custom folder, the recovery page would find no backups
  exactly when they're needed.

**Amendment (2026-12-07, a config.json deleted while the daemon was stopped):** no config.json
next to an existing state.db is not a first run: the defaults would put the library at `~/Animes`
and could clear every record's library paths. The daemon opens the recovery page with "missing"
(`missingConfigWithRecords`, `UnreadableConfigError.Missing`), the same two ways out. Start fresh
next to records also writes `anime_ids_are_media_ids: true`, so the migration from entry ids never
runs again on media ids ([#263](263-the-anime-id-migration-is-marked-done-in-statedb.md)). Pinned by `TestMissingConfigWithRecords`,
`TestRecovery_MissingConfig`, `TestRecovery_StartFreshKeepsTheMediaIDMarkWithRecords`.

**Amendment (see [#271](271-an-animes-found-file-candidates-live-in-the-found.md)):** the found
files' candidates (`found_candidates`) are a cache too, and among `volatileTables`.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** "connecting with it marks a library swap" now reads: connecting with a library folder
that isn't the one on record holds it (the check stops) until the user adopts it; nothing is
cleared on its own. The rule here (no connection with default paths) still holds.
