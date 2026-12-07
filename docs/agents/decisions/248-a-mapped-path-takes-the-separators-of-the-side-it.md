# 248. A mapped path takes the separators of the side it is mapped to, told by that side's folder

**Location:** `internal/torrents/qbittorrent.go` — `SwapPathPrefix`, `pathSeparator`,
`qbitMapPath` (`qbittorrent_path_map`); `internal/files/filemanager.go` — `mapShokoPath`
(`shoko_path_map`, through `torrents.SwapPathPrefix`). Pinned by
`TestQBitMapPath_TakesTheTargetSidesSeparators` and `TestShokoPathMap`.

**What it looks like:** a prefix swap that also rewrites every separator in the rest of the path,
and decides which one from how the target folder in the map is written, not from the OS the app
runs on.

**Why it's right:** the two sides of a path map can be different systems: the app on Windows with
qBittorrent in a Linux container, or the app in Docker with Shoko on Windows. The prefix swap kept
the rest of the path as the app wrote it, so a Windows app sent qBittorrent `/data\inc\<hash>`
(reproduced 2026-12-07). Linux reads a backslash as part of a name: qBittorrent created one folder
with that whole name, and the app's paths and qBittorrent's no longer met. The same held for Shoko
(`D:\Anime/Show`).

- **The target's separator comes from the target folder in the map.** A drive letter, a UNC share,
  or backslashes only is Windows; a leading or any slash is a Unix path. `filepath.Separator` is the
  app's own OS, which is exactly the wrong side half the time.
- **Only when the sides differ.** Linux to Linux (the usual Docker map) changes nothing: a backslash
  is a legal character in a Linux file name, and a torrent can carry one.
- **A trailing separator on the path goes**, as `mapShokoPath` already did: every caller compares
  or joins folders, never relies on it.

**Don't "fix" by:** converting with `filepath.FromSlash`/`ToSlash` (the app's OS, not the target's);
always converting both separators (a Linux file name with a backslash would be split); detecting
the side from the path being mapped instead of the map's folders (the path is the other side's).
