# 34. A library swap is detected by a dual marker, `<library>/.aad_root` with a fallback read of `<library>/.torrents/.aad_root`

**Location:** `internal/torrents/rootmarker.go` (`RootMarkerName`, `readRootID`, `writeRootID`);
`internal/torrents/qbittorrent.go` (`readMarkers`, `legacyMarkerDir`, `writeRootMarkers`,
`checkSwap`, `Ensure`, `ConsumeRootSwap`); `internal/daemon/verification.go`
(`clearLibraryPathsAfterRootSwap`, `libraryMissingItem`). Pinned by
`TestRootSwapIsHeldUntilTheUserAdoptsIt`, `TestRootMovedAndRepointedIsNotASwap`,
`TestRootFirstRunAdoptsExistingFolder`,
`TestRootMarkerInTheOldTorrentsFolderIsNotASwap`, `TestRootMarkersNeverCreateTheLibraryFolder`,
`TestMissingLibraryIsMarkedOnceItAppearsWithoutASwap`, `TestVanishedLibraryComesBackWithoutASwap`,
`TestVanishedLibraryRecreatedEmptyIsHeld` (`internal/torrents/rootmarker_test.go`),
`TestClearLibraryPathsAfterRootSwap` (`internal/daemon/orchestration_test.go`) and
`TestClearLibraryPathsAfterRootSwap_ClearsReleased` (`internal/daemon/disable_seeding_test.go`).

**What it looks like:** there are two files with the same random id — `.aad_root` **inside** the
library and `download_root.id` in the data dir. `Ensure` compares the two on every pass (on a
fresh connection and on the ping of an existing one) and, when they diverge, latches a swap that
wipes the library records once. When the library has no marker, it also reads one from
`<library>/.torrents/.aad_root`, a folder the app no longer uses — which looks like dead code.

**Why it's right:** the configured path string can stay the same while the folder behind it
changes: the user moves the library away (or sends it to the trash) with the app running, an
external drive is unmounted and an empty mount point is left, or a different folder takes its
place. Nothing in the process notices, because the path string did not change. qBittorrent keeps
reporting the torrents until it touches their files, and the records keep `LibraryPaths` pointing
at files that are gone.

The pair of markers is what makes this detectable without depending on inode (which does not exist
on Windows):

- the **inside** marker travels with the folder, so it disappears from the configured path exactly
  when the folder is moved;
- the **outside** id stays where the user does not touch it, so it survives as a reference —
  including when the folder is moved with the daemon **stopped**.

