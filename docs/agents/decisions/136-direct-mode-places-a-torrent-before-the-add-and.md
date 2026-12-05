# 136. Direct mode places a torrent before the add and freezes its file map the first time it learns the file list

**Location:** `internal/torrents/placement.go` — `placementStore` (`register` keeps the first
placement, the `placements` table of `state.db`, [#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)), `planFiles`, `Placement.Resolve`;
`internal/torrents/qbittorrent.go` — `QBitBackend.applyPlacement` (freezes the map the first time
qBittorrent lists the torrent's files, then renames each file to it, [#142](142-qbittorrent-stops-each-placed-torrent-at-its.md)),
`FinalizePlacement` (renames the `.part` files through qBittorrent while it runs);
`internal/daemon/placement.go` — `registerPlacement` before every `backend.Add`. Pinned by
`TestPlacementStore_RegisterKeepsTheFirstPlacement`,
`TestPlacementStore_ReAddedKeptPlacementResumes`, `TestPlacementStore_PersistsAcrossLoads`,
`TestPlanFiles_ExistingOrClaimedDestinationGetsTheHash`, `TestPlacementResolve`,
`TestQBit_PlacedTorrentIsRenamedBeforeItStarts`,
`TestQBit_CompletionFiresOnceThenFinalizeRenamesPartFiles` and
`TestRootMovedAndRepointedIsNotASwap`.

Direct mode is the only library mode since hardlink mode was removed (2026-11-27,
[#21](021-embedded-torrent-client-hardlink-into-library.md)): every torrent the app adds is placed.
The rule was born with the built-in client, which wrote placed torrents through a custom storage
(`placedStorage`, `placementProvider`, a `legacyStorage` fallback for unplaced torrents); that code
went with the client, and the rule below is what qBittorrent's renames apply.

**What it looks like:** a JSON file of paths kept in the data dir, written before the torrent even
exists in qBittorrent and never recomputed — even when the anime's title or the season rule
changes. A second registration of the same hash is silently ignored. A file that already sits at a
destination gets the torrent's short hash appended instead of being used.

**Why it's right:** every piece follows from the add's timing and from seeding.

- **Before the add.** The daemon decides the destination (series folder, season, rename) and
  registers it keyed by the info hash (`InfoHash` of the magnet) before `Add`, and before it writes
  the episode record. The backend adds the torrent stopped at its metadata and applies the
  placement as soon as qBittorrent knows the file list; nothing is written under the raw names
  first (#142).
- **Frozen at the first plan.** The first time `applyPlacement` sees the file list it runs
  `planFiles` and saves the map; every later apply (each restart, each reconnect) only checks the
  file count and renames to the saved paths. A file that is seeding must stay where it is:
  recomputing would move it out from under qBittorrent, which would then download it again.
  `register` keeps the first placement for the same reason: a retry after a failure, the pass
  picking the same pack again, or a re-download after a delete with `keep_data`, at any later time
  (the placement was marked `Kept` and is never forgotten,
  [#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)) must resume into the files that
  exist instead of planning a `[hash8]` copy next to them.
- **Relative to the library.** Every stored path is relative to the library root and resolved
  against the configured `completed_anime_path` on use. Absolute paths would make a library the
  user moves and re-points the config at download everything again at the old location, which
  [#34](034-a-download-folder-swap-is-detected-by-a-dual.md) rules out.
- **An occupied destination is never adopted.** A torrent client opens an existing file as the
  torrent's data and overwrites the pieces that don't hash. A same-named episode from another
  release, or a file another placement owns, would be corrupted, so the new torrent gets
  `name [hash8].ext` (`planMu` keeps two plans from picking the same free path).
- **A whole file at the final name is used there.** `.part` files exist so a media server never
  scans a half-written episode; `FinalizePlacement` renames them through qBittorrent and only then
  marks the placement `Completed`. A crash between the rename and the save leaves the final name on
  disk with the placement still incomplete: the next `applyPlacement` finds a file of the right
  size at the final path and keeps that name instead of renaming it back to `.part`, and
  `FinalizePlacement` (idempotent) only sets the mark.

**Amendment (see [#141](141-staged-downloads-are-copied-into-the-library-while.md), [#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md)):** the placement also freezes
`IncompleteRoot`, the staging folder, when `incomplete_path` is set. It is the one absolute path a
placement stores besides a download root's (it sits outside the library, so "relative to the
library" can't hold it), and only two places change it: `reopen` clears it (a redownload of
missing files is always in place, [#140](140-redownloading-missing-files-adds-the-same-torrent.md)),
and `MovePlacementStaging`, through `adoptMovedStaging`, re-points it at a folder the user moved.
`FinalizePlacement` of a staging placement waits for qBittorrent to move the files into the library
(`finalizeStaged`) instead of renaming `.part` files.

**Amendment (see [#165](165-a-torrents-files-are-chosen-with-qbittorrents-file.md)):** a pick with files unticked (`PlacementRequest.Skip`) whose torrent
the app already has keeps that torrent's placement, as above: the pick's choice is dropped
(`withoutSkipForPlacedTorrent`) instead of being lost silently, and that placement's own choice
says which episodes get records (`untickedEpisodes`). Marking files of a pack another cour holds
would take them from that cour; the Downloads panel changes a torrent's files.

**Amendment (see [#154](154-several-download-roots-each-placement-records-its.md)):** a placement in a download root other than the library stores a
second absolute path, `RootPath` (and `RootName`). A placement in the library keeps it empty, so
the moved-library rule above still holds for it; a moved root is followed by name
(`followMovedRoots`), and only when the torrent's files are at the new folder (`placedFilesAt`);
without them the torrent waits.

**Don't "fix" by:** recomputing the map on load "so a renamed anime moves too" (moves a seeding
file); storing absolute paths; letting a second `SetPlacement` overwrite the first; renaming into
an existing destination as-is; renaming a whole file at its final path back to `.part` because the
placement is not `Completed` yet; marking a placement `Completed` before qBittorrent has the files
at their final names.

**Amendment (see [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)):** one placement takes an occupied destination as-is and is `Completed` as
soon as it is planned: a torrent adopted from files already on disk (`PlacementRequest.Existing`).
There the file on disk *is* the torrent's data, proved by its exact length and sampled piece hashes
before the add; `adoptFound` calls `SetPlacement` itself, not `registerPlacement`. Every other
placement still never adopts an occupied destination and is completed only by `FinalizePlacement`.

**Amendment (see [#231](231-a-book-torrent-follows-the-oped-pattern-and-lands.md)):** the book add (`addBook`) registers its placement itself
(`backend.SetPlacement`, kind `PlacementBook`) rather than through `registerPlacement`, which builds
anime folders. The rule holds as written: the placement is set before `backend.Add`, and the record
before both.
