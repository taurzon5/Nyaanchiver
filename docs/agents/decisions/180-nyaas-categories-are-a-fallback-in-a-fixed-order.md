# 180. Nyaa's categories are a fallback in a fixed order, one search per category

**Location:** `internal/nyaa/categories.go` — `Sections`, `Scopes`, `Normalized`, `Scope`,
`searchURL`, `filterTrustedOnly`; `internal/nyaa/nyaa.go` — the three scrapes take a `Scope` and
fill `TorrentResult.Category`; `internal/daemon/search.go` — `categoryFallback` (`run`, `found`),
`fallbackFor`, `searchNyaaWithVariants` (returns whether Nyaa answered), `searchSingleEpisodeIn`;
`internal/daemon/preview.go` — `previewInSections`, `previewQueryInSections`;
`internal/daemon/queues.go` — `searchSections`, `queueSearcherFor`, `animeSearcher`,
`animeFallback`; `internal/files` — `Config.NyaaSections`, `DownloadQueue.NyaaSections`;
`internal/api/endpoint_config.go` — the `PUT /config` check; `internal/api/endpoint_queue_sections.go`
— `PUT`/`DELETE /queues/{id}/nyaa-sections`; `cmd/cli/queues_categories.go` — `queues categories`;
the Config page's and the Priorities page's `NyaaSectionsEditor`. Tests:
`TestCategoryFallback_OnlyWhenEarlierCategoriesFoundNothing`,
`TestCategoryFallback_StopsWhenNyaaDidNotAnswer`,
`TestCategoryFallback_DeadOrOversizedReleasesAreNothing`,
`TestSearchSingleEpisode_FailedPrimaryQueryHoldsTheLaterCategories`,
`TestSearchSections_QueueOwnOrGlobal`,
`TestQueueSearcher_SearchesTheQueuesCategoriesInOrder`,
`TestScrapNyaa_ScopeSetsCategoryAndUploaderFilter`, `TestSections_*`,
`TestUpdateConfig_NyaaSections`, `TestQueues_NyaaSections`, `TestQueuesCommandsHitTheirEndpoints`,
the `NyaaSectionsEditor` and `Priorities` component tests.

**What it looks like:**
- the categories are a list in `config.json`, but its order means nothing: the search always tries
  English-translated, then Non-English-translated, then Raw;
- a category is searched only when the earlier ones found **nothing**, so with English and Raw on,
  a better raw is never seen while any English release the pass could take exists;
- "nothing" already applies the pass's seeders floor and size ceilings, which the daemon applies
  again later;
- one request (and page descent) per category, when `c=1_0` would ask for every category at once;
- Nyaa failing for English stops the search there instead of trying the next category;
- Nyaa's fourth anime category, Anime Music Video (`1_1`), is not offered at all;
- the default queue has no categories of its own; it is the global setting.

**Why it's right:** the user decided on 2026-11-27 (the download procurement spec, step 1) that
Nyaa's categories become settings with trusted-only, global and per queue, that the default stays
as before and the rest don't overwhelm, and, asked how several combine, chose **fallback in
order**: a later category searched only when the earlier ones found nothing.

- **The fallback.** The ranking can't read subtitles yet (step 6 and the filters of step 5 will),
  so letting categories compete would let a raw beat an English release on resolution or seeders
  and leave the user with no subtitles. The fallback keeps every anime with English releases on
  exactly the choice and the traffic it had: one English search. The extra categories only run for
  what English doesn't have, which is what they are for (old or niche anime). The order is fixed,
  and the list a set, so `config set` and the UI can't reorder something that has no order.
