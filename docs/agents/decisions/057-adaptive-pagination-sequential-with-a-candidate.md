# 57. Adaptive pagination: sequential, with a candidate floor, no per-anime budget

**Location:** `nyaa/nyaa.go` — `fetchSearchPages`, `listRows` (`nyaa/rows.go`), `parsePagesWith`, `enoughCandidates`, `SetMaxSearchPages`/`ActiveMaxSearchPages`; `files/filemanager.go` — `Config.MaxSearchPages`, `ApplyNyaaSettings`.

**What it looks like:** one pagination helper used by the three searches (`ScrapNyaa`, `ScrapNyaaForAnime`, `ScrapNyaaForMovie` — at the time of this decision there were four, `ScrapNyaaForBatch` and `ScrapNyaaForMultipleEpisodes` later fused into `ScrapNyaaForAnime`), which descends page by page **sequentially** while it has fewer than 3 accepted candidates, with a configurable ceiling.

**Why it's right:**

**(a) Page 2 was fetched ALWAYS.** On searches that resolve on page 1 — most of them — that was a wasted fetch. That saving is what pays for the 5-page ceiling without raising average traffic: a fixed ceiling of 5 would cost a burst of fetches per pass against nyaa.si, where 429/Cloudflare is expected.

**(b) Floor of accepted candidates, not of rows.** Nyaa returns ordered by seeders desc, so past a handful of candidates the next page only brings a worse option; 3 already gives the ranking a choice. An **empty** page also ends it: it means the query is over, and insisting up to the ceiling would be a guaranteed useless fetch.

**(c) Sequential, no parallel burst.** The plan called for 2-3 concurrent "when it actually needs to descend". Left out on purpose: each page is only asked for because the previous was not enough (parallelizing would require asking for pages that might not be needed, undoing (a)), the gain is only latency on a rare path, and a parallel burst is exactly what causes 429/Cloudflare — the problem the rest of the decision avoids. With no client throttle, this is the worst place to add concurrency.

**(d) Batch and movie entered the same path.** Both used to read only page 1 with a direct `httpGet`, without going through `fetchNyaaPage` — they did not paginate and **did not appear in the log**. Now they use the same helper and get the page log with it.

**(e) There is NO per-anime per-pass fetch budget.** The plan asked for one, so an unsolvable anime would not burn the ceiling every pass. Measured: the worst case is a search that never meets the floor and goes to 5 pages, ~2.3x today's fetches, and **only** on an anime that finds nothing — once per Nyaa category that is on, since each
category runs its own descent and an anime that finds nothing walks them all
([#180](180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)). The budget would require per-anime state crossing `nyaaSearcher` and nyaa's exported functions — plumbing out of proportion to the risk. If the traffic bothers, the shortest path is lowering `max_search_pages`.

**Amendment (see [#135](135-the-nyaa-request-gap-is-one-global-slot-held.md)):** "with no client
throttle" in (c) no longer holds when `nyaa_request_delay_seconds` is set: `fetchNyaaPage` then
waits for a global slot before every request. The pagination rules (a), (b), (d), (e) and the
reason for staying sequential still hold; the gap is applied in `fetchNyaaPage`, not in this
helper. With the default `0` there is still no throttle.

**Amended 2026-11-29:** a scope carrying stored rows (`Scope.WithOffline`, the daily sweep's
rematch) fetches no page: every stored row goes through the scrape at once, so there is no
descent and no floor ([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)).

**Don't "fix" by:**
- Fetching pages 1..N in parallel "to make it faster" (see (a) and (c)).
- Swapping the floor for "always fetch the ceiling" (see (a)).
- Keeping descending after an empty page (see (b)).

**Amendment (see [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** an anime whose
filters refuse most rows reaches the worst case too: the floor counts only rows a filter accepts
(the seeders range aside, since the pages come sorted by seeders), so such a search can go to
`max_search_pages` in each category it walks. Accepted: those rows are not candidates, and stopping
early would hide the ones a filter takes further down.

**Amendment (see [#278](278-the-found-files-online-search-keeps-the-singles-of.md)):** the found
files' search counts only its packs toward the floor: the singles of the files' episodes it keeps
would otherwise end the descent before the packs it read without them.
