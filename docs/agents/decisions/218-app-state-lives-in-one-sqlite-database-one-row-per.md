# 218. App state lives in one SQLite database, one row per record, imported once from the JSON files

**Location:** `internal/state/` — `Open` (one `*DB` per data folder, shared), `Table` (`ForFile`,
`ForFolder`, `Rows`, `Save`, `Put`, `Delete`), `importOnce` / `commitImport` (the import and its
mark in the `imports` table), `SetReadOnly` (the debug run); every store's constructor
(`files.NewReleaseStore` and its siblings, `files.NewManager`, `torrents.newPlacementStore`,
`daemon.NewJobQueue`, `shoko.NewStore`, `notifications.OpenState`, `browser.NewStore`,
`nyaa.SetFileListCacheDir`). Tests: `internal/state/state_test.go`
(`TestSaveWritesOnlyWhatChanged`, `TestSaveIsOneTransaction`, `TestImportRunsOnceAndKeepsTheFile`,
`TestCorruptFileIsLeftInPlaceAndNotMarked`, `TestReadOnlyNeverWrites`),
`TestStateImport_EndToEndFromJSONFiles` (`src/tests/unit/state_import_test.go`).

**What it looks like:** every store still takes the path of a JSON file (`releases.json`,
`placements.json`, `downloaded_episodes`…) that no longer exists after the first start, and still
loads its whole map and saves its whole map, the way it did with the file. Under that, `Save` diffs
the map against the table. The data folder holds `state.db` next to a set of `<name>.migrated`
files nothing reads. `config.json` is still a file.

**Why it's right:** the user decided it on 2026-12-02. A JSON file per store was rewritten whole on
every change (a few MB for the episodes, releases and placements of a large library), through a temp
file and a rename to survive a power drop ([#42](042-every-persisted-filemanager-state-writes-with.md)),
and two stores could never change together. One SQLite database per data folder gives each save
one transaction that writes only the records that changed.

- **One database, one connection.** `state.db` in the data folder, opened once per folder and
  shared by every store of the process (`Open` keeps a map, so each test's `t.TempDir()` gets its
  own). WAL, `busy_timeout` 5000, `foreign_keys`, `synchronous=NORMAL`. One connection: the
  stores' transactions run one after the other in the process and never fail with
  `SQLITE_BUSY`; another process (the CLI's report) waits on `busy_timeout`. Under `go test` no
  connection is kept idle, or Windows can't remove the test's temp folder.
- **One row per record, the record's JSON as the body.** Every table is
  `key TEXT PRIMARY KEY, pos INTEGER, body TEXT`. A map store keys by its map key (info hash, media
  id), a list store by the record's id (else its index) and keeps the order in `pos`; a store that
  was one object (`reviews.json`, `search_queue.json`, `op_ed.json`, `shoko.json`,
  `notification_state`, `anilist_cache`) is one row under the key `""`. The records keep their JSON
  so a store's types and logic didn't change: only `loadLocked`/`saveLocked` did. `pos` has gaps:
  removing or appending a record moves no other row.
- **Save writes the diff.** In one transaction: upsert the rows whose JSON (or place) changed,
  delete the rows no longer in the map. A repeated key gets `#2`, so no record is lost.
- **The import runs once, by itself.** The first time a table is used, the store's old file is read
  and parsed with the store's own types, written in one transaction together with a mark in the
  `imports` table, and renamed `<name>.migrated` only after the commit. The mark is what stops a
  second import, also when the table is emptied later or an older version writes the JSON again. A
  missing file marks the table too (a new install). A file that can't be read or parsed is logged
  and left in place, the table is not marked, and reading the table fails the way reading that file
  failed (the stores that started empty on a corrupt file still do); the next start tries again. In
  a folder store (`sweeps/`, `nyaa-files/`) a damaged file is skipped and left: those stores skipped
  it already.
- **The debug run never writes.** `--debug-anime` reads the real data folder, maybe beside an
  installed daemon of another version. Importing there would move the JSON files out from under that
  daemon, so it calls `SetReadOnly`: an imported table is read from `state.db`, one that isn't from
  its JSON file in memory, nothing is created or renamed, and a write fails. **Amendment (see
  #254):** the promise covers `config.json` too: a `FileManager` made in that run never writes it,
  neither the defaults of a missing file nor a `LoadConfigs` migration, which stays in memory.
- **Older entries' file names.** An entry written before this one that names `<name>.json` or a
  `<name>` file (`queues.json`, `lists.json`, `downloaded_episodes`…) now means the `<name>` table,
  and `<name>.migrated` its backup; the reasoning about what is kept apart (out of `config.json`,
  beside the episode records) still holds.
- **What stays a file.** `config.json` (the user reads and edits it, `config set` writes it), the
  in-app browser's Firefox profile, certificates and secrets, the kept `.torrent` files in
  `nyaa-files/`, the logs, the crash files, the root markers (`download_root.id`, `.aad_root`), the
  debug run's output and rain's `session.db.retired`.
- **Downgrade.** Once a data folder is migrated, an older version started on it finds no JSON file
  and starts empty: its state is in `state.db`, which it doesn't know. Going back means renaming the
  `.migrated` files back by hand, and loses what changed since. What an older version writes in JSON
  after the migration is not imported again. **Amendment (see #227):** since the rename to
  Nyaanchiver the folder itself is `.nyaanchiver`, so a version from before the rename doesn't find
  it at all and starts on an empty `.autoAnimeDownloader`: going back also means moving the folder
  back by hand. The debug run's read-only promise now covers the folder too (`datadir.SetReadOnly`).

**Don't "fix" by:** a CGO SQLite driver (`mattn/go-sqlite3`): the builds are `CGO_ENABLED=0` for
Linux amd64/arm64, Windows and the Alpine image, and `modernc.org/sqlite` is pure Go; moving
`config.json` into the database (it is the one file meant for people, and `PUT /config` and
`config set` write it whole); rewriting the whole table on save, or deleting every row and
inserting them again (that is the old whole-file write, inside a transaction); one database per
store or per package (two stores could not change in one transaction, and every process would open
a dozen files); renaming the `.migrated` file before the commit, or deleting it (it is the only
backup of the import, and the way back for a downgrade); importing when the table is merely empty
(an emptied table would come back from an old file); letting the debug run import.

**Amendment (see [#246](246-the-placements-table-is-written-one-row-per-change.md)):** the
placements store writes the one row a change touched (`Put`/`Delete`), not its whole map: a store
that could not read its table starts empty, and a whole-map save from there deleted every row it
could not read, at every start while an old `placements.json` failed to import.

**Amendment (see [#271](271-an-animes-found-file-candidates-live-in-the-found.md)):** the
`found_candidates` table is a second store written one row per change (`Put`/`Delete`), like
placements.
