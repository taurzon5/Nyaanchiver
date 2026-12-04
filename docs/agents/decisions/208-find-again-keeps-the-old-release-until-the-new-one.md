# 208. Find again keeps the old release until the new one is in the library

**Location:** `internal/daemon/findagain.go` — `FindAgainEpisodeNow`, `FindAgainAnimeNow`,
`applyFindAgain`, `completeReplacement`, `revertReplacement`, `replacedFiles`, `placedFilesOnDisk`,
`forgetInShoko`, `runOffQueue`; `internal/files/replacements.go` — `ReplacementStore`
(`replacements.json`), `PendingReplacement.OldFiles`, `ReplacedFile`, `FilesOf`;
`internal/shoko/client.go` — `FileLocationsEndingWith`, `ForgetFileLocation`; the hooks in `organizeTorrent` (`jobs.go`, right after the
records are written) and `HandleTorrentFailure` (`helpers.go`); `internal/api/endpoint_find_again.go`;
`cmd/cli/animes.go` — `animes find-again`. Tests: `TestFindAgainKeepsTheOldReleaseUntilTheNewOneIsInTheLibrary`,
`TestFindAgainLeavesTheBestReleaseAlone`, `TestFindAgainNewReleaseFailingRestoresTheOld`,
`TestFindAgainKeepsAPackOtherEpisodesStillUse`, `TestFindAgainReleasedOldReleaseWaitsAndThenGoes`,
`TestFindAgainDeletesAReleaseHandedToShokoAndDropsItsShokoRecords`,
`TestFindAgainNeverTouchesAKeptPlacement`, `TestFindAgainTwiceCarriesTheOriginalReleaseForward`,
`TestAnimesFindAgain`, the `AnimeDetail — find again`
component test.

**What it looks like:**
- a torrent that no episode record points at stays in qBittorrent, files and all, for as long as
  another torrent downloads; every other replace path (Replace, Redownload) deletes first;
- the replaced records are kept whole in a side file, not in `downloaded_episodes`;
- an episode whose best release is the one it has gets nothing, not a redownload.

**Why it's right:** the user asked on 2026-11-30 for a "find again option for episodes and series as
a whole", after the test app took Doomdos' 7-seeder 2160p re-uploads for 207329's first episodes, and
chose: a better release replaces the old one **after the new one finishes** (never left with
nothing when the new one stalls), the same best release changes **nothing** and says to check the
priorities for different results, and the series version is **one search** over every aired episode,
missing ones included.

- **One record per episode** (`EpisodeKey`): the new release takes the record at once, so the check
  sees the episode as present and searches nothing else; the old torrent is detached and nothing
  removes it on its own: `reconcileLibrary` skips a torrent with no record, and
  `pruneOrphanPlacements` treats the old hashes waiting in `replacements.json` as referenced (a
  released old release is out of the client, and the sweep would otherwise take its files).
  `replacements.json` remembers what to remove.
- **Once the new torrent is organized** (`organizeTorrent`, once per hash), its replaced torrents go
  with their files, except a pack another record still uses. One released after seeding is no
  longer in the client: its placed files are removed and its placement forgotten, as every removal
  treats a released record (decisions/137). **Amendment (2026-12-01):** a release handed to Shoko
  goes too, unlike every other removal (decisions/152): the user asked for the replaced copy to
  leave, as BOCCHI THE ROCK! (130003) kept its Judas files next to the Trix ones. Its files, as
  they were on disk when the replacement began (`PendingReplacement.OldFiles`, path and size), are
  deleted by the app; `forgetInShoko` then looks each one up in Shoko by name (`File/PathEndsWith`),
  among the files of the same size. A Shoko file with a location at the placed path is the deleted
  file: that location is dropped, its other locations are copies and stay. A Shoko file with no
  location there is where Shoko moved it, and the app deletes it there (Shoko doesn't always delete
  its own). It runs off the job queue (`runOffQueue`): a slow Shoko must not hold the organize
  (decisions/152). Pinned by `TestFindAgainDeletesAReleaseHandedToShokoAndDropsItsShokoRecords`.
  The risk accepted: a Shoko file of the same name and size elsewhere, with no location at the
  placed path, is taken for the moved copy even if it was the user's own. Only those
  locations are dropped from Shoko (`DELETE File/Location/{id}` with `deleteFile=false`), never
  Shoko's "remove missing files", which would also drop every file on an unplugged drive. A path a
  torrent still places (the new release under the same name and size) is never touched. Files
  Shoko moved before the replacement began, with their placement already forgotten, are unknown
  and stay. Don't "fix" by asking Shoko to delete the files (it may not) or by running its full
  missing-files scan.
