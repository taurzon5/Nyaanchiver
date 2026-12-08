# 246. The placements table is written one row per change, and while it can't be read nothing sweeps a download's folder

**Location:** `internal/torrents/placement.go` — `placementStore.saveLocked(hash)` (one `Put` or
`Delete`), `placementStore.loaded` / `readable`, `placementStore.change` and `markCompleted`;
`internal/torrents/qbittorrent.go` — `FinalizePlacement`, `finalizeStaged` and `applyPlacement`
(through `change`), `PlacementsReadable`; `internal/torrents/fakebackend.go` — the same in
`FakeBackend.FinalizePlacement`; `internal/torrents/backend.go` —
`TorrentBackend.PlacementsReadable`; `internal/daemon/placement.go` — the early return in
`pruneStagingLeftovers`. Pinned by `TestPlacementStore_AnUnreadableTableKeepsTheRowsItCouldNotRead`,
`TestPruneStagingLeftovers_SweepsNothingWhileThePlacementsAreUnreadable` and
`TestQBit_FinishingKeepsAKeptMarkSetWhileItWaited`.

**What it looks like:** the other map stores load their whole map and save their whole map, and
`state.Table.Save` diffs it against the table
([#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)). The placements store is the
only map store that writes the one row a change touched (the folder stores, sweeps and file lists,
write one row at a time for another reason: their records are big), and the backend carries a flag
that only says "the table read at start".

**Why it's right:** a store that can't read its table starts empty, as the stores always did on a
corrupt file. A whole-map save from there makes the table hold exactly that empty map plus what
this run added: every row it could not read is deleted. With the placements that is real loss, and
it repeated (reproduced 2026-12-07): an old `placements.json` that fails to import leaves the import
unmarked, so every start reads the table as failed again, starts empty, and its first save deletes
the previous run's placements. A placement is where a seeding torrent's files are; without it a
removal can't delete the right files and a re-add can't resume into them.

- **One row per change.** Every change to the store touches one hash (register, update, forget,
  Kept, Skipped, reopen, the roots), so `saveLocked(hash)` writes that row or deletes it. A run that
  could not read the table writes what it changed and never deletes what it never read; once the
  table reads again (the broken file moved away, the import done), both runs' rows are there. The
  import keeps a row the table already holds, so this run's rows win over the file's.
- **"No placement" is not "abandoned" while the table is unreadable.** `pruneStagingLeftovers`
  removes a `<hash>` staging folder whose placement is gone; with an unreadable table every
  in-progress download reads that way, and its folder would go an hour later
  ([#141](141-staged-downloads-are-copied-into-the-library-while.md) says the sweep never removes an
  unfinished torrent's folder). So it does nothing while `PlacementsReadable` is false.
  `pruneOrphanPlacements` needs no guard: it walks the placements it knows, which are this run's
  and real.
- **Read-modify-write on the current copy.** `FinalizePlacement` waits up to `moveWait` for
  qBittorrent between reading the placement and marking it `Completed`. It used to write back the
  copy it read, losing a Kept mark set meanwhile (a "keep files" delete), after which the orphan
  sweep deleted the files ([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)). It now
  sets `Completed` on the placement as it is (`change`), as `applyPlacement` sets the planned files.

**Known ceiling:** a run that can't read the table can't see a row an earlier unreadable run wrote
either. If it registers the same hash again (the pass picks the same release), its `Put` replaces
that row, file map and Kept mark included. No regression: the whole-map save deleted that row
anyway. Fixing the file the import trips on (moving the broken `placements.json` away) ends it.

**Don't "fix" by:** going back to `Table.Save` of the whole map "like every other store" (the
repeated wipe above); retrying the read inside the run and swapping the map in (this run's
placements would be lost from memory, and the import error is cached for the process anyway);
sweeping staging folders by "no torrent in qBittorrent" instead of skipping the sweep (a Kept
partial download waiting for its re-add has no torrent either); making `FinalizePlacement` write
the copy it read.

**Amendment (see [#271](271-an-animes-found-file-candidates-live-in-the-found.md)):** the
placements store is no longer the only map store written one row per change: `found_candidates`
writes one anime's row (`Put`) or drops it (`Delete`), so it never rewrites a row that didn't
change and a table it couldn't read is never wiped.
