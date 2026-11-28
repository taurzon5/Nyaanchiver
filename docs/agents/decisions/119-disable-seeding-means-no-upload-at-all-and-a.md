# 119. `disable_seeding` means almost no upload (qBittorrent's upload floor), and a released torrent is not a lost one

**Location:** `internal/torrents/qbittorrent.go` — `QBitSettings.uploadFloor`,
`QBitBackend.SetUploadDisabled`, `enforceLimits` (the floor on every poll, lifted when the setting
goes off), the add with the floor; `internal/daemon/jobs.go` — `releaseTorrent`;
`internal/daemon/retire_rain.go` — `RetireRain`, the other writer of the flag;
`files.EpisodeStruct.TorrentReleased`, read in `selectEpisodes`, `removeEpisodesAndLinks` and
`clearLibraryPathsAfterRootSwap`; `reconcileLibrary(…, disableSeeding)`. Pinned by
`TestQBit_DisableSeedingHoldsEveryTorrentAtTheUploadFloor` (`torrents/qbittorrent_test.go`),
`TestOrganizeTorrent_DisableSeedingReleasesTheTorrent`,
`TestDisableSeeding_ReleasesTorrentsOrganizedBefore`,
`TestSelectEpisodes_ReleasedTorrentIsNotMissing` and the rest of `daemon/disable_seeding_test.go`,
and `TestRetireRain_ReleasesOrganizedAndDropsUnfinished`.

**What it looks like:** a "disable seeding" switch that also limits the torrent while it
DOWNLOADS, never reaches zero, and a new flag on every record instead of just removing the
torrent after organize.

**Why it's right:** the request (issue #40) is "don't upload", for legal reasons. Removing the
torrent after organize stops seeding but not uploading: BitTorrent uploads to peers WHILE it
downloads. qBittorrent can't refuse every upload: an upload limit of 0 means unlimited there, and
0 upload slots is saved as unlimited too. So `disable_seeding` is **almost no upload**: every
torrent of the app is held at `qbittorrent_disable_seeding_upload_kib` (16 KiB/s by default) while
it downloads, re-applied on every poll whoever changed it, and released once organized. Nothing
smaller works: the limit also carries the download's own requests, and 1 B/s stalled a download
before it had its file list ([#144](144-with-qbittorrent-the-apps-torrents-never-have-a.md)).
Turning the setting off lifts the floor from the torrents that carry it and leaves a limit the
user set by hand alone. The cost: peers favor whoever uploads back, so downloads can be slower.

This replaced the built-in client's rule, which was exactly zero upload (no unchoke and an empty
BEP 6 allowed-fast set, read once per session, so toggling rebuilt the session). That client was
removed on 2026-11-27 ([#21](021-embedded-torrent-client-hardlink-into-library.md)), and with it
the zero.

**The release:** once every record of the hash is organized, the torrent leaves qBittorrent with
`keepData=true`: its files are the library, there is no download copy to delete. The placement
stays with them, so planning never claims those paths for another torrent
([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)).

**The flag on the record:** for the pass, a record whose torrent is missing from qBittorrent is a
lost download, and it fetches it again ("Redownloading episode: was missing from torrents"). A
released torrent is missing on purpose. Without `TorrentReleased`, every organized episode would be
downloaded again on the next pass. The flag is written BEFORE the removal: a crash in between leaves
a flagged record whose torrent is still there, which the next reconciliation removes. The other order
would leave an unflagged record with no torrent, which would be downloaded again. It stays set if the
setting is turned off later, since the file is still in the library. It is cleared only by a root swap,
because then the library it lived in is gone.

**The same flag for the built-in client's torrents:** `RetireRain`, at the first start without
that client, marks `TorrentReleased` every record whose episode reached the library: its torrent
is forgotten, its files stay, and the pass must not read it as lost. Same meaning, same readers.

**A multi-season pack goes right away**, unclaimed holds included ([#117](117-off-list-bypasses-the-unclaimed-pack-guard.md)):
whoever turns seeding off doesn't want it seeding. Because nothing is deleted, a released pack
keeps its other seasons and extras on disk, out of qBittorrent: a later season cannot adopt it
(`findCoveringPack` needs a live torrent,
[#78](078-a-torrents-unit-of-ownership-is-coverage-on-the.md)) and downloads its own copy.
`findCoveringPack` does not read the flag on purpose, since it adopts a torrent that is still
there.

**Other callers of `releaseTorrent`** (see [#152](152-a-library-that-is-a-shoko-drop-folder-releases.md),
[#153](153-a-packs-episodes-already-in-shoko-are-removed-for.md)), neither tied to
`disable_seeding` nor to `reconcileLibrary`: `releaseMovedByShoko`, for a torrent handed to Shoko
whose files Shoko moved (`movedByShoko` keeps the records marked `HandedToShoko`).

**Don't "fix" by:** sending an upload limit of 0, or 1 B/s (unlimited, or a stalled download);
applying the floor only at the add (qBittorrent, the user or another tool can change it; the poll
puts it back); also stopping the torrent at completion: organize runs right after completion and
removes it, so a stop in between only adds a state to keep in sync; treating `TorrentReleased` as
"in qBittorrent" in `findCoveringPack`; removing the released torrent without `keepData` (deletes
the library); writing the flag after the removal.