- **"Nothing" is nothing the pass can take.** A category whose rows all sit below `min_seeders` or
  above the size ceiling of their kind (`max_batch_torrent_size_gb` for a pack,
  `max_episode_torrent_size_gb` otherwise) found nothing (`fallbackFor`). The other categories are
  for old and niche anime, and those are the ones whose English releases have died: counting dead
  rows as "found" would stop the walk at the exact case it exists for. The check repeats the
  filters the daemon runs later ([#54](054-seeders-floor-unreadable-seeders-are-discarded.md),
  `filterSearchResults`, `partitionSearchResults`) instead of moving the walk after them, because
  those run at four places with different ceilings and the walk is one place for all of them. It
  doesn't repeat the coverage and season checks of the pack path. When no category found
  anything, the first rows still come back, so the report says what the filters cut
  ([#100](100-an-empty-per-episode-search-waits-before-repeating.md)).
- **A hand pick counts any row.** The manual episode download and the single-episode picker
  ignore the size and seeder limits ([#160](160-a-manual-episode-download-ignores-the-size-and.md)),
  so their walk stops at any row (`anyRow`): English releases the limits cut stay on offer instead
  of being replaced by raws. The whole-title picker keeps the pass's filters, as it does #160's.
- **Above the title variants.** A category runs every title variant (and an episode's offset and
  split-entry fallbacks) before the next category starts. With the loops the other way round, a
  raw found under the romaji title would win over an English release found under the English one.
- **No answer is not "nothing".** If a query of a category errored on every title variant (an
  episode's own number, its offset query or its split-entry query), the later categories wait for
  the next search: taking a raw because Nyaa timed out on English would download the wrong release
  for good.
- **One search per category, not `c=1_0`.** Measured on 27 Nov 2026 (sources.md, "The anime
  categories"): the parent buries the small categories under English seeders, with **0** raw rows
  in its first 225 for Frieren, Dandadan and The Apothecary Diaries; the August subtitle spec found
  the same for `1_3`. A parent request would only pay when the whole result fits one page, and
  with the fallback the first category usually ends the search anyway.
- **`f=2` is trusted only.** Nyaa's filter select is 0 No filter, 1 No remakes, 2 Trusted only,
  checked against the row classes; sources.md had 1 and 2 swapped until this change.
- **No Anime Music Video.** `1_1` holds creditless OP/EDs, trailers, a TV special and mis-filed
  episodes and packs. The user chose to give OP/EDs a section of the app of their own, like books
  and OST, rather than an option of the anime search.
- **The default queue is the global setting**, as its ranking is config.json's priorities
  ([#164](164-download-queues-search-in-their-order-and-rank.md)). A queue with
  `nyaa_sections` set in `queues.json` (the Priorities page's **Its own Nyaa categories**, `PUT
  /queues/{id}/nyaa-sections`, `queues categories set`) searches those; a queue without follows
  `config.json`. The API refuses the default queue rather than writing the global setting through
  it, so the global one has one writer per path (`PUT /config`, `config set`).
  `Scopes` drops a name it doesn't know, so a hand edit can't break a search.
- **An empty list is English.** `PUT /config` decodes into a zero `Config`, so a tab older than the
  field sends no categories; refusing that would break its save. `Normalized` reads none as
  English and `PUT /config` saves the normalized value.

**Amended 2026-11-29:** a check matches the stored daily sweep instead of Nyaa
([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)), and there **only the first
category** is judged (`categoryFallback.run` with `offline`): "English found nothing" in a day (or a
month) of stored uploads is not "nothing on Nyaa", and a raw uploaded that day would beat an older
English release for good. The fallback to the later categories runs in the search queue's online
search ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)), as before. A queue whose
first category is raw judges raws offline.

**Don't "fix" by:**
- Searching every category each time and ranking them together: a raw or a release in another
  language would beat English ones the user can read, and every search would cost one request per
  category.
- Honoring the list's order as the fallback order: the user chose a fixed order; an order would
  need its own UI and `config set` can't show it.
- Swapping the per-category searches for one `c=1_0` search filtered by the row's category link:
  the small categories never reach the pages the descent reads.
- Walking the categories inside each title variant: see "Above the title variants".
- Moving on to the next category when Nyaa errored: see "No answer is not nothing".
- Counting any row as "found", or moving the walk after the daemon's filters: see "Nothing is
  nothing the pass can take".
- Adding `1_1` back as a category: OP/EDs get their own section.
- Giving the default queue `nyaa_sections` in `queues.json`: it would shadow `config.json`'s, which
  the Config page and `config set` write.

**Amendment (see #172):** "nothing" also leaves out unsure rows (a name one word off the title): a
category stops the walk only on a **sure** row the pass can take, and the hand-pick walk (`anyRow`)
on any sure row. The unsure rows of every category walked come along for review
(`categoryFallback.found`/`run`). So when English-translated has only an unsure row and a later
category a sure one, the later one downloads and the English row is held until that episode is no
longer missing; before #172 that English row was no match at all, so the outcome is the same as it
was, plus a review entry while it lasts.

**Amendment (see [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** the walk counts only what the anime's filters accept as "found something": a category whose releases they all refuse sends the search on.
**Amendment (see [#211](211-a-finished-animes-creditless-openings-and-endings.md)):** OP/EDs are no longer a section apart: they became a per-anime
option whose own search reads `c=1_0`, the whole anime section (Anime Music Video included, where
the standalone creditless releases sit), page 1 only. The episode searches keep this entry's rule:
one search per category, never `c=1_0`.
**Amendment (see [#269](269-the-found-files-search-ignores-the-download-limits.md)):** the found
files' online search is a second walk that counts any row (`anyRow`), with no anime filters: the
limits say what to download, and matching files already on disk downloads nothing. A category of
huge, dead or filtered releases stops it like any other, and since
[#288](288-the-found-files-online-search-skips-the-release.md) so does one whose packs the ignore
list drops ([raw], [dub]): the found search keeps them.
**Amendment (see [#279](279-the-found-files-category-walk-goes-on-while-a.md)):** the found files'
walk doesn't end at a category that found releases: once that category's `.torrent` files are all
read and none holds a file, the next category is searched, in a later search-queue slot, until one
matches a file or none is left. The check's walk, and this entry's "nothing" for it, are unchanged.
