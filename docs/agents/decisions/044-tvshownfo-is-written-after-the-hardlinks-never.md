# 44. `tvshow.nfo` is written at organize AFTER the files are final, never overwrites, and failing it does not fail organize

**Location:** `internal/files/librarian.go` (`writeShowNFO`, `WriteShowNFO`, `BackfillShowNFOs`);
`internal/daemon/jobs.go` (`organizeTorrent` calls `WriteShowNFO` with `Placement.SeriesDir`,
`SeriesName`, `SeriesID` after `FinalizePlacement`); `cmd/daemon/main.go` (backfill call at boot).
Test: `TestBackfillShowNFOs` (`internal/files/librarian_test.go`).

**What it looks like:** the nfo looks like it should be written when the series folder is planned
(it is folder metadata, not file metadata), and an error writing it looks like an organize error.

**Why it's right:** three things, all because of invariants that already existed:

- **After the files:** organize writes it once `FinalizePlacement` gave the torrent's files their
  final names, into the series folder (`Placement.SeriesDir`) with the PREQUEL chain root's id
  (`Placement.SeriesID`, [#138](138-direct-mode-numbers-seasons-along-the-tv-prequel.md)). A torrent
  that fails or is dropped before it finishes leaves no nfo behind in a folder that holds no
  episode yet — the series folder exists only because of that torrent's placement, and the orphan
  sweep prunes it as leftover metadata
  ([#106](106-the-sweep-stays-nfo-only-the-contextual-wipe-is-no.md)).
- **Does not overwrite:** if the user corrected the match by hand in Jellyfin (which rewrites the
  nfo), the next episode of the same series cannot undo that. Organize runs once per torrent, so
  this happens all the time.
- **Only logs on failure:** the files are the product; returning an error here would make the job
  retry (backoff, then drop) work that already succeeded, and `LibraryPaths` would never be
  written.

`AnimeID`/`SeriesID` is AniList's **media** id
([#43](043-an-animes-identity-is-mediaid-status-is-a-per.md)). An id of 0 (old unresolvable record)
simply skips the nfo: Jellyfin goes back to guessing by name, which is the previous behaviour.

**The backfill exists because organize does not re-run:** `organizeTorrent` exits early when the
hash's episodes already have `LibraryPaths`, and `reconcileLibrary` only enqueues whoever has empty
`LibraryPaths`. `BackfillShowNFOs` covers the hardlink era's per-entry folders
([#45](045-one-library-folder-per-anilist-entry-the-season.md)) that were in the library before the
nfo existed; it skips records marked `DirectLibrary`, whose first path is inside `Season NN/` and
whose series folder got its nfo at organize. It runs **every boot** and has no "already ran" flag:
"does not overwrite" already makes it idempotent, and a flag would only create one more piece of
state to desync. The folder comes from `LibraryPaths`, not from `SanitizeName(AnimeName)` — the
only path that is guaranteed to match what exists on disk after manual renames or sanitization
changes.

**It is gated by the id migration** (`main.go`, `else` branch of `MigrateAnimeIDsToMedia`): with ids
in the old format the nfo would go out with an ENTRY id, and because it is never rewritten that
would be permanent. It runs in the `else` on purpose — a migration failure only postpones the
backfill to the next boot.

**Requires in Jellyfin:** the `jellyfin-plugin-anilist` plugin as a metadata provider; without it
`uniqueid type="anilist"` is ignored.

This entry was first written for hardlink mode's `Librarian.Organize`, which wrote the nfo after
the hardlinks because its rollback only removed an empty folder. That mode was removed on
2026-11-27 ([#21](021-embedded-torrent-client-hardlink-into-library.md)); the three rules above
still hold for the placed series folder.

**Don't "fix" by:** writing the nfo when the placement is planned or the torrent is added; always
overwriting "to keep it in sync"; propagating the write error to organize's return; giving the
backfill a config flag; deriving the backfill folder from the anime name; running the backfill
before/independent of the id migration; dropping the backfill because "every new torrent gets its
nfo at organize" (the hardlink era's folders still need it).