- **Find again twice before the first new release finished** (`ReplacementStore.Add`): the second
  replaces a torrent that is itself a pending replacement's new one. That replacement's old records
  for the same episodes move to the newest one, first in its list, so the original release goes when
  the newest is in the library, with the dropped one in between; left where it was, it waited on a
  torrent that would never finish (207329, 2026-12-01). A failure brings back the original, and the
  dropped middle release, no record's and no replacement's any more, leaves the client with its files.
- **A new torrent that fails** (`HandleTorrentFailure`) writes the old records back, after the
  `download_failed` webhook and the drop count read the failed torrent's records (decisions/128);
  their torrents are still in the client, so the episodes are present again (decisions/024).
- **The check's choice, not a click's:** the same search, ranking and size/seeder limits as a check
  (unlike the pickers, decisions/160), and unsure rows still wait for review (decisions/172). The
  records are `ManuallyManaged`, like a manual download's. Get now, which shares this code
  (`findHow.automatic`), records the check's own instead and never replaces
  ([#209](209-get-now-takes-a-waiting-episode-the-way-the-check.md)).
- **Series:** one anime search; each episode takes the first release in ranking order that covers it
  (its own episode, or a pack whose range holds it), and episodes whose best is the same pack share
  one torrent. Packs go through the check's `packSet` and `packAxis`: the range from the name or the
  file list (`maxPackDetailFetches`), converted to the entry's numbering and stored that way
  (decisions/079, decisions/084); a pack whose range stays unknown is left out. Blocked episodes are
  left out (a block is the user's "no, really", decisions/032), and so are missing episodes Shoko
  already has (decisions/147), unless a chosen pack brings them and shoko_full_packs keeps them: then
  they get records like the rest of the pack (decisions/149). The single episode's own Find again
  lifts its block, like Download. Records carry the entry's total, season and series offset, like the
  check's (decisions/153), and `repicksUnticked` runs before any add or reuse (decisions/165). A
  replaced release with a Kept placement is never touched (decisions/137).
- **Asked first:** the web UI confirms before it searches, and the CLI needs `--yes`
  (decisions/104): the current release and its files can be deleted.

**Known limits:** the new file for an episode whose old file still exists gets the torrent's short
hash in its name (`planFiles` avoids the collision, and the map is frozen once the metadata arrives,
decisions/136). The disk guard counts both releases while they overlap.

**Don't "fix" by:**
- deleting the old release before adding the new one, like Replace: the user chose to keep it until
  the new one is done;
- downloading the same release again when it is still the best: "Find again" is not Redownload;
- letting the pass remove a torrent no record points at: it is the old release waiting here;
- searching each episode on its own for the series: the user chose one search;
- comparing a pack's name range with the entry's episode numbers directly: a cour-1 pack would
  "cover" a cour-2 entry's episodes (decisions/079).

**Amendment (see [#196](196-a-download-over-the-ask-first-size-waits-for-the.md), [#197](197-the-pack-ceiling-is-a-queues-own-when-it-has-one.md), [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** "the check's own" now includes the anime's
filters (applied after the ranking), its queue's own size and seeders limits (`animeConfig`), the
releases the user skipped (left out) and the ask-first gate (over `ask_first_above_gb` the outcome is
`ask` and nothing downloads). In the series search a chosen pack keeps every episode it covers
(`packsKeepTheirEpisodes`), even one a higher-tier single took first.

**Amendment (2026-12-02, see [#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)):** the "side file" is the `replacements` table of
`state.db`, one row per new torrent, imported once from `replacements.json`. Still kept apart from
the episode records.