**The fallback read of `<library>/.torrents/.aad_root` must stay.** Hardlink mode (removed on
2026-11-27, [#21](021-embedded-torrent-client-hardlink-into-library.md)) downloaded into
`<library>/.torrents` and kept the marker there. The first start after the upgrade finds no
`<library>/.aad_root`; without the fallback, the expected id would not match and every upgraded
install would see a false swap: every record's `LibraryPaths` wiped, a `library_missing` alert,
and the hardlink-era episodes downloaded again. With the fallback the old marker counts, and the
same connect writes the marker at its new place, the library itself. Old installs that never
start in between still need it, so it has no end date.

**What a swap does:** `clearLibraryPathsAfterRootSwap` zeros `LibraryPaths` (and the
`TorrentReleased`/`HandedToShoko` flags, so a released episode is not treated as present) on every
record but one whose files all lie in another download root and outside the library, which the
swap didn't touch (`untouchedRoots`: every root but the library and the folders inside it;
`inUntouchedRoot`, since a root may hold the library; cleared, such a record was searched and
downloaded again, 2026-12-07). A placed torrent's files were in the library itself, so its torrent stops with its files
missing (qBittorrent's `missingFiles`, `ErrPlacedFileMissing`) and is NOT downloaded again on its
own: the user picks "Redownload missing files"
([#139](139-a-direct-mode-file-deleted-outside-the-app-is.md),
[#140](140-redownloading-missing-files-adds-the-same-torrent.md)). A record from hardlink mode has
no placement and no torrent left (`RetireRain` released it), so with its paths cleared the pass
downloads it again on its own. `clearLibraryPathsAfterRootSwap` returns how many such records it
cleared (`!DirectLibrary`), and the `library_missing` alert (`libraryMissingItem`) counts them. The
alert goes out even when nothing was cleared: an empty library that vanished, or an unmounted
drive, is worth knowing about before the redownloads fill the disk under it.

**An empty marker is a write cut short, not a swap (2026-12-07).** Both markers used to be
rewritten in place on every connect, so a crash between the truncate and the write left an empty
`.aad_root`, which read as a folder with no marker: a false swap, every record's paths cleared.
`writeRootID` now writes only when the content differs, through a temp file and a rename, and
`readMarkers` reads a marker that is there but empty (`readRootMarker`'s `present`) as no swap;
the connect then writes it whole. A missing marker is still the swap signal. Pinned by
`TestEmptyRootMarkerIsNotASwap` and `TestRootMarkersAreWrittenOnlyWhenTheyChange`.

**Why the signal is a latch and not `Ensure`'s return:** the manual-download endpoints also call
`Ensure`. If the flag came back in the return, one of those calls would swallow the swap — the
orphan library records would never be cleared, and recovery would be left half-done with no
visible error. `Ensure` sets `pendingSwap`; only `ConsumeRootSwap`, called on the verification
pass, clears it.

Three properties that fell out for free and are intentional:

- **Moving the library AND re-pointing the config** (`completed_anime_path` to the new place) is
  **not** a swap: the marker travelled with it, the ids match, nothing is re-downloaded. Placements
  store their paths **relative to the library root**
  ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md)), so every placed torrent keeps
  its files. qBittorrent keeps its own save path, which the user changes there (or through
  `qbittorrent_path_map`).
- **First boot / upgrade from a version without a marker** is not a swap: with no reference id
  there is nothing to compare, and adopting the folder as-is is the only safe reading — the
  alternative would wipe the records of a healthy library.
- **It is edge-triggered:** `Ensure` reports the swap once and already rewrites the marker, so the
  next pass is back to normal.

**The exception to [#29](029-startup-reconciliation-keys-off-empty-librarypaths.md):**
`clearLibraryPathsAfterRootSwap` zeros `LibraryPaths` — exactly what #29 forbids. The prohibition
still holds for a missing file: what it protects is the deliberate deletion of **one** episode from
the library, which a `Stat` check every pass would resurrect forever. A root swap is a different
event: the entire folder the records point at is gone, and detection fires **once per swap** — it
never becomes #29's resurrection loop.

**Download roots (see [#154](154-several-download-roots-each-placement-records-its.md)):** the
marker and the moved-library rule cover the library and the placements in it (no `RootPath`). A
placement in another download root stores that root's absolute path; when the user moves such a
root and edits `download_roots`, `followMovedRoots` re-points it by its `RootName` once its old
folder is gone, and only when the torrent's files are at the new folder (`placedFilesAt`); without
them the torrent waits. There is no swap marker per root yet.

**Don't "fix" by:** removing the fallback read of `<library>/.torrents/.aad_root` because "the app
never uses `.torrents` any more" (every upgraded install would see a false swap, see above);
returning the flag from `Ensure` instead of the latch; replacing the markers with inode comparison
(`syscall.Stat_t.Ino` does not exist on Windows); treating a marker-read error as "it vanished" (a
permission failure would start wiping library records — that is why `readRootID` only swallows
`IsNotExist`); cleaning `LibraryPaths` on every pass instead of only on a swap (that really would be
the #29 violation); re-adding the placed torrents on a swap (that is the re-download #139 rules
out); reading a library folder that isn't there as a swap (the latch would outlive the drive's
return, see the #276 amendment below).

**Amendment (see [#211](211-a-finished-animes-creditless-openings-and-endings.md)):** a swap also drops the `op_ed.json` records released into the vanished
library (`forgetReleasedOPED`), the way it clears `TorrentReleased`: their files went with it, and
a released record would otherwise read as "taken" forever. Only placements in the library (not on
another download root, not Kept), and each placement is forgotten first, deleting nothing: with no
record, the orphan sweep would delete same-named files in the folder that replaced the library.

**Amendment (2026-12-07): the markers never create the library folder.** `writeRootID` used to
`MkdirAll` the folder it wrote into, so connecting to a library whose drive wasn't mounted created
the library under the empty mount point, on the system disk. It now writes only into a folder that
exists. Two changes keep that from reading as a swap: `writeRootMarkers` writes the library's marker
first and records its id in the data folder only once the library holds it (an id recorded without
its marker would read as a swap as soon as the folder appears), and `checkSwap` writes the markers
on every pass when they differ, so a first run whose library didn't exist at the connect is marked
on the pass that finds it (no write when they already match, #225). A library on record that was
gone was still a swap then, and the pass's writable check (`files.CheckWritable`,
[#26](026-the-hardlink-probe-runs-on-every-verification-pass.md)) still created it before it
connected; both ended with #276, below.

**Amendment (see [#276](276-a-library-on-record-that-is-missing-stops-the.md)): a missing library
folder is no swap, and the check never creates a library on record.** A library on record
(`download_root.id` in the data folder) whose folder is missing stops the check before it connects
(`files.CheckWritable` with `create` false, `files.ErrLibraryMissing`): it is no longer created
under an empty mount point, and `library_missing` goes out once from the check
(`trackLibraryGone`), not from a swap. `readMarkers` reads a library folder that isn't there
as no swap, with nothing to write. Before, a connect while the drive was away (at start, a download
by hand) latched a swap that waited, the check stopping, until the first check after the drive came
back consumed it and cleared the records of a library that came back whole. What still holds: a
folder at the path **without** the marker is a swap, reported once. That is the user creating the
folder or saving the Library Folder setting (`ProbeWritable` creates it), another folder taking the
library's place, or a library that is the mount point itself, left as an empty folder. Pinned by
`TestVanishedLibraryComesBackWithoutASwap` and `TestVanishedLibraryRecreatedEmptyIsHeld`.

**Amendment (see [#284](284-every-path-that-adds-a-torrent-into-the-library.md)): no other path
adds a torrent into a missing library either.** The search queue's worker and the download actions (the manual
downloads, Find again, Get now, Download now, the review accept, OP/ED, Redownload missing files)
used to connect and add torrents while the library on record was missing, so qBittorrent created
the folder under the empty mount point and the next check read it as this swap. They now run the
check's gate first (`daemon.LibraryReady`) and add nothing, and so connect to nothing, while it
refuses. A torrent already in qBittorrent when the drive goes is held by qBittorrent's poll
(`guardStaging`, #284), and a qBittorrent that can write the library's mount point recreates the
folder at its next write, before the poll sees it gone: that folder, without the marker, is held,
not read as a swap ([#290](290-a-library-folder-that-isnt-the-library-on-record.md)). The latch's reason above still holds:
with the library there, those paths still call `Ensure`, and only the check consumes the swap.

**Amendment (see [#285](285-a-config-save-creates-the-library-only-when-it.md)):** "saving the
Library Folder setting (`ProbeWritable` creates it)" above is now a save that **sets** the library:
a new path, or none on record. A save of any other setting with the drive away no longer creates the
library on the system disk, so it no longer causes this swap; creating the folder by hand, or with
the picker's New folder, still does, once.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** a swap is no longer acted on by itself. A folder at the library's
path without the recorded marker (or with another library's) is **held**: the check's gate refuses
it, the poll stops the torrents in it, and `Ensure` neither latches the swap nor writes the recorded
id into it. Measured on qBittorrent 5.3.0, a qBittorrent that can write the mount point recreates
the library within a second of the drive going, and that folder read as a swap cleared every
record's paths. The swap is latched only by the user's word: **Use as new library** (POST
`/library/adopt`, `library adopt --yes`), or a settings save that sets a new library path; then
"What a swap does" above holds as written. The detection (the pair, the legacy fallback, the empty
marker) is unchanged.
