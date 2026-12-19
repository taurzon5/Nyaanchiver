# 289. A stopped torrent is started before qBittorrent rechecks it, never rechecked and then started

**Location:** `internal/torrents/qbittorrent.go` — `startThenRecheck`, used by `guardStaging` (a
torrent restarted once its missing folder is back) and `applyPlacement` (a torrent added stopped
that must be checked first: files already on disk, a redownload); `MovePlacementStaging`, which
sends no recheck of its own for a torrent the poll holds (`stagingGone`): the poll's start and
recheck come next, and a recheck before them would swallow the start. `qbittorrent_fake_test.go` —
`fakeTorrent.stopAfterCheck`, the fake's copy of the measured behavior; the sandbox's mock
(`src/tests/mocks/qbittorrent/mock_server.go`) does the same. Pinned by
`TestQBit_TorrentInTheLibraryWaitsForItAndRestarts` (the torrent must be running after the folder
comes back), the call orders of `TestQBit_TorrentWaitsForItsDownloadRootAndRestarts`,
`TestQBit_RedownloadRechecksAndStarts` and the found-file adoption test, and against a real
qBittorrent by `TestQBitLiveLibraryDriveAway` (`qbittorrent_live_drive_test.go`).

**What it looks like:** the natural order is "check the files, then go": recheck, then start. The
code starts the torrent first and asks for the recheck after, so for a moment qBittorrent runs a
torrent whose data it hasn't checked.

**Why it's right:** measured on qBittorrent 5.3.0 (2026-12-10, the live test's containers): a
recheck of a **stopped** torrent stops it again once the check ends, and a start sent right after
the recheck, while it checks, is lost. A complete torrent ended `stoppedUP`, a damaged one
`stoppedDL` at the checked progress, both stopped for good. Started first, the torrent is running
when the recheck comes; it runs on after the check: the complete one seeds (`stalledUP`), the
damaged one downloads what the check found missing. A `missingFiles` torrent (what qBittorrent
shows after a restart with a file gone, the Redownload missing files case) ran on after either
order. The fake answered every order the same, so the unit tests never saw it: the restart of a
torrent whose incomplete folder, download root or library came back
([#141](141-staged-downloads-are-copied-into-the-library-while.md),
[#154](154-several-download-roots-each-placement-records-its.md),
[#284](284-every-path-that-adds-a-torrent-into-the-library.md)) left it stopped (seen in the live
test), and the check of a found file adopted with its data on disk
([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)), a torrent added stopped at its
metadata, went through the same calls (not measured on that path). The fake now stops a torrent that
was rechecked while stopped and swallows the next start, as qBittorrent does, and so does the
sandbox's mock, which used to start such a torrent once its check ended. Pinned for the move too:
`TestQBit_MovedIncompleteFolderOfAStoppedTorrentRestartsIt`.

The moment between the start and the recheck is two API calls, handled in order by qBittorrent. A
piece written in that moment is checked against its hash like any other, and a peer checks every
piece it gets from the torrent.

**Don't "fix" by:**
- Swapping back to recheck, then start: the torrent stays stopped after the check, on qBittorrent
  5.3.0.
- Waiting for the check to end and starting then: it works, but the poll would have to follow each
  check across polls for what one call order gives at once.
- Trusting the fake for qBittorrent's check-and-start behavior: it had the order wrong, and only the
  live test showed it.
