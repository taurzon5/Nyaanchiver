# 190. A check matches the stored daily sweep, not Nyaa, through the searches' own scrapers

**Location:** `internal/nyaa/rows.go` — `Row`, `listRows`, `rowFromSelection`, `Offline`,
`Scope.WithOffline`, `ReadListing`, `listingURL`; `internal/nyaa/nyaa.go` — `fetchSearchPages`
(a scope with stored rows reads no page), the three scrapes judging `Row`s;
`internal/nyaa/name_cache.go` — `partsOf`; `internal/files/sweeps.go` — `SweepStore` (`Save`,
`Last`, `Recent`, `All`), `SweepRun`; `internal/daemon/sweep.go` — `RunSweep`,
`runSweepScheduler`, `sweepDue`, `sweepCategories`, `sweepRows`, `RequestSweep`, `KickCheck`;
`internal/daemon/sweep_match.go` — `checkRows`, `offlineSearcher`; `internal/daemon/search.go` —
`categoryFallback.offline`; `internal/daemon/verification.go` — the `offline` switch;
`internal/daemon/loop.go` — the scheduler, the worker and `checkKick`;
`internal/api/endpoint_procurement.go` — `GET`/`POST /sweep`; `cmd/cli/sweep.go` — `sweep`.
Tests: `TestReadListingStopsAtTheLastUploadRead`, `TestReadListingFailsWholeOnAPageError`,
`TestOfflineScopeJudgesStoredRows`, `BenchmarkOfflineAnimeSearch`, `TestRunSweepReadsSinceTheLastOne`,
`TestRunSweepStoresNothingWhenNyaaIsDown`, `TestSweepDue`, `TestCheckMatchesTheSweepOffline`, `TestOfflineSearchJudgesOnlyTheFirstCategory`,
`TestSweepStoreRecentAndKeep`, `TestSweepAndSearchQueueStatus`.

**What it looks like:**
- the check (every `check_interval`) searches Nyaa for nothing: each anime's searches judge rows
  the app read hours ago;
- a search over stored rows ignores its query: every stored row of the category goes through the
  scrape, and the scrape's own title check does the matching, which is a lot of work per row;
- the scrapes no longer read `goquery` rows: every page is first turned into `Row`s;
- a cache of release names' tokens grows with every name the app reads;
- the sweep reads only the first Nyaa category of each sections setting, not every category on;
- the sweep reads **every** upload since the last one, newest first, and remembers the newest id
  per category, instead of "yesterday from 00:00 to 24:00";
- a sweep that read no category stores nothing, one that read some stores those and leaves the
  failed category's point where it was;
- the check matches the **last day's** sweeps, not only the newest, and the sweeps are kept a month;
- with no sweep store (the tests, a debug run) the check searches Nyaa as before.

**Why it's right:** the user chose on 2026-11-23 and confirmed on 2026-11-27 (the download
procurement spec, step 2) to stop searching every anime on every check: an episode that never
shows up kept its anime searched 144 times a day. Once a day the app reads the uploads (about 2–3
pages for English-translated, about 5 requests across the three categories, measured 2026-11-29)
and matches them against the tracked anime with today's matching. The build details were settled
with the user on 2026-11-29: the plain listing is not cut at 1000 results (page 100 answered with
uploads 39 days back), so the 30-day catch-up reads it; sweeps are kept a month (`sweep_keep_days`);
the last sweep is matched again on every check, offline, so a retry or a loosened filter finds the
day's uploads at once.

- **Through the scrapes themselves.** `ScrapNyaa`, `ScrapNyaaForAnime` and `ScrapNyaaForMovie`
  hold every rule of a match (ignore list, batch or not, title verdict with the unsure band, season,
  part, episode, movie markers, the pack size ceiling). A second matcher for the sweep would drift
  from them; a scope carrying stored rows (`Scope.WithOffline`) runs the same code over them. Online
  Nyaa's search narrows the rows by the query before the scrape judges them; offline the scrape
  judges them all. The scrape's title check is the strict one, so the result is the same rows.
- **The name cache.** The title check's cost is tokenizing the release name (regexes), which
  doesn't depend on the query. Over a 30-day catch-up (about 10 000 rows) one anime's search took
  790 ms; with each name worked out once (`partsOf`) it takes 11 ms (`BenchmarkOfflineAnimeSearch`).
  The cache starts over past 50 000 names, which costs one round of tokenizing.
