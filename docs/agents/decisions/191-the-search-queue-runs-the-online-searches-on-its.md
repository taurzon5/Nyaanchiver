# 191. The search queue runs the online searches on its own worker, one anime per slot of a budget

**Location:** `internal/daemon/searchqueue.go` — `observeQueue`, `eligibleEpisodes`,
`queueMissWait`, `searchSpacing`, `openShare`, `nextSearchSlot`, `dueEntry`,
`applySearchResult`, `queueErrorWait`, `runSearchQueueWorker`, `searchQueueStep`,
`runQueuedSearch`, `searchOneAnime`,
`rememberAnimes`; `internal/files/search_queue.go` — `SearchQueueStore`, `SearchQueueState`,
`SearchQueueEntry`; `internal/files/procurement.go` — `SearchWindow`, `PeriodStart`,
`PeriodLength`, `Config.SearchOpen`, `Config.ValidateProcurement`; `internal/daemon/verification.go`
— the observations and `observeQueue` after the anime loop; `internal/api/endpoint_procurement.go`
— `GET /search-queue`; `cmd/cli/sweep.go` — `search-queue`. Tests: `TestObserveQueueJoiningRules`,
`TestNextSearchSlot`, `TestQueueMissWait`, `TestDueEntryFollowsTheDownloadQueues`,
`TestApplySearchResult`, `TestCheckRefusedDuringAQueuedSearchIsRemembered`, `TestSearchWindowOpen`,
`TestValidateProcurementFillsTheDefaults`, `TestSweepAndSearchQueueStatus`.

**What it looks like:**
- there are two "queues": the download queues the user makes (`queues.json`, decisions/164) and
  this search queue (`search_queue.json`), unrelated;
- the queue's worker searches while no check runs, one anime at a time, every few minutes, and
  takes `verificationMu` itself;
- one search in the budget is a whole anime's online search, however many requests it takes;
- an episode joins only `search_queue_after_hours` (24) after it aired, but one with no airing date
  joins at once;
- the worker searches only anime a check has seen since the start (it has no anime list of its own);
- a found release downloads at once, never waiting for the queue;
- the worker writes the new episodes and held releases, never deletes anything;
- a 0 budget, queue delay or airing wait saved through `PUT /config` becomes its default;
- the oldest entry isn't always next: the first download queue's anime go first.

