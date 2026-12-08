# 264. The faulty anime-id migration's copies are dropped once, only when AniList proves them, and never with a file

**Location:**
- `internal/daemon/migration.go` — `repairMigrationCopies`, `copiedRecordPairs`, and the branch
  of `MigrateAnimeIDsToMedia` that calls it.
- `internal/files/filemanager.go` — `DropMigrationCopies`, `SameRecordButAnimeID`.

Tests: `TestRepairMigrationCopies_DropsOnlyTheProvenEntryCopy`,
`TestRepairMigrationCopies_AniListFailureWritesNothing`,
`TestRepairMigrationCopies_NothingToRepairAsksNothing` (`daemon/migration_test.go`),
`TestDropMigrationCopiesDropsOnlyAlikeCopies` (`files`).

**What it looks like:** a repair that asks AniList again about ids the migration already
converted, keeps pairs of records that look like obvious duplicates, and stops the pass while
AniList fails, for a cleanup that deletes nothing on disk.

**Why it's right:** the migration of every version before 2026-12-07 upserted each record under its
media id instead of moving it ([#43](043-an-animes-identity-is-mediaid-status-is-a-per.md), the
review's P23). The entry-id record stayed beside the copy. A pass reads it as off the lists and,
with `delete_watched_episodes` on, deletes it with its library file, which is the copy's file too.
Installs where that hadn't happened yet (deletion off, keep forever, a failed account's veto) still
hold those records; turning deletion on would lose the files. The fix of the migration stopped new
copies, so the old ones are repaired once.

When it runs: on an install whose config.json says it migrated but whose state.db holds no mark
([#263](263-the-anime-id-migration-is-marked-done-in-statedb.md)), so once per install, from the
migration's two call sites (start and the top of the pass). The backup before a new version's first
run ([#261](261-backups-are-one-zip-of-configjson-authjson-and.md)) is taken before it, also on a
start through the recovery page, right after the user's choice (`upgradeBackup` in `main.go`).

What goes, and only that:
- **A pair of records of one episode and one torrent** (same episode number, same non-empty
  hash), **alike in every other field**, compared as saved (`SameRecordButAnimeID`): what the
  copy looked like. A pair that drifted since (one record updated alone) stays.
- **AniList says which id is the entry:** `GetMediaIDForEntry(a) == b`. The entry-id record goes,
  the media-id one stays. Alike alone doesn't say which of the two is the media id, and keeping
  the wrong one would make the pass re-download the episode and delete the files through the
  other.
- **The records only.** The record that stays has the same files and torrent, so nothing becomes
  unreferenced: the orphan sweep keeps the torrent's files, and no file is deleted.
- **`DropMigrationCopies` checks again under the file manager's lock,** in the same transaction
  as the mark: a record changed since the scan stays, and so does one with no torrent hash. A
  chain (an id that is an entry of one pair and the media id of another) stays whole.

What stays: a pair AniList can't prove (an entry deleted since, a private list), logged with its
ids under `unsure`. The mark is written anyway, so the repair doesn't ask AniList again every pass.

An AniList failure returns an error before anything is written: the migration fails, the pass
waits (as for the migration itself), and the next pass tries again. A pass in between could delete
a copy's files. Only an install with alike pairs asks AniList at all; one without is marked at once.

**Don't "fix" by:**
- Dropping every record whose id isn't in the lists, or every pair alike but unproven: two entries
  of one torrent (a multi-season pack) share the hash and episode numbers.
- Deleting the copy's files with it, or through `removeEpisodesAndLinks`: they are the kept
  record's files.
- Letting the pass run while AniList fails: it deletes through the copy.
- Repeating the repair every pass: once the mark is there, the copies are gone or unprovable.
