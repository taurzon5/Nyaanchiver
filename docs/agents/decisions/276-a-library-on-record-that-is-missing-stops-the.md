# 276. A library on record that is missing stops the check, and is neither created nor a swap

**Location:** `internal/daemon/verification.go` — the library gate of `AnimeVerification`
(`LibraryReady` in `library_gate.go`: `files.CheckWritable(…, !LibraryOnRecord())`, shared with
every path that adds a torrent since [#284](284-every-path-that-adds-a-torrent-into-the-library.md);
`trackLibraryGone`);
`internal/files/probe.go` — `CheckWritable`'s `create`, `ensureLibrary`, `ErrLibraryMissing`;
`internal/torrents/backend.go` — `TorrentBackend.LibraryOnRecord` (`QBitBackend.LibraryOnRecord`
in `qbittorrent.go`, `FakeBackend.LibraryRecorded`); `internal/torrents/qbittorrent.go` —
`readMarkers`' first lines; `internal/daemon/health.go` — `trackLibraryGone`,
`libraryGoneItem`; `internal/notifications/state.go` — `AlertState.LibraryGone`. Pinned by
`TestCheckWritable_NeverCreatesALibraryOnRecord`, `TestCheckWritable_CreatesTheLibraryOnTheFirstRun`
(`internal/files/checkwritable_test.go`), `TestAnimeVerification_FirstRunCreatesTheLibrary`,
`TestAnimeVerification_MissingLibraryOnRecordStopsTheCheck` (`internal/daemon/verification_test.go`),
`TestTrackLibraryGone_OncePerAbsence` (`internal/daemon/health_test.go`),
`TestVanishedLibraryComesBackWithoutASwap`, `TestVanishedLibraryRecreatedEmptyIsHeld`,
`TestMissingLibraryIsMarkedOnceItAppearsWithoutASwap`, `TestUnreadableRecordedIdCountsAsOnRecord`
(`internal/torrents/rootmarker_test.go`).

**What it looks like:** the check creates a missing library folder on a first run but refuses to on
every later one, and asks the torrent backend (`LibraryOnRecord`) before a file-system check. A
library folder that vanished, the textbook case for the swap of
[#34](034-a-download-folder-swap-is-detected-by-a-dual.md), is not a swap. A config save that sets
the library (`ProbeWritable`, [#285](285-a-config-save-creates-the-library-only-when-it.md)) and
the folder picker (`POST /folders`,
[#224](224-the-folder-picker-lists-the-daemons-whole-file.md)) still create it.

**Why it's right:** the library usually sits on a second drive, say `/mnt/media/Anime`. With the
drive not mounted, `/mnt/media` is an empty folder on the system disk. The check used to create
the library there (`MkdirAll`, [#26](026-the-hardlink-probe-runs-on-every-verification-pass.md)).
The connect then found a library with no marker: a swap. Every record's library paths were
cleared, and the downloads filled the system disk under the mount point. The markers stopped
creating the folder on 2026-12-07 (#34); the check still did.

- **On record = the data folder holds `download_root.id`.** The id is recorded only once the
  library holds its marker (`writeRootMarkers`), so it means "this library was there before". A
  library folder missing then is a drive that isn't mounted or a folder moved away. The check stops
  with the `library_unwritable` pass error before it connects, reads the records, clears anything
  or downloads. Its message (`ErrLibraryMissing`) says the folder is missing, asks whether its
  drive is mounted, and says that creating the folder starts a new, empty library there (until
  #285 it also offered "saving the Library Folder setting again", which no longer creates it). The web UI's Status banner keeps the `library_unwritable` code and shows the
  message under Technical details. Its sentence, and the `check_failing` alert's
  (`passErrorSentence`, which fell to "the check did not finish. See the log" for this code until
  2026-12-09), say the library folder "is missing or cannot be written to" and to check that its
  drive is mounted.
- **The first run still creates it.** With no id on record (a fresh install, a Docker entrypoint's
  `config.json`, an upgrade from before the markers), the check creates the library as before.
- **An explicit user action still creates it.** A config save that sets the library (a new path,
  or none on record: `ProbeWritable` in `PUT /config`, #285) and the folder picker are the user
  asking for that folder. The next check then finds a
  folder without the marker: that is the swap of #34, and the records of the old library go once.
- **An id it can't read counts as on record.** Wrongly creating the library is the harm this
  guards against; wrongly stopping costs a check and a log line.
- **A missing library folder is no swap.** `readMarkers` returns "no swap, nothing to write"
  when the library folder isn't there. Without that, a connect while the drive is away (at start,
  which often runs before the drive mounts, or for a download by hand) latched a swap. The latch
  waited, since the check stops, and the first check after the drive came back consumed it and
  cleared every record of a library that came back whole. The swap is a folder found **without**
  its marker; the drive back with its marker is no swap.
- **The user is told once.** `library_missing` used to go out on the swap, which no longer
  happens while the folder is gone. `trackLibraryGone` sends it on the first check that stops on
  the missing library, and re-arms when a check finds the library again. The edge lives in
  `notification_state` like every state alert
  ([#127](127-a-state-alert-fires-on-the-edge-and-remembers-it.md)), so a restart doesn't repeat
  it. `check_failing` still counts these checks like any other failure.

**Limits, accepted:**

- A library that **is** the mount point (`/mnt/media` itself) still exists when the drive is away,
  as an empty folder: that is still read as a swap (#34). Pick a folder inside the drive, as for
  the incomplete folder ([#141](141-staged-downloads-are-copied-into-the-library-while.md)).
- A Docker setup that changes `completed_anime_path` to a folder that doesn't exist yet, with an id
  on record, stops the check until the folder is created (a settings save no longer creates it: the
  path the entrypoint wrote reads as unchanged, #285).

**Don't "fix" by:**
- Creating the missing library in the check again "so the pass can run": that is the bug.
- Treating a missing folder as a swap again: the latch outlives the drive's return and clears the
  records of a library that came back whole.
- Refusing to create the library when no id is on record: a fresh install and a Docker entrypoint's
  config would never start.
- Firing `library_missing` on every check that stops: one push per `check_interval` (#127).
- Reading the id file in `daemon` or `files`: its name and format belong to `torrents`, and
  `torrents` doesn't import `files`; the backend answers and the daemon passes `create` down.

**Amendment (see [#284](284-every-path-that-adds-a-torrent-into-the-library.md)):** the limit
"only the check is gated" no longer holds. The check's gate moved into `LibraryReady`
(`library_gate.go`), and every other path that adds a torrent into the library runs it first: the
search queue's worker (anime and OP/ED searches, the found files' adoptions), Download, Redownload,
Replace, Find again, Get now, Download now, the review accept, Get OP/ED and Redownload missing
files. A user action is refused with 409 `LIBRARY_UNAVAILABLE` and the gate's message, before it
deletes anything; the worker leaves its entries due, charged nothing, and logs once. What still
holds: only the check sends `library_missing`; through the gate only a first run creates the
library, and an explicit user action (a config save that sets it, the folder picker) still does. A torrent
already in qBittorrent when the drive goes is stopped by qBittorrent's poll and started again once
the library is back, except a finished one qBittorrent had already stopped (#284). A qBittorrent
that can write the library's mount point recreates the library before the poll sees it gone
(measured, #284); that folder, without the marker, is held as well
([#290](290-a-library-folder-that-isnt-the-library-on-record.md)).

**Amendment (see [#285](285-a-config-save-creates-the-library-only-when-it.md)):** the limit
"`PUT /config` probes the library on every full save" no longer holds. A full save creates the
library only when it sets it (a new path, or no library on record); otherwise it checks the library
as the check does, never creating it, and a missing one doesn't refuse the save, so a setting
changed while the drive is away neither creates the library on the system disk nor fails. Saving the
same Library Folder again is no longer a way back: creating the folder is.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** "the folder found later without its marker is the swap" no
longer clears anything on its own: such a folder is held like a missing library (the check stops,
downloads are refused, the poll stops its torrents) until the user makes it the new library. The way
back for a library gone for good is creating the folder **and** confirming it (**Use as new
library**), or setting another path in Settings.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** a library that is the mount point itself, found empty, is no longer "read as a swap": with
no marker it is held until the user adopts it.
