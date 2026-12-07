# 254. An unreadable config.json is never run on or written over: it opens the recovery page, and a save is flushed to the disk

**Location:**
- `internal/files/filemanager.go` — `LoadConfigs` (the empty and unparseable cases),
  `configParseError`, `writeAtomic`, `saveMigratedLocked`, `saveConfigsLocked`;
- `internal/files/filesystem.go` — `durableFS`, `OSFileSystem.WriteFileSynced`, `SyncDir`;
- `cmd/daemon/main.go` — the `LoadConfigs` right after `LegacyTorrentClient`, which opens the recovery page (decisions/261).

Tests: `TestUnreadableConfigIsRefusedAndKept`, `TestUnreadableConfigNamesTheLine`,
`TestReadOnlyRunNeverWritesConfig` (`files/config_test.go`).

**What it looks like:** the daemon refuses to start over a trailing comma, and `LoadConfigs` returns
an error where it used to log a warning and carry on with the defaults. Every caller of
`LoadConfigs` at run time then fails until the file is fixed. It looks less robust than
"recreate it and keep going".

**Why it's right:** the defaults written over an unreadable `config.json` lose everything the user
set: the qBittorrent password, the AniList accounts, the library path, the download folders, the
webhooks. Worse, the default library path (`~/Animes`) is a folder without the library's root
marker, so the next connection to qBittorrent reads it as a swapped library and clears every
record's library paths ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)). Found in the
review of 2026-12-07: a hand edit one comma off would cost the whole setup and the records, with
only a warning in the log to say why.

So the file is never written while it can't be read:
- **Unparseable** (a syntax error, or a value of the wrong type): the error names the file and the
  line and column the decoder stopped at, for an editor.
- **Empty or blank:** refused too. No version of the app writes an empty `config.json`; one is
  most likely a save cut short by a power loss, and the defaults would do the same damage.
- **At start**, `main` loads the config once before the stores, the migrations and the job queue, and
  a failure ends the process with that error. The console keeps errors
  ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)), so it is in `journalctl` and
  `docker logs`, and in `daemon.log`. A file broken while the daemon runs makes each reader fail
  (the pass, `GET /config`, a save) until it is fixed; nothing saves over it, since every save
  starts from a successful load.
- **A missing file** is still the first run: the defaults are written, as before. Only before the
  daemon has read or written one: a file gone while it runs is written back from the copy it last
  read ([#262](262-a-configjson-that-vanishes-while-the-daemon-runs.md)).

A save is flushed: `writeAtomic` syncs the temp file before the rename and the folder after it.
Without the first sync, a power loss after the rename can leave `config.json` empty on file
systems that write the data later than the rename (ext4 without `auto_da_alloc`, XFS, an SD
card). The folder sync's error is ignored: the file is in place, and Windows and some network file
systems can't flush a folder. Only `OSFileSystem` flushes; the tests' in-memory file systems
don't implement `durableFS`.

**The read-only run** (`--debug-anime`, `state.SetReadOnly`): a `FileManager` made in it has
`readOnly` set and never writes `config.json`. A missing file reads as the defaults (after a
first read, as the copy in memory, [#262](262-a-configjson-that-vanishes-while-the-daemon-runs.md)), a migration
stays in memory, and a save fails ([#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)).
`readOnly` is read from `state.ReadOnly()` when the manager is made, which in that run comes after
`SetReadOnly`.

**Don't "fix" by:**
- Recreating the file with the defaults on a parse error, or on an empty file: see above.
- Saving a backup and then the defaults: the defaults still run, and the library records are still
  cleared.
- Starting the API with a "config broken" banner instead of exiting: every part of the daemon reads
  the config, and each would need its own fallback to defaults, which is the damage this prevents.
- Treating the folder sync's error as a failed save: the rename already happened.

**Amendment (see [#261](261-backups-are-one-zip-of-configjson-authjson-and.md)):** an unreadable
config.json no longer stops the daemon: it opens the recovery page (`runRecovery`), where the user
restores a backup of the settings or starts fresh. What still holds: nothing runs on the defaults
in its place, and the file is never written over, it is set aside as `config.json.broken-<time>`.
The error is now `files.UnreadableConfigError`, which carries the line and column for the page.
