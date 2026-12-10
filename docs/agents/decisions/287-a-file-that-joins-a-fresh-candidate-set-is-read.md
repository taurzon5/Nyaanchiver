# 287. A file that joins a fresh candidate set is read against all its candidates, and its episode is searched in each category walked without it, one slot each

**Location:** `internal/daemon/found.go` — `foundCandidates` (`tried` per file, `unreadable`,
`asked`, `forget`, `markTried`, `untriedTargets`, `unasked`, `walk`), `newFoundCandidates`,
`untried`, `matchFoundCandidates`, the `forget` in `foundStep`'s sweep step and the search after
the `unasked` check, `foundCategoriesOn`, `loadFoundCandidates`; `internal/files/found.go` —
`FoundCandidates.Asked`; `found_budget_hint` in `frontend/messages/en.json`. Tests:
`TestFoundStep_ALateFileIsReadAgainstTheCandidatesAlreadyRead`,
`TestFoundStep_ALateFilesEpisodeIsSearchedInASlot`, `TestFoundStep_ARescanRetriesAFailedFile`,
`TestFoundCandidates_WrittenOnlyWhenTheListChanges`.

**What it looks like:**
- which candidates were read is kept per file, not per candidate, so one `.torrent` file is read
  again for every file that joins its anime later;
- a scan of a folder forgets what was read for its files: within the 12 hours they are read again
  against the same candidates, which mostly say what they said before;
- a category the walk is done with is searched again, in a slot of its own, when a file of another
  episode joins, where [#279](279-the-found-files-category-walk-goes-on-while-a.md) searches each
  category once per set;
- the set's row stores, per category, the episode numbers its searches asked for: numbers read from
  names, which [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md) says never decide.

**Why it's right:** found on 2026-12-09 while reviewing the found files (open items of 2026-12-10,
item 4). `tried` was kept per candidate. A file that joined its anime while the set was fresh and
read through (a scan of another folder, Set anime, a new file in a scanned folder) found every
candidate tried and was marked unmatched with no `.torrent` file read for it, though every one was
kept in `nyaa-files/`. A scan of the same folder within 12 hours put its unmatched and failed files
back to waiting, then marked them unmatched at once, while the CLI guide and the Found page said a
scan retries what didn't match. And a file of an episode the set's search never asked for never had
its singles asked for ([#278](278-the-found-files-online-search-keeps-the-singles-of.md)'s known
limit).

- **Read per file, from the kept files.** `tried` maps a file's id to the candidates read against
  it. A candidate is read against every file still unmatched, and a file that joins later is read
  against every candidate, scored against the files it wasn't read against, so its own single comes
  first. A `.torrent` file read once is kept for good (#215), so reading it again costs no request. One
  Nyaa didn't have, or that didn't parse, is `unreadable`: never asked again within the set, for any
  file. So each candidate still costs at most one request per set.
- **A scan retries.** A file back to waiting through a scan or Set anime has `OfflineTried` off,
  and the step that reads the stored sweeps for it first forgets what was read against it. That
  runs on the worker, so the scan's own goroutine never touches the set. A file that failed because
  qBittorrent didn't see its folder is adopted once it does; a file nothing holds is unmatched again,
  after the reads. A whole new search is still Retry's: the set answers for 12 hours, and a scan of
  a big folder must not cost a search per anime.
- **The late file's own singles, one category per slot.** `asked` holds, per category walked, the
  episodes whose singles its searches asked for (`walk`). Once every candidate is read against every
  file, the first walked category, in the walk's order and still on, that didn't ask for a waiting
  file's episode is searched again for those episodes alone: the same anime search, where only the
  packs count toward the pages and the walk (#278). It takes a slot of its own, counted against the
  budget and the spacing (`spendSearchSlot`), every request behind the request gap
  ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)); a step without a slot never
  searches. Its candidates are read in the next steps, and only then is the next walked category
  searched again; after the last one, the walk's own rule applies (#279: unmatched if a torrent of
  the online search matched a file or no category is left, else the next category). A torrent the
  search again brought is the online search's, so its match ends the walk. A movie's search keeps
  its rows whatever the episode: a movie is never searched again for a file's number.
- **Kept across a restart** ([#271](271-an-animes-found-file-candidates-live-in-the-found.md)).
  `asked` is in the set's row (`FoundCandidates.Asked`), written when it changes. A row from before
  has none: its walked categories are searched again once for the episodes of the files waiting
  then. `tried` and `unreadable` stay in memory: after a restart every waiting file is read again
  against every candidate, from the kept files, as before.

**Worst case per anime, one 12-hour set.** C categories on, T title variants (one descent each),
P = `max_search_pages`, N candidates in the set.
- Before: at most C category searches, one slot each, so at most C·T·P search requests, and at most
  N `.torrent` requests. A late file cost nothing, because nothing was read for it.
- After: at most C·(1 + L) category searches, one slot each, where L is how many times files of
  episodes not asked yet joined the anime while its set was fresh (at most the distinct episode
  numbers its files' names give; one folder scanned at once is one), so at most C·(1 + L)·T·P search
  requests. Still at most N `.torrent` requests: a late file reads the kept ones for nothing, and
  only a candidate never read before (a sweep row added since, or one too small for every earlier
  file) costs its one request. A rescan whose files' episodes were asked already costs no search.

**Known limit:** a late file whose torrent was already adopted for the anime's other files matches
it, and fails with "the app already has this torrent": adding a file to an adopted placement isn't
done. It used to be unmatched, which was wrong.

**Don't "fix" by:**
- keeping `tried` per candidate: a file that joins later is unmatched with nothing read for it;
- storing `tried` in the row: it would be written on every step of matching (#271);
- forgetting what was read from the scan itself: the scan runs on its own goroutine, the set is the
  worker's;
- searching a late file's episode with `searchSingleEpisode`, or in a step without a slot: one
  search per file, or a search outside the budget (#191, #278);
- searching every walked category again in one slot: #279's one category per slot;
- searching a movie again for a file's number;
- asking Nyaa again for an `unreadable` candidate within the set;
- running a whole new search on a scan within the 12 hours: that is Retry.
