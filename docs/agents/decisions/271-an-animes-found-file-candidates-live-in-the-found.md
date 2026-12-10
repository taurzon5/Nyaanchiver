# 271. An anime's found-file candidates live in the found_candidates table, written only when the list changes

**Location:** `internal/daemon/found.go` — `foundCandidates` (`dirty`, `add`, `walk`, `noteMatch`,
`persist`; `tried`, `unreadable` and `asked` since
[#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)), `newFoundCandidates`,
`candidatesOf`, `loadFoundCandidates`, the `persist` calls in `foundStep`, the
`DeleteCandidates` in `RetryFound`; `internal/files/found.go` — `FoundCandidates`,
`FoundCandidatesFileName`, `FoundStore.Candidates`, `PutCandidates`, `DeleteCandidates`;
`cmd/daemon/backups.go` — `found_candidates` in `volatileTables`. Tests:
`TestFoundCandidates_ARestartDoesNotSearchAgain`, `TestFoundCandidates_WrittenOnlyWhenTheListChanges`,
`TestFoundCandidates_AStaleSetIsDroppedAtLoad`, `TestRetryFound_DropsTheStoredCandidates`.

**What it looks like:**
- a store for a file that never existed (`found_candidates.json`): the table imports nothing;
- the candidates are stored, but which of them were read (`tried`) is not, so after a restart the
  worker reads `.torrent` files it read before;
- a new, empty set isn't written, and a stale row sits in the table until the next start;
- the found_files table lives in `FoundStore`, and so does this one, though it is a cache.

**Why it's right:** the user asked on 2026-12-07 that a restart stop costing an extra Nyaa search:
an anime's online search is one slot of the search queue's budget
([#191](191-the-search-queue-runs-the-online-searches-on-its.md)), and with the candidates only in
memory a restart within the 12 hours spent another one.

- **The same freshness as in memory.** A set answers for `foundSearchFresh` (12 h) from when it
  was started (`SearchedAt`, kept). Older, it is dropped at the first use after a start, its row
  too, as it would have been replaced in memory.
- **Written only when the list changes** ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)).
  One row per anime (`Put`), written when a candidate is added or the online search's walk changes
  (a category walked, a file matched, [#279](279-the-found-files-category-walk-goes-on-while-a.md)),
  and only then (`dirty`). A new set holds nothing worth a write; a stale row is overwritten once
  the new set finds something, else dropped at the next start. Writing `tried` would rewrite the
  row on every step of matching; reading again costs nothing on Nyaa, since every `.torrent` file
  read is kept in `nyaa-files/` ([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)). Only
  one that failed to download (a 404, an error) is asked for again: the price is a request, never
  a search.
- **One row per change, not `Table.Save`.** `Put` and `Delete` touch only the anime's row, like
  the placements ([#246](246-the-placements-table-is-written-one-row-per-change.md)): no unchanged
  row is rewritten, and a table that couldn't be read at the start is never wiped by a whole-map
  save.
- **Retry drops the row.** Retry asks for a new search; the stored set would otherwise come back at
  the next start instead of it. A set Retry dropped while the worker held it is not written back:
  `persist` checks that it is still the current one and writes under `foundSearches`, and Retry
  drops it from memory and from the table under the same lock.
- **A cache, so not a backup trigger.** The table changes without the user doing anything, so it is
  one of `volatileTables` ([#261](261-backups-are-one-zip-of-configjson-authjson-and.md)): a found
  search would otherwise count as a change for the daily backup.
- **In `FoundStore`.** It opens beside `found_files` in the same database, so `main.go`'s wiring
  (`SetFoundStore`) didn't change, and a test's temp store gets its own candidates.

**Don't "fix" by:**
- writing the row on every step (with `tried`, or a "last read" time): the diff-save would write it
  each time;
- writing a set that didn't change, or the new empty set;
- reading a stored set older than 12 hours, or keeping its row;
- leaving the row behind on Retry;
- taking `found_candidates` out of `volatileTables`.

**Amendment (2026-12-09, see [#278](278-the-found-files-online-search-keeps-the-singles-of.md)):**
the online search's set now holds the singles of the episodes its waiting files' names gave. A file
of another episode that joins while the set is fresh is matched against it as it is; once the set's
category walk is over ([#279](279-the-found-files-category-walk-goes-on-while-a.md)) it shows as
unmatched, its own singles never asked for, until Retry or a new scan of its folder once the set is
older than 12 hours.

**Amendment (2026-12-09, see [#279](279-the-found-files-category-walk-goes-on-while-a.md)):** the
row also holds the online search's walk: the categories it searched (`walked`), whether a torrent it
brought matched a file (`matched`), and on each candidate whether the online search brought it
(`online`). They replace the set's `online` flag (a set the search filled is one with a category
walked) and are written when they change, like the list. A row from before has no `walked`: its
walk starts again at the first category once.

**Amendment (2026-12-09, see [#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)):**
which candidates were read is now kept per file (`tried`, by the file's id), with the candidates
whose `.torrent` file couldn't be had (`unreadable`); both still in memory only, for the reason
above. The #278 amendment's late file is no longer unmatched as it is: it is read against every
candidate, from the kept files, and a walked category that didn't ask for its episode is searched
again for it. The row also holds, per category walked, the episodes its searches asked for
(`asked`), written when it changes; a row from before has none, so its walked categories are
searched again once for the files waiting then.
