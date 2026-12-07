# 137. A placed torrent is deleted through the torrent, and keep forever spares every placed torrent and lifts the episode limit

**Location:** `internal/daemon/episodes.go` — the placed branches in `removeEpisodesAndLinks`,
`withoutKeptForever` (called from `handleSavedEpisodes` and `deleteEpisodesByStatus`),
`effectiveMax`/`windowEnd`; `internal/daemon/placement.go` — `pruneOrphanPlacements` (end of every
pass), `pruneStagingLeftovers`; `internal/daemon/jobs.go` — `releaseTorrent` (`keepData` for a
placed torrent); `internal/torrents/qbittorrent.go` — `QBitBackend.Remove` (qBittorrent drops the
torrent, the app deletes the files), `SetPlacementKept`; `internal/torrents/placement.go` —
`Placement.Kept`, `RemovePlacedFiles`, `KeepPlacements`; `internal/files/filemanager.go` —
`Config.LiftsEpisodeLimit`, `EpisodeStruct.DirectLibrary`; `frontend/src/routes/Config.svelte` —
`episodeLimitLifted`, which repeats `LiftsEpisodeLimit` on the unsaved form values to grey out the
episode-limit switch ([#158](158-the-episode-limit-stays-one-number-with-0-as-off.md)), and
`cleanupInactive`, which dims the Cleanup block on the same condition: they change together.
Pinned by `TestRemoveEpisodesAndLinks_DirectModeDeletesThroughTheTorrent`, `TestWithoutKeptForever`,
`TestKeepForeverLiftsTheEpisodeLimit`, `TestHardlinkConfigLoadsAsDirectWithAutoDelete`,
`TestRemovePlacedFiles_DeletesFilesAndEmptyFoldersOnly`, `TestRemovePlacedFiles_ClearsJellyfinLeftovers`,
`TestRemovePlacedFiles_RemovesStagedFiles`, `TestQBit_RemoveDeletesPlacedFilesItself`,
`TestQBit_RemoveKeepDataKeepsFilesAndPlacement`, `TestQBit_RemoveKeptBeforeMetadataKeepsFiles`,
`TestPruneOrphanPlacements`, `TestPruneOrphanPlacements_KeptPlacements`,
`TestRemoveTorrentWithEpisodes_KeepDataKeepsTheFilesFromTheSweep`,
`TestRemoveTorrentWithEpisodes_KeepDataAbortsWhenTheFilesCannotBeKept`,
`TestPlacementStore_ReAddedKeptPlacementResumes`, `TestRetireRain_KeepsTheFilesOfUnfinishedDownloads`.

Until 2026-11-27 this entry was written for direct mode beside hardlink mode: keep forever spared
"direct-mode torrents" only, and `LiftsEpisodeLimit` also asked for direct mode, so a hardlink
install kept its limit. With hardlink mode gone ([#21](021-embedded-torrent-client-hardlink-into-library.md))
every torrent the app adds is placed, and `LiftsEpisodeLimit` is `!auto_delete_downloads` alone.
What protected the hardlink installs moved to the config load: an old `library_mode: "hardlink"`
turns `auto_delete_downloads` on once ([#159](159-direct-is-the-default-library-mode-and-an-empty.md)).

**What it looks like:** for a placed record, removal skips `RemoveFromLibrary` and the folder
cleanup and just removes the torrent. "Keep forever" filters the delete list instead of turning
`delete_watched_episodes` off, and it still lets records without a placement be pruned. Under
`disable_seeding` a placed torrent leaves qBittorrent with `keepData=true`.

**Why it's right:** the library file **is** the torrent's data; there is no second name.

- **One delete, through the torrent.** `Remove(hash, false)` has qBittorrent drop the torrent
  without its files, then the app deletes exactly the mapped files itself (qBittorrent's `.!qB`
  names in `Remove`, then `RemovePlacedFiles`: final and `.part` names, the staged copy, a
  leftover rain `.aad-moving`), prunes the folders it emptied up to the library root (a folder left with only
  Jellyfin leftovers, `.nfo` files and a `.chapters` folder, counts as empty, the library sweep's
  rule) and forgets the placement. qBittorrent's own "delete files" knows none of the app's extra
  names and leaves the folders. A **released** record (disable_seeding, or released by
  `RetireRain`) has no torrent left to remove, so its files are deleted by the same
  `RemovePlacedFiles` once the whole group goes, and its placement is forgotten.
- **keep_data marks the placement Kept, first.** A torrent removed by hand with `keep_data`
  leaves its files to the user. `SetPlacementKept` runs **before** the removal (and, in
  `RemoveTorrentWithEpisodes`, before blocking the episodes); when it fails, the torrent, its
  records and the blocks stay as they were and the error reaches the caller
  ([#74](074-the-pack-exclusion-guards-unit-is-the-torrents.md): no success that deleted nothing).
  Marking after the fact would leave, on one failed save, a placement nothing points at, which is
  exactly what the orphan sweep deletes. A **`Kept` is permanent** (never cleared, the placement
  never forgotten) and it guards three paths: the orphan sweep skips it, the incomplete-folder
  sweep (`pruneStagingLeftovers`) skips its staged files, and a removal of a torrent that never got
  its metadata this time (a re-added hash that stalled) deletes nothing. That is all it does.
  Re-adding the same hash reuses the placement and resumes into the files, whenever it happens;
  from then on the torrent follows the usual rules (a normal delete, or automatic deletion with
  `auto_delete_downloads` on, deletes it). `RetireRain` marks the placements of rain's unfinished
  downloads Kept for the same reason (`KeepPlacements` at boot, the running backend's
  `SetPlacementKept` when a pass retries it, [#21](021-embedded-torrent-client-hardlink-into-library.md)). Clearing `Kept` on re-add was tried and
  dropped: "the add succeeded" also means "already in qBittorrent", which races a manual delete in
  progress, and the sweep can't tell a re-added torrent from one being removed. Forgetting a Kept
  placement was dropped too: a re-download after the user unblocks would then land as a `[hash8]`
  copy next to the kept files. The cost is one small entry per keep_data delete in
  `placements.json`.
- **The orphan sweep.** A placement whose torrent is gone, that no record points at and that is
  not `Kept` is a failed torrent whose partial data stayed for a resume
  ([#24](024-a-failed-torrent-is-dropped-from-the-session-and.md)) and whose episode then came
  from another release; the sweep deletes its files. It waits an hour after registration
  (`CreatedAt`, refreshed when a hash registers again), the gap between `SetPlacement` and the
  add, runs only on the episodes.json reloaded after the pass, and `RemovePlacedFiles` refuses a
  placement not resolved against a library.
- **Release keeps the data.** `disable_seeding` removes the torrent and keeps the library file:
  they are the same bytes, so `keepData=false` would delete the episode the user just got.
- **Keep forever is a property of the placed torrent.** The user chose "keep forever" for files
  written in place, which they keep seeding. `withoutKeptForever` checks each record's hash for a
  placement. A record without one is from the hardlink era (a library file hardlinked from
  `.torrents`, released by `RetireRain`) and keeps the rules it was downloaded under: the usual
  deletion rules apply to it when it is deleted. It only filters automatic deletion: manual deletes
  (`RemoveEpisodesWithLinks`, `RemoveTorrentWithEpisodes`) never go through it.
- **The limit goes with it.** Under keep forever nothing watched ever leaves, so a per-anime limit
  that also deletes unwatched episodes above it contradicts the choice; the user asked for it off.
  `effectiveMax`/`windowEnd` treat keep forever like `max_episodes_per_anime: 0`: no ceiling, and a
  pack window that ends at the last episode to download (`packWindowEnd`, [#60](060-the-pack-window-covers-from-the-first-pending.md)). The brakes left are `max_batch_torrent_size_gb` and the disk guard. The settings
  page greys out the limit and dims the Cleanup block on the same check, meaning "deletes nothing
  you download now": the hardlink-era records it still prunes are not new downloads.
- **`DirectLibrary` on the record.** `BackfillShowNFOs` writes the nfo in the folder of
  `LibraryPaths[0]`, which for a placed episode is `Season NN/`, with the entry id. Organize
  already wrote the series nfo with the chain root's id one level up, so marked records are skipped.

**Shoko ([#152](152-a-library-that-is-a-shoko-drop-folder-releases.md)):** deleting the records of
a torrent handed to Shoko never deletes its files, which are Shoko's. A torrent still seeding
leaves as a keep-data delete does: Kept, then removed with `keepData`. A released one (Shoko moved
its files, `releaseMovedByShoko`, or `disable_seeding` released it) has its placement forgotten
instead of marked Kept: the files are Shoko's, and a Kept, completed placement would resume a later
re-add of the hash into files Shoko may have moved away
([#139](139-a-direct-mode-file-deleted-outside-the-app-is.md)). A re-add gets a fresh placement,
beside a file still there (`[hash8]`).

**Skipped files ([#153](153-a-packs-episodes-already-in-shoko-are-removed-for.md)):** a placed file
can be marked `Skipped`. A skipped file missing from disk is no loss: `PlacedFilesMissing` and the
redownload's `missingBytes` leave it out.

**Don't "fix" by:**
- Calling `RemoveFromLibrary` for a placed record "for symmetry", or deleting its files before the
  torrent leaves qBittorrent.
- Letting qBittorrent delete a placed torrent's files: it leaves the `.part`/`.nfo` names and the
  emptied folders.
- Marking a placement `Kept` after the removal, or forgetting it instead of marking it.
- Clearing `Kept` at all (on re-add or from the sweep, both race a removal in progress), or
  forgetting a Kept placement.
- Deleting a Kept placement's files on a removal without metadata.
- Running the sweep on the start-of-pass snapshot.
- Releasing a placed torrent with `keepData=false`.
- Implementing keep forever as `delete_watched_episodes = false` (it would stop pruning the
  hardlink-era records and miss `delete_statuses` and the blacklist).
- Filtering manual deletes; keeping the episode limit's delete side under keep forever.
- Gating `LiftsEpisodeLimit` or the dimming on anything but `auto_delete_downloads`: there is no
  mode left to gate on, and the hardlink installs keep their limit through the load-time carry-over.

**Amendment (see [#208](208-find-again-keeps-the-old-release-until-the-new-one.md)):** a find again's old release has no record while the new one downloads,
and may be released (out of the client): `pruneOrphanPlacements` treats the old hashes waiting in
`replacements.json` as referenced, so it doesn't sweep them. Once the new one is organized,
`completeReplacement` removes a released old release's placed files and forgets its placement, the
way every removal treats a released record (only forgetting it when it was handed to Shoko).

**Amendment (see [#208](208-find-again-keeps-the-old-release-until-the-new-one.md)):** one exception to the two Shoko sentences above: a release Find
again replaced has its files deleted when the new one is in the library, handed to Shoko or not,
also where Shoko moved them, and only those files' locations are dropped from Shoko's records.

**Amendment (see [#211](211-a-finished-animes-creditless-openings-and-endings.md)):** `pruneOrphanPlacements` also counts the OP/ED torrents in
`op_ed.json` as referenced: they have no episode record. When the anime's last episode record goes,
`pruneOPED` removes a queue-added OP/ED torrent the same way, through the torrent: removed with
`keepData=false` and its files deleted by the app, a released one's files deleted and its placement
forgotten, a Kept one left alone.

**Amendment (see [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)):** a placement adopted
from files already on disk (`PlacementRequest.Existing`) is `Protected` while `keep_found_files` is
on: `RemovePlacedFiles` deletes nothing for it, `QBitBackend.Remove` without `keepData` keeps the
data and forgets the placement (a Kept one stays: it is never forgotten; with `keepData` nothing
changes from above), the orphan sweep skips it, and the record loop of
`removeEpisodesAndLinks` skips a `Found` record. Everything above still holds for every other
placement, and for a found one once the setting is off.

**Amendment (see [#231](231-a-book-torrent-follows-the-oped-pattern-and-lands.md)):** a `book_downloads` record references its torrent for the orphan sweep,
as an `op_ed` record does. A book torrent released under disable_seeding keeps its files and its
placement, and an unreadable table sweeps nothing that pass.
