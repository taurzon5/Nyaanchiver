# 211. A finished anime's creditless openings and endings are taken on their own from any torrent, only those files, into Extras, and leave with the anime's last episode

**Location:** `internal/daemon/oped.go` — `wantsOPED` (anime over queue over global),
`opedDue`/`observeOPED` (the queue entry), `searchOPED`/`addOPED` (the search, the choice, the
record before the add), `GetOPEDNow` (the button), `organizeOPED`/`reconcileOPED` (finalize and
`disable_seeding` without episode records), `pruneOPED`/`removeOPEDTorrent` (the cleanup),
`unfinishedOPEDOf` (the blacklist's pause), `forgetFailedOPED` (called by `HandleTorrentFailure`), `forgetReleasedOPED` (a root swap), `removeOPEDTorrent` (Shoko's files kept); `internal/daemon/searchqueue.go` — the
`SearchReasonOPED` exceptions in `observeQueue`, `dueEntry`, `applySearchResult`,
`QueuedEpisodes`, and `spendSearchSlot`; `internal/daemon/report.go` — `splitWaiting` ignores OP/ED
entries; `internal/daemon/placement.go` — `torrentTarget.extras`, `pruneOrphanPlacements` reads
`opedReferencedHashes`; `internal/daemon/jobs.go` — `organizeTorrent`'s OP/ED branch;
`internal/torrents/placement.go` — `PlacementExtras` in `planFiles`; `internal/nyaa/oped.go` —
`IsCreditlessOPED`, `OPEDFiles`, `ScrapNyaaForOPED`, `opedQueries`; `internal/files/oped.go` —
`op_ed.json`; config `download_op_ed`, `DownloadQueue.OPED`, `AnimeSettings.OPED`. Tests:
`TestSearchOPED_TakesOnlyTheCreditlessFiles`, `TestSearchOPED_CapsTheFileListsItFetches`,
`TestSearchOPED_FailedAddTakesTheRecordBack`, `TestObserveOPED_QueuesTheDueAnimeOnly`,
`TestObserveQueue_LeavesTheOPEDEntryAlone`, `TestDueEntry_PutsOPEDAfterTheEpisodes`,
`TestApplyOPEDResult`, `TestPruneOPED_FollowsTheAnimesEpisodes`,
`TestOrganizeTorrent_ReleasesAnOPEDTorrent`, `TestGetOPEDNow_Refusals`,
`TestUnfinishedTorrentsOnlyOf_IncludesTheOPEDTorrent`, `TestHandleTorrentFailure_ForgetsAFailedOPEDTorrent`, `TestPruneOPED_KeepsTheFilesHandedToShoko`, `TestOrganizeOPED_RecordsTheHandOffToShoko`, `TestSearchOPED_TheButtonsAddIsTheUsers`, `TestForgetReleasedOPED`, `TestIsCreditlessOPED`,
`TestOPEDFiles_KeepsTheAnimesSeason`, `TestScrapNyaaForOPED_QueriesAndFilters`,
`TestScrapNyaaForOPED_TitleWithAnOPEDWord`,
`TestPlanFiles_ExtrasGoToTheExtrasFolder`, `AnimeOPEDPanel.test.ts`.

**What it looks like:** a second way to download a torrent beside the pass, which ignores the
anime's ranking, its size and pack limits, and adds a torrent (often a whole BD batch) with nearly
every file unticked. A torrent with no episode record that the orphan sweep leaves alone and that
organize handles anyway. Search queue entries for an anime that has nothing missing.

**Why it's right:**

