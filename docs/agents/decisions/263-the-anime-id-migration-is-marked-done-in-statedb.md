# 263. The anime-id migration is marked done in state.db, in the same transaction as the records it moved, and config.json's field is only a copy

**Location:**
- `internal/state/table.go` — `SaveTogether`, `TableRows` (`Save` is `SaveTogether` of one
  table).
- `internal/files/filemanager.go` — the `anime_ids` table (`animeIDsFileName`, `animeIDMark`),
  `saveMarkedLocked`, `RekeyAnimeIDs` (moves the records, copies the settings and marks, also with
  nothing to move), `AnimeIDsAreMediaIDs`.
- `internal/daemon/migration.go` — `MigrateAnimeIDsToMedia` (reads the mark first), `keepConfigMark`.

Tests: `TestSaveTogetherIsOneTransaction` (`state`), `TestRekeyAnimeIDsMarksTheMediaIDs`
(`files`), `TestMigrateAnimeIDsToMedia_ConfigSaveFailureLeavesTheMoveMarked`,
`TestMigrateAnimeIDsToMedia_FreshConfigDoesNotMigrateAgain` (`daemon/migration_test.go`).

Refines [#43](043-an-animes-identity-is-mediaid-status-is-a-per.md)'s migration and
[#16](016-anime-id-is-the-anilist-media-id-it-was-the.md).

**What it looks like:** a one-row table, `anime_ids`, holding `{"media_ids": true}`, next to a
config field (`anime_ids_are_media_ids`) that says the same thing. The migration ignores the config
field when the table is marked, and sets the field again when it was lost. `RekeyAnimeIDs` with
nothing to move still saves.

**Why it's right:** found in the review of 2026-12-07. The migration moved the records in state.db
and then marked itself done in config.json: two files, two writes. Running it twice is the damage:
the second run reads the media ids as list-entry ids, and AniList answers an entry query for any
id, a stranger's included, so every record moves to some other anime. The pass then re-downloads
the library under the right ids and deletes the moved records' files as off the lists. Two ways it
ran twice:
- **The config save failed after the move** (a full disk, a read-only file).
- **config.json lost the field while the records stayed:** the recovery page's "Start fresh"
  ([#261](261-backups-are-one-zip-of-configjson-authjson-and.md)) writes the defaults, where it is
  off; so does a config.json written by hand or by a script.

So the mark lives with the records, and the two are written in one SQLite transaction
(`SaveTogether`, which [#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)'s one
database per folder was for): the records never move without it, and nothing in config.json can
undo it.
- **One save:** resolve every entry, then move the records, copy the settings to the media ids and
  write the mark in one transaction (`RekeyAnimeIDs`), the commit point. The settings are in it
  too: copied before an unmarked failure, the retry would read the copied media-id keys as entries
  and write their settings (a blacklist, say) onto a stranger's anime. The config field comes last;
  a failure to save it is logged, not returned.
- **The config field is kept,** set again when it is off and the table is marked: a version from
  before the mark reads only the field.
- **An install the field marks and the table doesn't** was migrated by a version before the mark,
  whose migration left copies: it goes to the repair
  ([#264](264-the-faulty-anime-id-migrations-copies-are-dropped.md)), which marks the table when
  done.
- **A new install** marks the table on its first migration, with nothing to move.

**Not covered:** a config.json broken on the very first start of this version, before the table was
ever marked, and then started fresh: the field is off and the table empty, so the migration runs
on media ids. The window lasts until this version's migration (or repair, which waits on AniList
when there are copies to prove) first succeeds; afterwards the table holds.

**Don't "fix" by:**
- Marking done in config.json alone, or before the records move: see the two cases above, and a
  mark written first would leave entry ids no run converts.
- Deriving "already migrated" from the records (the size of the ids, the user's lists): entry ids
  and media ids overlap, and the lists are empty after a fresh start.
- Saving the records and the mark in two transactions: the failure between them is the bug.
- Dropping the config field: an older version started on this data folder would migrate again.

**Amendment (see [#261](261-backups-are-one-zip-of-configjson-authjson-and.md)):** the recovery page's Start fresh, with records next to it, writes
`anime_ids_are_media_ids: true`, which closes the gap of a fresh start on this version's very first
run: the migration then only runs its repair. The cost, accepted: an install from before the
migration whose config.json broke would skip the move from entry ids; its backup can be restored.
