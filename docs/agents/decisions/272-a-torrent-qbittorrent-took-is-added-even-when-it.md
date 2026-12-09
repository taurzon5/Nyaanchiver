# 272. A torrent qBittorrent took is added, even when it lists it late or the add call breaks on the way back

**Location:** `internal/torrents/qbittorrent.go` — `QBitBackend.add` (its two exits after
`client.add`, `undoMarksLocked`), `listedSoon`, `sameQBitPath`, `qbitListWait`/`qbitListPoll`; `internal/torrents/qbit_client.go` —
`errQBitRefused` (`qbitClient.add`, `qbitAddResult`). Tests:
`TestQBit_AddCountsAnAcceptedTorrentQBittorrentListsLate`, `TestQBit_AddLooksBeforeReportingABrokenCall`,
`TestQBit_AddBelievesARefusal`, `TestQBit_ARefusedAddTakesTheAppsTorrentOnlyForAMagnet`,
`TestQBit_AFailedAddKeepsAnEarlierAddsMarks`, `TestQBit_ABrokenAddTakesATorrentElsewhereOnlyAsItWas`,
`TestSameQBitPath`; the fake's `unlisted`, `addBreak`, `addRefuse` and `addDrop`.

**What it looks like:**
- `Add` returns the hash, with no error, for a torrent qBittorrent never listed in the 10 seconds it
  waited, so the caller records a torrent `Get` doesn't know yet;
- an add call that failed (a 5xx, a timeout) can still return the hash;
- a refusal and a broken call are told apart (`errQBitRefused`), and only a broken call waits.

**Why it's right:** `attemptDownloadWithRetries` reads an error from `Add` as "this release didn't
go in" and adds the next one. Both exits used to report a failure for a torrent qBittorrent had
taken:
- `torrents/add` answers before qBittorrent has the torrent: qBittorrent adds it in the background,
  and a busy one lists it late. After 10 seconds `add` returned "accepted torrent … but never listed
  it".
- A call that breaks on the way back (a timeout, a dropped connection, a 5xx) can come after
  qBittorrent took the torrent.

Either way the check added its next release for the episode, and the first one downloaded in the
app's category with no record naming it. Downloads showed it under its file name, with no anime and
no episode. It took a second copy of the episode into the library (with a short hash in its name,
`planFiles`) and seeded for good. Nothing removes it: the orphan sweep keeps a torrent that is in
qBittorrent. Seen on the user's rc.1 install on 2026-12-08: one check added seven torrents for
Super Psychic Policeman Chojo (AniList 200294), and episode 5 downloaded twice. The record named
the second release (260 MB), and SubsPlease's 1080p (1.3 GB) downloaded with no record.

- **Accepted is added.** After the wait, the hash is returned with a warning. The next sync brings
  the torrent in, and `awaitingStart` (kept) starts a placed one at its metadata. One that never
  shows up is an episode whose torrent is missing: the next check adds it again
  (`handleAlreadySavedEpisode`, "was missing from torrents"). The caller's `Prioritize` fails with
  a warning until then, which the manual paths already accept.
- **A broken call looks before giving up.** `listedSoon` asks qBittorrent for the hash in the
  app's category for up to `qbitListWait`, with its own context: a timed-out add's is spent. Not
  listed means the error stands. Listed where this add asked for it (`sameQBitPath` on the save
  path) is this call's torrent, with its marks. Listed elsewhere is one that was there before, which
  the snapshot hadn't shown yet: a magnet takes it with none of a new torrent's marks, as a refused
  one does, and an upload of files on disk keeps its error, as a refused one does
  ([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)).
- **A refused magnet gets one look.** "Fails.", a failure count or a 409 is qBittorrent saying it
  didn't take the torrent. The one look is there for a torrent it already had in the app's category
  that the backend's snapshot had not shown yet: an accepted add listed late, added again by the next
  check or a manual download. Found, it is taken as `add`'s `present` branch takes one, with none of
  a new torrent's marks.
- **A refused `.torrent` upload gets no look.** `AddMetafile` adopts files on disk, and a torrent
  qBittorrent already had has its own data
  ([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)): the refusal stands.
- **A failed add puts back only its own marks.** `add` sets a new torrent's `awaitingStart` and
  `complete` before the call. An add that fails, or finds a torrent that was there before, restores
  what they were (`undoMarksLocked`) instead of forgetting the hash: an earlier accepted add of the
  same hash, not listed yet, keeps its marks, or its placed torrent would stay stopped at its
  metadata and never fire `onComplete` ([#142](142-qbittorrent-stops-each-placed-torrent-at-its.md)).

**Don't "fix" by:**
- returning an error when the wait runs out "because the caller can't `Get` the torrent": that is
  the duplicate download above;
- removing the torrent by hash after a broken call "to be sure it isn't there": the look can miss a
  torrent qBittorrent adds a moment later, and a hash in another category is the user's torrent,
  whose files the removal would take;
- waiting after a refusal: every refused release would cost the check `qbitListWait`;
- going back to `forgetLocked` on a failed add: it wipes the marks an earlier add of the hash left;
- keeping the marks for a torrent a refused add found: it was there before, so a stopped one would
  be started at its next placement check and a complete one would fire `onComplete` again;
- taking a torrent listed in another category after a broken call: that one is the user's (the
  takeover of one is `add`'s `present` branch, before the call).
