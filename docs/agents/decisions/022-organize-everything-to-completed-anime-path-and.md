# 22. Every torrent lands in `completed_anime_path`, and a pack's files go only when the whole torrent goes

**Location:** `internal/daemon/jobs.go` (`organizeTorrent`), `internal/daemon/episodes.go`
(`removeEpisodesAndLinks`, `canRemoveTorrent`). Pinned by
`TestRemoveEpisodesAndLinks_DirectModeDeletesThroughTheTorrent`
(`internal/daemon/placement_test.go`), `TestRemoveEpisodesAndLinks_BatchGuard` and, for records
from hardlink mode, `TestRemoveEpisodesAndLinks_RealHardlinks`
(`internal/daemon/orchestration_test.go`), whose subtests separate the batch asymmetry (torrent
*and* library files kept while a sibling survives) from the non-batch shared-hash case (library
file removed, torrent kept).

**What it looks like:** (a) *Every* completed torrent — ongoing or finished — goes into
`completed_anime_path`, not just finished animes. (b) When deleting a watched episode that belongs
to a **batch** torrent, its library files are **kept** until the entire batch is deleted, which
looks like a leak.

**Why it's right (one library):** long ago only FINISHED animes were moved into
`completed_anime_path`, while ongoing episodes were renamed in place in a download folder. Now
qBittorrent writes each torrent straight to its `<Series>/Season NN/` path in the library (its
placement, [#136](136-direct-mode-places-a-torrent-before-the-add-and.md)) and seeds from there,
and the single idempotent organize job gives its `.part` files their final names and records the
placed video files as `LibraryPaths` on every record of the hash. There is no ongoing-vs-finished
special case and no second folder: Jellyfin watches one library path. A download root
([#154](154-several-download-roots-each-placement-records-its.md)) or the incomplete folder
([#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md)) only changes where the bytes
sit, not this rule.

**Why it's right (batch guard):** deleting frees space by removing the torrent with its files
(`TorrentBackend.Remove` with `keepData=false`, which deletes the placed files,
[#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)). For a **single-episode** torrent
that maps cleanly to one library file, it goes. For a **batch** torrent shared by many episodes,
the raw batch filenames can't be safely mapped back to one specific episode — removing "the file
for episode 5" risks deleting the wrong file. So per-episode removal is **skipped for batches**;
the batch's files (and the seeding torrent) are only removed once **all** of that torrent's
episodes are in the delete set (`canRemoveTorrent` — which since
[#74](074-the-pack-exclusion-guards-unit-is-the-torrents.md) also requires that the pack does not
cover episodes with no record). While any sibling episode survives, the batch torrent and its
files stay. The small space cost of keeping a shared batch around a bit longer is preferred over
the correctness risk of deleting the wrong episode's file.

Records from hardlink mode (removed on 2026-11-27,
[#21](021-embedded-torrent-client-hardlink-into-library.md)) have no placement: their
`LibraryPaths` are hardlinks the app made, which are ordinary files now, and their torrent is gone
(released by `RetireRain`). They still follow the same rules when deleted: a single episode's file
goes, a batch's files go with the last sibling.

**One exception (see [#153](153-a-packs-episodes-already-in-shoko-are-removed-for.md)):** an anime
set to remove the episodes it already has in Shoko deletes some files of a pack while the torrent
stays. Those files are addressed by `nyaa.FilesInPackWindow` with the record's offset, season and
episode total, not by raw names, and nothing is deleted without an episode total. qBittorrent
skips them and keeps seeding the rest.

**Don't "fix" by:** trying to delete individual episode files out of a batch torrent's library
folder by raw name (raw filenames aren't reliably episode-addressable); removing a batch torrent
while siblings still reference it (deletes the survivors' files and stops seeding for episodes
still wanted).
