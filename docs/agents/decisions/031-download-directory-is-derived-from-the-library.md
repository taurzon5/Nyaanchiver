# 31. There is no download directory: torrents are written into the library, and `<library>/.torrents` is a legacy folder the app never creates, never deletes and sweeps around

**Location:** `internal/files/filemanager.go` — `LegacyDownloadDirName`, the skip in
`deleteEmptyFolders` (`DeleteEmptyFolders`); `internal/daemon/retire_rain.go` —
`removeLinkedSeedingCopies`; `internal/torrents/qbittorrent.go` — `checkRootMarkers`'s read of the
old marker (`legacyMarkerDir`, [#34](034-a-download-folder-swap-is-detected-by-a-dual.md)). The
backend is `Ensure`d with the library itself (`completed_anime_path`). Pinned by
`TestDeleteEmptyFolders` (its `.torrents` case), `TestRemoveLinkedSeedingCopies`,
`TestRootMarkerInTheOldTorrentsFolderIsNotASwap`.

**Reverses** what this entry said until 2026-11-27: the download directory was derived from the
library, `Config.DownloadPath()` = `<completed_anime_path>/.torrents`, where the built-in client
downloaded and seeded in hardlink mode and from where it hardlinked into the library. With
hardlink mode removed ([#21](021-embedded-torrent-client-hardlink-into-library.md)) every torrent
is written at its library path, so there is no download directory to derive: `DownloadPath` is
gone, and the backend gets the library root. `save_path` (a configured download directory, before
it was derived) stays gone too; an old `config.json` carrying it loads and ignores it.

**What it looks like:** a `.torrents` constant and a sweep exception for a folder nothing writes,
and a one-off removal of some of its files at the first start without rain.

**Why it's right:** an install from the hardlink era still has `<library>/.torrents`. It holds the
seeding copies of its episodes, and files that were never linked into the library: a pack's other
seasons, extras, unfinished downloads. That is the user's data, so:

- **The app never creates it and never deletes it.** It is not a download directory any more.
- **The library sweep skips it.** `DeleteEmptyFolders` would otherwise remove its folders that only
  hold `.nfo` leftovers, or walk a tree that is not the library's.
- **Only lossless removals.** At the first start without rain, `RetireRain` removes from it only
  the files that are another name (`os.SameFile`) of a released record's library file: the library
  keeps the data, and deleting the episode later frees its space
  ([#32](032-delete-torrentshash-default-is-delete-block-keep.md)). The rest stays; the user can
  delete the folder by hand, and that frees the space of what the library doesn't hold.
- **The old root marker is read from it.** The marker moved from `<library>/.torrents/.aad_root`
  to `<library>/.aad_root`; the first connect after the upgrade reads the old one when the new one
  is missing, so the move is not read as a folder swap ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)).

With `download_roots`, a torrent is written in the root it went to
([#154](154-several-download-roots-each-placement-records-its.md)); with `incomplete_path`, it
downloads there first and qBittorrent moves it in ([#141](141-staged-downloads-are-copied-into-the-library-while.md)).
Neither is a download directory in the old sense: both are where the placement says.

**Don't "fix" by:**
- Bringing back `save_path` or `DownloadPath` as a config field or environment variable.
- Creating `.torrents` "for compatibility", or deleting it "because nothing uses it": it is the
  user's data.
- Removing the guard that makes `DeleteEmptyFolders` skip `.torrents`.
- Removing more of `.torrents` at the retirement than the files `os.SameFile` with a library file.
- Dropping the old marker's fallback read: every upgraded install would see a folder swap.