- **Since the last upload read.** A newest-id point is gapless whatever the sweep hour, and a
  catch-up is the same read going further back (bounded by `sweep_catch_up_days`). A read that
  fails part way is thrown away: storing what it read would move the point past uploads never read.
- **A row read twice is skipped.** An upload that arrives mid-read pushes every row down a page,
  so the next page starts with rows already read: `ReadListing` keeps only ids below the lowest it
  read (`TestReadListingSkipsARowPushedOntoTheNextPage`).
- **Two wider windows.** An anime the app hasn't seen is matched
  against every stored sweep ([#194](194-an-anime-the-app-hasnt-seen-gets-a-local-look.md)); an
  airing anime with `airing_pick: "wait"` against the sweeps of the last two days plus the wait
  ([#192](192-an-airing-episodes-wait-is-measured-from-when-its.md)).
- **The last day's sweeps.** A sweep run by hand (`POST /sweep`) on top of the scheduled one reads
  only the uploads since; matching just the newest would hide the day's.
- **A pack's page is still opened** when its name has no range (`PackFileRange`): the spec's "open a
  page only when needed".

- **Only the first category offline.** The category fallback
  ([#180](180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)) needs "nothing on Nyaa" before
  it takes a raw; stored rows can't say that, so the later categories wait for the queue's online
  search. So the sweep reads only the first category of each sections setting (the global one and
  each queue's own, `sweepCategories`): a later category's listing would never be judged.
- **Seeders as they were read.** A stored row keeps the seeders the sweep read (decisions/054's
  floor and decisions/055's health band judge those): an upload read minutes after it went up can
  fail `min_seeders` until the queue searches the episode a day later, and a month-old row in a new
  anime's local look can pass on seeders it no longer has, which `dropStalledTorrents` catches.
  Accepted: re-reading the seeders would be the per-anime request the sweep removes.

**Don't "fix" by:**
- matching the stored rows with a matcher of the sweep's own: it drifts from the scrapes;
- reading the listing with a query, or a search sorted by seeders: searches stop at 1000 results;
- storing a partial read, or advancing the newest id of a category that failed;
- dropping the name cache: every check pays the regexes for every name, every title, every anime;
- walking the later categories over stored rows: see "Only the first category offline";
- making the check search online "when the sweep found nothing": that is the search queue's job
  ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)), and doing it in the check is the
  144 searches a day this replaced.

**Amendment (see [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)):** one reader of the stored rows judges them with the anime's `TitleSet` and
not through the scrapers' predicates: Found files' `sweepCandidates`, which only picks the uploads
whose `.torrent` files are read; a match is decided by exact lengths and piece hashes, so a row the
scrapers would judge differently costs one `.torrent` read at most and never a wrong download.

**Amendment (2026-12-02, see [#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)):** the sweeps are rows of the `sweeps` table of
`state.db`, keyed by their unix seconds, no longer files in `sweeps/`; the first start imports the
folder's files and renames each `<seconds>.json.migrated`. Still kept `sweep_keep_days`.

**Amendment (see [#232](232-a-book-titles-missing-volumes-are-picked-by-the.md)):** with books on
and `book_sweep_literature`, the sweep also reads English Literature (`literature-english`, `3_1`).
Its rows are stored with that category. The anime side never reads them: `sweepRows`,
`allSweepRows` and the found files' `sweepCandidates` keep the anime categories only (`animeRows`),
so they neither match nor move a pool's `from`. The book check matches them for the followed
titles, through the same `nyaa.ParseBookRows`/`MatchBookCandidates` as the online search.

**Amendment (see [#291](291-the-daily-book-scan-judges-each-sweep-once-and.md)):** the sweep reads English Literature also when `book_daily_scan` is on,
with `book_sweep_literature` off. The daily scan judges those stored rows once per sweep, in the
book check, for titles nobody follows too: it reads each row's name with `nyaa.ParseBookRelease`
(its own skip reasons for bundles, videos and audiobooks, so the page can say why) and matches an
unfollowed title strictly. The followed titles' offline match still goes through
`ParseBookRows`/`MatchBookCandidates`.
