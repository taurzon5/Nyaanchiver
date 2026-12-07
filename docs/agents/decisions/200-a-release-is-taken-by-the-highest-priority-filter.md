# 200. A release is taken by the highest-priority filter of the anime's lists that accepts it, and nothing they all refuse is taken

**Location:** `internal/files/filters.go` — `Filter`, `ValueSet`, `NamePatterns`, `Range`,
`Validate`, `FilterStore` (`filters.json`); `internal/daemon/filters.go` — `filtersFor`,
`animeFilters` (`judge`/`judgeFor`, `refuses`, `apply`, `counts`), `episodesCovered`, `loadFilters`,
`AnimeListsAndFilters`, `DropListFromFilters`, `SetStandaloneSource`; `internal/daemon/queues.go` —
`queueSearcherFor`; `internal/daemon/search.go` — `categoryFallback.counts`, `nyaaSearcher.filters`,
`dropStats.ByFilters`; `internal/nyaa/categories.go` — `Scope.WithCounts`, `Scope.floorCount`;
`internal/daemon/episodes.go` — the `apply` calls in `processAnimeEpisodes` (the three searches and
the unsure rows held for review); `internal/daemon/findagain.go` — the `apply` calls in
`findEpisodeNow` and `FindAgainAnimeNow`, `packsKeepTheirEpisodes` (test `TestPacksKeepTheirEpisodes`); `internal/daemon/report.go` — `IssueFilteredOut`; `internal/daemon/preview.go` —
`filterGroups`; `internal/daemon/debug.go` — `logFilterVerdicts`; `internal/api/endpoint_filters.go`;
`src/cmd/cli/filters.go`; the web UI's `routes/Filters.svelte`, `components/AnimeFiltersPanel.svelte`,
the picker's chips. Tests: `TestFilters_*`, `TestProcessAnimeEpisodes_FiltersRefuseEverything`,
`TestProcessAnimeEpisodes_PackKeepsItsEpisodesOverAHigherTierSingle`,
`TestProcessAnimeEpisodes_HoldsOnlyWhatAFilterTakes`, `TestFilters_UnreadableStoreKeepsTheLastGoodRead`,
`TestFilters_FloorIgnoresTheSeedersRange`,
`TestScrapNyaaForAnime_RowsTheFiltersRefuseDoNotStopPagination`, `TestFilter_Validate`,
`TestFilters_CreateSaveForAnimeAndDelete`, `TestFiltersCommandsHitTheirEndpoints`, the Filters
component and smoke tests.

**What it looks like:**
- a filter **refuses**: an anime with filters downloads nothing when no release passes, though
  Nyaa has releases (the report says `filtered_out`, with the field that refused the most);
- the ranking (#195) orders releases only inside one filter: a 720p release of a priority-20 filter
  beats a 1080p of a priority-10 filter;
- a pack that covers the window keeps every episode, even one whose own release a higher-priority
  filter takes;
- a filters, lists or added-by-hand file that can't be read is not "no filter": the last good read
  stays;
- the search judges rows by the filters before the daemon does, and a row they refuse still comes
  back;
- a hand pick ignores the filters entirely, and an anime in no list is not filtered at all.

**Why it's right:** the release-filters spec (2026-11-23, §4–§5, decided rows 1, 7, 8) and the
procurement spec, steps 5 and 6: "several filters with priorities, autobrr-style: a release is taken
by the highest-priority filter that accepts it"; "filter priority first ... the queue's ranking
orders only the releases the same filter accepted" (measured on six shows before deciding: the two
methods differ only where filters and ranking disagree, and then the filter wins). The user chose
on 2026-11-29 every field the release parser reads (bitrate left out), the "when the name doesn't
say" menu now (#201), waiting (`accept_after`) later with step 7, and that an anime in no list
downloads as today.

- **Fields.** Every field set must pass and an empty one matches anything; a list field passes
  with one of Match (all of it with logic `all`) and none of Except, Except winning (autobrr's rules);
  release groups take `*`/`?` wildcards, release names wildcards or Go regex. `other` reads tags a
  name or row always states (uncensored, repack/version, batch, trusted, remake). Size per episode
  divides a pack by the range in its name; an unknown range is "not stated" (#201).
- **Tiers.** `apply` keeps what a filter accepts and sorts it by the best accepting filter's
  priority, stably, so the ranking's order holds inside a tier. **A pack keeps its episodes**: the
  2026-11-23 plan let an episode's own higher-tier release take it from its pack, but the pack is
  still added for its other episodes with every file, so that episode downloaded twice and its file
  kept the pack from ever being cleaned up (#074). Asked on 2026-11-29, the user chose "prefer pack
  over single".
- **Where it runs.** On the three search results of `processAnimeEpisodes` (the anime search, the
  per-episode search, the movie), after the ranking and before the size and seeders limits, so the
  report's cascade (#081) names the stage that emptied the list. In the search, as a `Scope` check
  that only decides what counts toward the pagination floor: #080's trap, a page of rows no filter
  takes must not end the descent. The seeders range stays out of that count: the pages come sorted
  by seeders, so a row refused for too few has no better one further down (#080). The category walk
  (#180) also counts only accepted rows as "found something", in the pass and in the picker. Debug
  mirrors all of it (#058) and logs each verdict. The unsure rows held for review (#172) go through
  the filters too: an anime with filters holds only what one of them takes (the user's choice).
- **The picker** lists every candidate grouped by the filter that takes it, best first, the ones no
  filter takes last with the field that refused them, all selectable: a hand pick overrides the
  filters as it overrides the size and seeder limits (#160). It groups before it cuts the list to
  eight, so the release the best filter takes doesn't fall off for ranking ninth.
- **A read that fails keeps the last good one** (`loadFilters`, `loadLists`, `standaloneIDs`): with
  nothing read, an anime would download unfiltered for a check, the flicker #199 guards against
  (the user's choice). Only before any good read does a failure mean "no filter".
- **Filters live in `filters.json`**, for the lists' reason (#199); a new filter is on no list, so it
  applies to nothing until given one, and a deleted list leaves every filter that named it.
- **The anime added by hand** come in through `SetStandaloneSource`, read when the filters are
  built: `processAnimeEpisodes` has no FileManager.

**Don't "fix" by:**
- Letting the ranking decide across tiers, or putting the tier after a ranking criterion: the user
  decided filter priority first.
- Letting an episode's higher-tier release take it from the pack that covers it: it downloads twice.
- Reading a failed read of a store as "no filter".
- Falling back to an unfiltered release when the filters refuse everything: that is what a filter is
  for; `filtered_out` says why.
- Counting refused rows toward the pagination floor, or dropping them in the scrape.
- Applying the filters to a hand pick or to Accept.
- Filtering an anime that is in no list a filter uses.

**Amendment (see [#208](208-find-again-keeps-the-old-release-until-the-new-one.md), [#209](209-get-now-takes-a-waiting-episode-the-way-the-check.md)):** Find again and Get now apply the filters too, after the
queue's ranking and before its size and seeders limits, as the check does. **A pack keeps its
episodes there as well:** Find again's series search gives each episode the first release that
covers it, so a higher-tier single can take an episode a chosen pack also covers; the pack is added
whole, so `packsKeepTheirEpisodes` moves the episode back to the first chosen pack that covers it
and drops a single left with none. Don't "fix" by letting the single keep it: it downloads twice.

**Amendment (see [#269](269-the-found-files-search-ignores-the-download-limits.md)):** the found
files' online search applies no filter either: the files are on disk already, from whatever release.
