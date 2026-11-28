# 68. A torrent's library names are fixed when it is added, never renumbered at organize, and a name collision inside one torrent uses its own path

**Location:** `internal/daemon/placement.go` — `placementRequest`, `seasonNumber`,
`episodeFileName`, `pinSeriesDir` (the names, from data the pass already has);
`internal/torrents/placement.go` — `planFiles` (the `used[dest]` tie-break, the short-hash suffix,
a pack's own layout), `Placement.SeriesName` / `SeriesID` (kept for `tvshow.nfo`);
`internal/daemon/jobs.go` — `organizeTorrent` (reads the placement, calls no AniList). Pinned by
`TestPlanFiles_PackKeepsItsOwnLayout`, `TestPlanFiles_SameFlatNameInOneTorrentStaysUnique` and
`TestPlanFiles_ExistingOrClaimedDestinationGetsTheHash` (`torrents/placement_test.go`).

**What it looks like:** organize, the step that runs when a torrent finishes, does not decide where
its files go nor what they are called, and a season ≥ 2 pack numbered continuously (13–24 for a
12-episode entry) lands with those numbers. The obvious fixes are to look the PREQUEL up at
organize and renumber, or to shift the numbers by a guess.

**Why it's right:**

- **The names are decided at the add.** The pass already resolved the PREQUEL chain to search; the
  season folder (`<Series>/Season NN/`), the episode name and the series' title and id come from
  it then ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md),
  [#138](138-direct-mode-numbers-seasons-along-the-tv-prequel.md)), and are frozen on the
  placement before qBittorrent writes a byte; the file map is frozen once made. A manual or
  standalone download resolves the chain there, one cached call. Organize only gives the files
  their final names (the `.part` rename) and writes `tvshow.nfo` from the placement, so it never
  needs AniList, nor a new field on `EpisodeStruct` with a migration.
- **A pack keeps the torrent's own layout and names.** It seeds from where it is written, so its
  files stay under the series folder as the torrent lays them out; a continuous 13–24 stays 13–24.
  The media server reads them by the file's own number, and which file is an entry's episode N is
  computed when it is needed, from the persisted `SeriesOffset`
  ([#116](116-restart-per-season-packs-flatten-onto-the.md), `nyaa.FilesInPackWindow`).
- **A collision inside one torrent uses the path inside the torrent.** An episode torrent with a
  folder per release flattens `A/ep.mkv` and `B/ep.mkv` onto the same `Season NN/ep.mkv`; the
  second gets its torrent path joined with ` - `, which is unique inside the torrent. A collision
  with a file already on disk or claimed by another placement gets the torrent's short hash. Never
  an overwrite: the other file belongs to another episode or another torrent.

This replaced hardlink mode's organize (removed on 2026-11-27), which hardlinked a finished torrent
into the library under names it chose then: it guessed a continuous pack's offset from the files
(`packEpisodeOffset`, every numbered file above the entry's total and one file per episode) and
tied a basename collision by the relative path. Writing straight into the library froze the names
at the add, so there was no organize-time renaming left to guess for.

**Don't "fix" by:** calling AniList from `JobOrganize` or `organizeTorrent` to get the PREQUEL;
renaming or renumbering a placed file after the add (it is the seeding file); shifting a pack's
numbers by a guessed offset; resolving a name collision by overwriting "because the file is the
same anime"; dropping the short-hash suffix for a destination another placement claims.
