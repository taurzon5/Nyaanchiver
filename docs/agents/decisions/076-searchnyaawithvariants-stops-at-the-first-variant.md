# 76. Every title variant is searched and the results are ranked together

**Location:** `internal/daemon/search.go` — `searchNyaaWithVariants` (its `rank` argument:
`nyaa.SortTorrentResults` for episodes and packs, `nyaa.SortMovieResults` for movies);
`internal/daemon/preview.go` — `previewSearchWithVariants`, the pickers' copy. Pinned by
`TestSearchNyaaWithVariants_SearchesEveryVariant` (`review_test.go`) and the golden set, re-recorded
for it.

**What it looks like:** a search asks Nyaa once per title variant (clean and original romaji and
English, the mixed romaji/English one, the x-less one, the native title, the main-title cut for
an anime with no related anime, the aliases), keeps each
release once (by magnet), and sorts the union by the ranking. It no longer stops at the first variant
with a result: that was this entry's rule until 2026-11-27 (below).

**Why it's right:** the user's choice on 2026-11-27, after the TokyoTosho session's re-measure: "search
across all and then find the best option according to the priority set". #171 made more names match,
and Kousetsu Hyaku Monogatari's romaji variant began matching "[evilbean] Kousetsu Hyaku Monogatari
DVDRip" (0 seeders); the loop stopped there and never reached the English variant, which on master
had found the live "Requiem from the Darkness / …" (8 seeders). Stopping at the first answer makes
the pick depend on which title Nyaa answered first, not on which release is best; ranking the union
removes that.

- **The picks that moved in the golden set** are the ranking's choice over a wider list: Kimetsu
  season 1 takes Judas' Season 1 pack instead of Trix's S01-05 megapack, Your Name takes TekkenQ8's
  BD (brought by the English title), SAO II takes Judas' Season 2 over Netaro's S02.
- **A variant that differs only in case is not asked** (`GenerateSearchTitleVariants` folds case,
  and `withAliasVariants` in `search.go`, shared by the pickers, folds the aliases the same way):
  Nyaa's search ignores case, and "Kousetsu Hyaku Monogatari" after "kousetsu hyaku monogatari"
  returned the same list (measured by the TokyoTosho session). Punctuation is kept apart: it changes
  what Nyaa matches.
- **Sorted again after the union:** each scrape returns its own list sorted, and a non-finished
  series with the default queue isn't sorted again downstream (`rankResults` sorts again only with a
  queue's own ranking), so the union
  must be.
- **The fallbacks still run only when nothing sure was found:** the single-episode offset and
  split-entry searches (#131) are other episode numbers, not other titles.

**What this reverses:** from 2026-08-29 this entry was "`searchNyaaWithVariants` stops at the first
variant that returns any result — measured, and it stays that way". Measured then on the 8 anime of
`scripts/robustness-animes.txt` plus `146065` and `166873`: no anime where a later variant found a
pack the first didn't, and running every variant cost a Nyaa search round per anime per pass for
no gain. Both facts held for the matcher of that time; #171 made the first variant match more, and
a match on a dead release then hid the live one.

**Cost, measured:** the nine golden cases asked Nyaa 23 searches before and 48 after. An anime whose
first variant already found something goes from 1 title searched to 2–5 (3–9 requests counting
pages), for the anime search (every pass,
every anime with an episode missing) and the per-episode search (bounded by #100's backoff). With
`nyaa_request_delay_seconds` at its default of 0 there is no wait between them. This is the traffic
the old rule avoided; the daily sweep and the budgeted search queue (spec step 2) are where it is meant to be
paid for.

**Don't "fix" by:** going back to stopping at the first result (the Kousetsu case), or stopping at the
first live result (the pick would still depend on the variant order, not the ranking).

**Amendment (see [#195](195-a-release-is-ranked-by-uncensored-then-resolution.md)):** movies sort with `nyaa.SortTorrentResults` like everything
else, and the daemon sorts again only with a queue's own ranking (`rankResults`). The golden case
`sao-ii-roman-sequel` now picks KH's SAO II BD pack (re-recorded 2026-11-29); the variant rule is
unchanged.

**Amendment (see [#206](206-a-title-is-also-searched-up-to-its-first-comma-or.md)):** an anime with no
related anime is also searched by each title cut at its first comma or colon, after the other title
variants and before the aliases (`matchNames.variants` in `search.go`, which the pickers share).
Everything above still holds: every variant is searched and the union ranked together.
