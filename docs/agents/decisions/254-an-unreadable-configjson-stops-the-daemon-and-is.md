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
- **A missing file** is the first run only with no records next to it: the defaults are written, as
  before. With a state.db there, the file was deleted while the daemon was stopped, and the
  recovery page opens ([#261](261-backups-are-one-zip-of-configjson-authjson-and.md)). A file that vanishes while the daemon runs is written back
  from memory (#262).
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

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** such a folder is no longer read as a swapped library on the next connection: it is held
(the check stops, nothing is cleared) until the user adopts it. Keeping the folder away from the
library still matters: an adoption by mistake would clear the records.