- **Kept apart from the packs.** The user asked for creditless openings and endings (NCOP/NCED)
  in the library. The packs the pass prefers rarely carry them: they sit in BD batches the ranking
  would not pick, or in standalone "Creditless OP & ED" releases in Nyaa's Anime Music Video
  category (`1_1`), which the episode search never reads ([sources](../sources.md)). So a search
  of its own reads Nyaa's whole anime section (`c=1_0`) with two queries, `<title>
  (NCOP|NCED|creditless|textless|NC)` and `<title> (BD|Blu-ray|BluRay|BDRip)`: Nyaa reads `a (b|c)`
  as a and (b or c), measured 2026-12-01 (`sarazanmai (creditless|NCOP)` found the one creditless
  release; `kaguya NCOP|creditless` instead read as `(kaguya NCOP) | creditless`). The release
  name is matched against the title with the creditless words taken out of both first: "Show -
  Creditless OP & ED" otherwise fails the title match's word overlap, and a title that holds one
  of those words ("Spice and Wolf", "takt op.Destiny") failed every release while they were taken
  out of the name only.
- **The file list decides, within a budget.** A candidate counts only through its Nyaa file list.
  The named creditless releases are read first, then by seeders; at most four lists are fetched
  per search (one `/view` request each, a quarter of a search page), and lists already kept are
  free. A release with both an opening and an ending ends the reading. `min_seeders` and the
  ignore list apply; the size limits don't, since only the creditless files are downloaded.
- **Only those files, through the existing file choice.** The torrent is added with every other
  file in `PlacementRequest.Skip` (priority 0 before the start), and the disk guard counts only the
  chosen bytes ([#165](165-a-torrents-files-are-chosen-with-qbittorrents-file.md)). The files land
  flat in `<series>/Extras/` (`PlacementExtras`), the folder Jellyfin reads as extras; the series
  folder is the anime's own, pinned like every other placement
  ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md)).
- **What counts.** A video named NCOP/NCED or creditless, or in an NC/NCOP/NCED/Creditless folder.
  An "opening"/"ending" word or a bare OP/ED token counts only on a file that numbers no episode
  ("Show - 12 - The Ending" is an episode). Menus, previews, trailers and promotional videos never
  count, even in a creditless folder: `IsCreditlessOrMenu`, the wider test that keeps all of them
  out of a pack's range, is unchanged. A file of another season is left out; in a list where some
  creditless file names a season, an unmarked one is season 1's.
- **Three levels, off by default.** `AnimeSettings.OPED` wins over `DownloadQueue.OPED`, which
  wins over `download_op_ed`, the pattern of the right-away download
  ([#193](193-the-right-away-download-reads-nyaas-rss-feed-on.md)): the default queue is the global
  setting.
- **When it runs on its own.** After each check (on `episodes.json` reloaded after the pass), an
  anime that is on, FINISHED on AniList, missing nothing, with every episode record in the library
  (or released into it), nothing recorded in `op_ed.json` and no downloaded pack already holding a
  creditless file, gets one search queue entry with the reason `op_ed`
  ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)). It costs one search of the
  budget, runs after every episode search whatever the download queue order
  ([#164](164-download-queues-search-in-their-order-and-rank.md)) — episodes matter more — and when
  nothing is found waits a week, not the missing-episode backoff. An anime can hold an episode
  entry and an OP/ED entry at once; `observeQueue`, `applySearchResult`, `QueuedEpisodes` and the
  waiting report skip the OP/ED one, and `observeOPED` alone adds or drops it. The torrent is not
  prioritized; the button's is, like every manual download.
- **The button.** `POST /animes/{id}/op-ed` searches at once, outside the queue and its budget,
  whatever the setting. It refuses (409) an anime whose recorded torrent is still in qBittorrent
  or was released into the library, and one whose downloaded pack holds creditless files. A record
  whose torrent is gone (the user deleted it) is searched again: a deleted torrent is the user
  asking to stop seeding it, the button asking again is the user wanting it back.
- **The record.** `op_ed.json` holds one record per anime (anime, hash, release, files). It is
  written **before** the add and taken back if the add fails, so no OP/ED torrent is ever in
  qBittorrent unrecorded. It keeps the anime from being searched again, makes the torrent
  referenced for the orphan sweep (which otherwise deletes a placed torrent no episode record
  points at once it leaves the session), and sends the finished torrent to organize, which only
  finalizes its names and, under `disable_seeding`, releases it marked first (`releaseTorrent`'s
  order).
- **The torrent follows the anime.** When the last episode record of the anime is gone (status
  deletion, the cleanup of watched episodes, a manual delete), the end-of-pass `pruneOPED` removes
  the OP/ED torrent through the torrent ([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)):
  qBittorrent drops it and the app deletes the placed files; a released one has its files deleted
  and its placement forgotten; a Kept one (removed by hand with keep_data) keeps its files. The
  alternative, keeping extras of an anime the library no longer has, leaves an `Extras` folder in a
  series folder that is otherwise empty. A **blacklisted** anime keeps its episodes
  ([#155](155-the-apps-blacklist-stops-checking-and-downloading.md)), so it keeps these too, and its
  unfinished OP/ED torrent is paused with the others. Only a torrent the **search queue** added
  follows the episodes (`FollowsEpisodes`). The button's is a hand download, which no automatic
  path deletes ([#121](121-the-blacklist-deletes-what-the-daemon-downloaded.md)): it stays until
  the user deletes the torrent (it would otherwise also go on the next pass for an anime the app
  downloaded nothing of).
- **Shoko** ([#152](152-a-library-that-is-a-shoko-drop-folder-releases.md)): an OP/ED torrent that
  finishes in one of Shoko's import folders is handed over like an episode's (Shoko is asked to
  import it, the record says `HandedToShoko`), and its removal never deletes its files: Kept and
  removed with `keepData`, or, released, its placement forgotten; a Kept placement is never
  forgotten ([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)).
- **A root swap** ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)) drops the records
  released into the library that vanished (`forgetReleasedOPED`): the files went with it, and the
  anime is due again. Only placements in the library (another download root is still there) and
  not Kept, and each placement is forgotten first, deleting nothing: a placement no record points
  at is the orphan sweep's.
- **A failed torrent** (stalled, rejected; not one that had finished, which keeps its record and
  files, [#247](247-a-torrent-that-errors-after-it-finished-is-left.md)): `HandleTorrentFailure`
  drops it from qBittorrent as any other, and `forgetFailedOPED` drops its record and gives the anime an OP/ED entry that waits a
  week. Keeping the record would leave the anime never searched again and the kept partial data
  never swept (the partial data the failure handler kept is the orphan sweep's an hour later:
  nothing re-adds it sooner); searching again at once would re-pick a dead release every pass. A torrent the user
  deletes by hand keeps its record: that is a "no", lifted by the button.
- **Turning it off** stops future searches only; what was taken stays.

**Don't "fix" by:**
- Taking OP/ED from the pass's packs, or ranking packs by whether they carry them: the user chose
  them apart, because good packs rarely do.
- Using `IsCreditlessOrMenu` to pick the files: it takes menus and promotional videos.
- Reading every candidate's file list: one `/view` each; the cap and the cache keep it bounded.
- Writing the record after the add (a crash leaves an unrecorded torrent the orphan sweep deletes
  once it leaves the session) or dropping it from `pruneOrphanPlacements`.
- Letting `observeQueue` drop or index the OP/ED entries by media id: it would drop them on every
  check (the anime has nothing missing) or update the wrong entry.
- Removing the OP/ED torrent with qBittorrent's own delete, or before the pass's episodes.json is
  reloaded (the start-of-pass snapshot misses the records this pass wrote).
- Letting `pruneOPED` remove the button's OP/ED: it is a hand download.
- Deleting the files of an OP/ED torrent handed to Shoko, or keeping a released record across a
  root swap.

**Amendment (see [#197](197-the-pack-ceiling-is-a-queues-own-when-it-has-one.md), [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** the seeders floor is the anime's queue's own when it has
one (`animeConfig`), as everywhere else. The filters don't apply to the OP/ED search, like the
ranking: they judge a release of the anime's episodes, and a creditless file is taken from whatever
torrent carries it. Don't "fix" by filtering it: a filter on group or resolution would refuse the
very batches the creditless files hide in.

**Amendment (see [#119](119-disable-seeding-means-no-upload-at-all-and-a.md)):** under disable_seeding,
`organizeOPED` releases an OP/ED torrent that is still in qBittorrent even when its record already
says `Released`. Before, a crash (or a failed removal) after the flag was written left the torrent
seeding for good: every later organize read the flag and stopped. The flags are written first, and
only when one isn't set yet. Book torrents do the same ([#231](231-a-book-torrent-follows-the-oped-pattern-and-lands.md)).