**Why it's right:** the user decided on 2026-11-27 and 2026-11-29 (the download procurement spec,
step 2): the per-anime search moves into a queue running **200 searches a day, spread evenly**,
with the budget, its period and time windows settings; it holds back **searches only** ("queue is
not meant for downloads but searching on nyaa"); an episode the sweep hasn't brought joins **1 day
after it aired**; the queue has **its own worker**, one search every period/budget, not spent in the
regular check, never overlapping one; **one search is one anime's whole online search**; an anime
whose search leaves an episode missing waits with
[#100](100-an-empty-per-episode-search-waits-before-repeating.md)'s backoff, now **per anime** (1 h,
doubling to 24 h, reset when the search finds any of the episodes it was for).

- **Spread over the open hours.** The spacing is the period's open time over the budget: 432 s for
  200 a day with no window, 108 s with a 6-hour window. The budget left counts the searches since
  the start of the calendar period (the day, the week from Monday, the month, the year).
- **No airing date joins at once.** AniList keeps no `airingAt` for old episodes: they are backlog.
- **The last check's anime.** The search needs the list entry (title, episodes, progress, the
  account's status). The check has it, so the worker uses the check's snapshot; after a restart the
  first check comes before any search.
- **A search that couldn't run costs nothing.** qBittorrent down or `episodes.json` unreadable stops
  a queued search before any Nyaa request: it doesn't count against the budget or the spacing, and
  the entry waits 30 minutes (`queueErrorWait`, the sweep's own retry wait) so the next anime goes
  first instead of the same one taking every slot. A search whose result the queue can't save (a
  full disk) leaves its entry due: the worker then waits `queueErrorWait` itself (`stillDue`,
  2026-12-07) instead of running the same whole search a second later, back to back.
- **Only the queue's episodes.** A search returns every episode still missing, one that aired an
  hour ago included; the entry keeps only those past `search_queue_after_hours`, the others are the
  next sweep's. The backoff resets when the search found any of the episodes the entry was for.
- **Rechecks the blacklist.** The snapshot is the last check's; blacklisting or removing an anime
  takes it out of the queue at once, and the worker reads the blacklist again before each search
  ([decisions/155](155-the-apps-blacklist-stops-checking-and-downloading.md)).
- **An episode entry leaves with its anime,** when a check that read every list no longer tracks
  it. A check that couldn't read an account's list (or the download custom lists) keeps the episode
  entries of the anime it didn't see ([#43](043-an-animes-identity-is-mediaid-status-is-a-per.md)).
  The OP/ED entries are `observeOPED`'s, which waits for the same complete read.
- **Never deletes.** Pruning and the status rules compare every saved episode against what one pass
  checked (`handleSavedEpisodes`): a single anime's search would delete the rest of the library, the
  same reason `DownloadStandaloneAnime` doesn't.
- **A 0 is the default** for the budget, `search_queue_after_hours` and `airing_wait_hours`, like
  an empty `nyaa_sections`: `PUT /config` writes the whole body, and a body from before the setting
  sends none; a 0 delay would queue every new episode at once. So both are at least 1.
- **The download queues' order holds** ([#164](164-download-queues-search-in-their-order-and-rank.md)):
  of the entries whose wait is over, the first download queue's are searched first, oldest first
  within one (`dueEntry`).

**Don't "fix" by:**
- spending the budget inside the check: the user chose a worker of its own, and a check every
  `check_interval` would bunch the searches;
- counting Nyaa requests instead of anime: a search's request count depends on its titles,
  categories and pages, and the user chose the anime;
- letting the queue hold a found download back: the procurement spec dropped that option;
- running `handleSavedEpisodes` after a queued search;
- giving a new anime's or an undated episode's entry the 1-day wait;
- counting a search that never reached Nyaa against the budget, or leaving its entry due at once.

**Amendment (see [#211](211-a-finished-animes-creditless-openings-and-endings.md)):** a second kind of entry, reason `op_ed`: one search for a finished
anime's creditless openings and endings, joined after a check by `observeOPED` (not
`observeQueue`, which leaves it alone), searched after every episode entry, one search of the
budget, a week's wait when nothing is found. An anime can hold both kinds at once, so the readers
of the episode entry filter on the reason.

**Amendment (see [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)):** the worker also
matches the files found on disk to their torrents. What costs no search (a torrent the user named,
the stored sweeps, candidates already searched) runs on any step; an anime's online search for its
found files takes a slot only when no entry is due, and counts against the budget and the spacing
like a queued search (`spendSearchSlot`). It holds `verificationMu` only while it adopts.

**Amendment (see [#232](232-a-book-titles-missing-volumes-are-picked-by-the.md)):** the queue
also holds book titles' entries (`SearchReasonBook`), after the anime entries and before the OP/ED
ones. The shared worker runs them only with `book_search_queue`, and a books worker can run them from
a daily budget of its own (`book_search_budget`).

**Amendment (see [#279](279-the-found-files-category-walk-goes-on-while-a.md)):** an anime's online
search for its found files can take up to one slot per Nyaa category: when the torrents of the
categories searched so far match none of its files, the next category is searched in a later slot,
counted against the budget and the spacing like the first. Its files matched in the first category,
it costs the one slot it always did.

**Amendment (see [#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)):** and one more
slot per walked category when files of an episode its searches didn't ask for join it later, each
counted like the others; never a search outside a slot.

**Amendment (see [#284](284-every-path-that-adds-a-torrent-into-the-library.md)):** a search the
library gate refuses is not "a search that couldn't run". While the library on record is missing or
not writable, `searchQueueStep` leaves the anime and OP/ED entries due, charged nothing and
without `queueErrorWait`, and looks again within a minute; a library that goes between that look and
the search leaves its entry the same way (`heldForLibrary`). The found files' steps wait too, the
ones that cost no search included, and an adoption checks again after its wait for a check. Book
entries still run. A drive away
for a day would otherwise push every entry back each half hour for nothing that ran. The 30-minute
wait still holds for every other reason a search can't run.
