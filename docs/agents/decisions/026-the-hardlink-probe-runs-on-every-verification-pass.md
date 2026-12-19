# 26. Every verification pass probes that the library is writable, not just the config save, and a full disk passes

**Location:** `internal/daemon/verification.go` — the `files.CheckWritable` gate right after
the incomplete-config check (`LibraryReady` in `library_gate.go`, shared with every path that adds
a torrent since [#284](284-every-path-that-adds-a-torrent-into-the-library.md)), which creates a
missing library folder only on a first run
([#276](276-a-library-on-record-that-is-missing-stops-the.md)) (cause `errCauseLibraryUnwritable`, pass error `library_unwritable`), and the
`files.CheckIncompleteFolder` gate after it (`ProbeWritable` and `ProbeIncompleteFolder` until
[#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)); `internal/files/probe.go` — `ProbeWritable`,
`ProbeIncompleteFolder`, the `isDiskFull` case in both; `internal/api/endpoint_config.go` —
`PUT /config` probes each download root, and the library when it sets it ([#285](285-a-config-save-creates-the-library-only-when-it.md)), with `ProbeWritable`. Pinned by
`TestProbeIncompleteFolder`, `TestIsDiskFull`, `TestPassErrorCode`.

**Reverses** what this entry said until 2026-11-27: the gate was a hardlink probe
(`Librarian.ProbePath`, a file written under `<library>/.torrents` and linked in place), because
hardlink mode needed the download folder and the library on one filesystem that supports
hardlinks. Hardlink mode is gone ([#21](021-embedded-torrent-client-hardlink-into-library.md)):
qBittorrent writes every torrent straight into the library, so the only thing left to check is
that the library can be written to. exFAT, FAT32 and SMB/NFS shares without hardlinks all work
now, and the pass error `library` (no hardlink support) is gone.

**What it looks like:** every pass writes and removes a probe file in the library, duplicating a
validation `PUT /config` already does.

**Why it's right:** the endpoint only covers configs saved through the API. `docker/entrypoint.sh`
writes `config.json` straight from environment variables, and a library can turn read-only after
the save (a remount, a permission change, a NAS share gone read-only). Without the gate the pass
would add torrents that qBittorrent can't write, and the web UI would show a healthy daemon and an
empty library. The probe aborts the pass instead of warning: downloading what can't land only
fails later, torrent by torrent. Cost: one small file written and removed per `check_interval`,
nothing next to the AniList and Nyaa requests in the same pass. The message is the one
`PUT /config` returns.

**A full disk passes.** A probe write refused because the disk is full is a reachable library:
`checkRootBudgetSpace` already refuses the downloads, and aborting the pass would skip the cleanup
that frees space ([#48](048-max-episodes-per-anime-never-limited-batches-the.md)). Every other
failure aborts. The incomplete folder's probe follows the same rule
([#141](141-staged-downloads-are-copied-into-the-library-while.md)).

**Amendment (see [#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)):** the gate still runs on every pass and still aborts it,
but it writes its probe file only the first time it checks a folder after the daemon starts and
then once a day (`files.CheckWritable`, `files.CheckIncompleteFolder`, `reprobeEvery`). In between
it asks the system with `access(2)` (`files.CanWriteDir`), which catches a read-only remount or a
permission change without writing. When the system says no, it probes for real, for the precise
error. A pass no longer writes to the library's disk, or wakes it up, every `check_interval`.
The limit, accepted: `access(2)` reads permissions as the client sees them, so a share its server
made read-only (an SMB mount, say) passes the checks in between, and passes add torrents qBittorrent
can't write, for up to `reprobeEvery` (24 h), until the next real probe. On Windows, where the
system's answer is only "it exists", every check still probes for real.
`PUT /config` still probes for real (`ProbeWritable`, `ProbeIncompleteFolder`). Pinned by
`TestCheckWritable_ProbesNowAndThen`.

**Amendment (see [#276](276-a-library-on-record-that-is-missing-stops-the.md)):** the gate no longer
creates a missing library once one is on record (`download_root.id` in the data folder,
`TorrentBackend.LibraryOnRecord`). Missing then, it is a drive that isn't mounted, and creating it
put the library on the system disk under the empty mount point, which the connect read as a swap.
The gate stops the pass with `library_unwritable` and `files.ErrLibraryMissing`'s message, and
`library_missing` goes out once. A first run (no id on record) still creates it, and so does
`PUT /config` (`ProbeWritable` is unchanged). `CheckWritable` takes `create` for this. Pinned by
`TestCheckWritable_NeverCreatesALibraryOnRecord`, `TestCheckWritable_CreatesTheLibraryOnTheFirstRun`
and `TestAnimeVerification_MissingLibraryOnRecordStopsTheCheck`.

**Don't "fix" by:**
- Removing the gate because "the endpoint already validates it" (it does not, for configs written
  by the entrypoint or a library that changed since).
- Downgrading it to a warning that lets the pass continue.
- Treating a full disk as unwritable: the pass that frees space would never run.
- Bringing back a hardlink probe: nothing links any more.
- Skipping the check between real probes: the `access(2)` answer in between is what still catches a
  read-only remount or a permission change on a local disk. The cache is only of the last real
  probe's time, by path, so a new folder in the config is probed for real at its first check.
- Probing for real on every check again: see [#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md).
- Creating a missing library in the gate whatever is on record: see [#276](276-a-library-on-record-that-is-missing-stops-the.md).
- A second, lighter library check for the paths outside the pass: they run this same gate, see
  [#284](284-every-path-that-adds-a-torrent-into-the-library.md).

**Amendment (see [#284](284-every-path-that-adds-a-torrent-into-the-library.md)):** the gate is
no longer the pass's alone. It lives in `daemon.LibraryReady` (`library_gate.go`), which the pass
runs, and so does every path that adds a torrent into the library: the search queue's worker and
the user's download actions, which were the other way a torrent reached a library qBittorrent
can't write, or one whose drive was away. A refused action answers 409 `LIBRARY_UNAVAILABLE`;
the worker waits. What still holds: the probe file now and then, `access(2)` in between, a full
disk passing, and the abort of the pass.

**Amendment (see [#285](285-a-config-save-creates-the-library-only-when-it.md)):** "`PUT /config`
still probes for real" holds only when the save sets the library (a new path, or no library on
record): then `ProbeWritable` creates it and writes its probe. A save that leaves a library on
record as it is runs `CheckWritable(…, false)`, the check's own test without creation, and a
missing library doesn't refuse it; one that can't be written to still does.

**Amendment (see [#285](285-a-config-save-creates-the-library-only-when-it.md)):** "`PUT /config` probes each download root" now holds for a root
the save adds or moves, and for one on record that is there. A download folder or the incomplete
folder left at its saved path that is missing (its drive away) is neither probed nor refused, and
not created.
