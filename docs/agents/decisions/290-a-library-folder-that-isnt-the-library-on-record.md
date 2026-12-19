# 290. A library folder that isn't the library on record is held until the user makes it the new library, never swapped on its own

**Location:** `internal/torrents/qbittorrent.go` — `readMarkers` (its `markersForeign` state),
`checkSwap` and `Ensure`'s connect (neither latches nor marks a foreign folder), `LibraryForeign`,
`AdoptLibrary`, `libraryAway` (read by `guardStaging`, `stopError` and `applyPlacement`);
`internal/torrents/placement.go` — `missingFolder(library, libraryAway)`;
`internal/daemon/library_gate.go` — `LibraryReady` (refuses with `torrents.ErrLibraryNotOnRecord`),
`AdoptLibrary`, `LibraryAway` (read by `PlacedFolderGone`); `internal/daemon/verification.go` —
the check's stop, pass error `library_not_on_record` (`passerror.go`), the `library_missing` alert's
text (`health.go`, `libraryGoneItem`); `internal/api/endpoint_library.go` — POST `/library/adopt`;
`internal/api/endpoint_config.go` — a save that sets a new library path adopts it;
`cmd/cli/library.go` — `library adopt --yes`; the Status page's **Use as new library**
(`routes/Status.svelte`). Pinned by `TestRootSwapIsHeldUntilTheUserAdoptsIt`,
`TestAnotherLibrarysMarkerIsHeld`, `TestVanishedLibraryRecreatedEmptyIsHeld`
(`rootmarker_test.go`), `TestQBit_ReplacedLibraryIsHeldOnTheNextPass`,
`TestQBit_TorrentInAForeignLibraryIsHeld` (`qbittorrent_test.go`), the "there but not the library
on record" case of `TestLibraryReady_IsTheChecksGate` and `TestAdoptLibrary`
(`library_gate_test.go`), `TestAnimeVerification_LibraryNotOnRecordIsHeldUntilAdopted`,
`TestHandleLibraryAdopt`, `TestUpdateConfig_ANewLibraryPathIsAdopted`,
`Status.adoptLibrary.test.ts`, and against a real qBittorrent by phase 3 of
`TestQBitLiveLibraryDriveAway`.

**What it looks like:** the library's marker pair ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md))
exists to notice a replaced library and clear the records' library paths. Now a folder found
without the marker clears nothing: the check stops, downloads are refused, and the app waits for a
button press, though the marker has told it everything it can know.

**Why it's right:** the marker can't tell *why* it is gone, and one of the reasons destroys data.
Measured on qBittorrent 5.3.0 (2026-12-10, the live test's containers): a qBittorrent whose user
can write the folder above the library (a mount point it owns, root in a container) recreates the
library at the next write of a downloading torrent, within a second of the drive going, before any
poll sees it gone. The folder it makes is empty but for its partial files. Read as a swap, the next
check cleared every record's library paths, raised `library_missing`, and went on downloading into
the system disk under the empty mount point; when the drive came back, the records no longer knew
their files. A library the user replaced on purpose (an emptied folder, a new disk at the same
mount point) and qBittorrent's folder look the same from the marker. The user chose (2026-12-10)
to hold both until they say which: "Hold until I confirm".

- **Held like a missing library.** `readMarkers` reports a folder that is there, with an id on
  record, carrying no marker or another library's, as `markersForeign`. The gate (`LibraryReady`)
  refuses it with the folder named, the likely cause and the way out, so the check stops before it
  connects (pass error `library_not_on_record`, `library_missing` once with its own text) and every
  download action gets 409 `LIBRARY_UNAVAILABLE`, as for a missing library
  ([#276](276-a-library-on-record-that-is-missing-stops-the.md),
  [#284](284-every-path-that-adds-a-torrent-into-the-library.md)). qBittorrent's poll counts the
  library as away (`libraryAway`): the torrents in it are stopped and started again once the
  library on record is back. Downloads shows no "File not found" for them (`LibraryAway`).
- **Nothing marks it on its own.** `Ensure` neither latches the swap nor writes the recorded id into
  a foreign folder (it used to, "so the swap is reported once"): marked, the folder would pass the
  gate on the next check and the torrents would run in it.
- **The user's word.** **Use as new library** on the Status page (offered only for this pass error,
  behind a confirmation that says to mount the drive instead if that is the cause), `nyaanchiver
  library adopt --yes`, or POST `/library/adopt`: the folder must be there and writable; it is
  marked with the recorded id and the swap latched, and a check starts, which clears the old
  library's paths as #34 describes. A folder that isn't held answers 409 `LIBRARY_NOT_HELD`. The
  finished torrents the poll stopped while the folder was held stay stopped (their files were in
  the old library; restarted, they would download everything again), and show "File not found"
  until the user picks Redownload missing files
  ([#139](139-a-direct-mode-file-deleted-outside-the-app-is.md)); unfinished ones go on downloading
  into the new library (`TestQBit_AdoptingAHeldLibraryLeavesItsFinishedTorrentsStopped`).
- **A new library path in Settings is the user's word too.** A full config save that changes
  `completed_anime_path` adopts the new folder when it isn't the library on record, as a new path
  always replaced the library. Without that, the path the user just picked would be held as not
  theirs. A save that leaves the path as it is adopts nothing.
- **A marker that can't be read is not foreign** (`LibraryForeign`): holding a library for a
  permissions glitch would stop the check for nothing, as #34 already refuses to swap on one.

**Limits, accepted:**
- A user who replaces the library on purpose at the same path presses one button (or runs one
  command) before the app downloads again.
- A Docker setup whose entrypoint writes a new `completed_anime_path` into config.json, with an id
  on record, is held until adopted: that write isn't a settings save.
- qBittorrent's recreated folder stays on the system disk under the mount point until the drive is
  mounted over it (or the user deletes it). The torrents that wrote there before the poll stopped
  them left their partial files in it.

**Don't "fix" by:**
- Latching the swap, or marking the folder, when `Ensure` finds it foreign: that is the data loss
  this entry exists for.
- Telling qBittorrent's folder from a replaced library by its contents or its filesystem: an empty
  folder is both, and filesystem ids change when a USB drive is plugged in again.
- Offering the adoption for a missing library: mounting the drive is the way back, and there is no
  folder to adopt.
- Adopting from `Ensure`'s callers (the manual downloads, the books check, a config save that only
  changes the seeding settings): only the user's word adopts.
