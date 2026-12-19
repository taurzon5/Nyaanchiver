# 107. source ranks finished series, empty source is web-dl, health bands are 10/50

**Location:** `nyaa/priorities.go` — `sourceFamily` (`finishedSeriesCriteria`,
`SortFinishedSeriesResults` and `sourceCompare` are gone since #195), `healthTierFloors`; `nyaa/nyaa_regex.go` — `[BD]`; `daemon/search.go` —
`rankResults` (formerly `rankSeriesResults`).

**What it looks like:** `source` is in the default `criteria_order` and on the Priorities
screen but `SortTorrentResults` still ignores it. A second function re-sorts the same list
when the anime is FINISHED. Empty source is treated as `web-dl`, unlike codec's empty-tie.
Health bands collapsed from five floors to `{10, 50}`.

**Why it's right:**

(a) The gate is AniList Media.Status, not MediaListStatus. CURRENT/COMPLETED/REPEATING is
the user's watch state. A weekly show the user marked complete is still RELEASING on
AniList until it actually ends; a finished show on a CURRENT list is the backlog case.
nyaa does not import anilist — the daemon passes a bool.

(b) Empty source = web-dl, not a tie. Weekly names (`[SubsPlease] Anime - 07 (1080p)`)
carry no source token. `priorityIndex` would send them to the end (lose to tagged WEB-DL).
codec's "either side empty ⇒ tie" would also tie untagged WEB with tagged BD and throw
the criterion away.

(c) Health before source, resolution before source, in the default order. A lexicographic
sort never consults a later criterion once an earlier one differs, so source-before-health
would pick an 8-seeder BD over an 80-seeder WEB. Bands 10/50 are the split among
min_seeders survivors: 3–9 fragile, 10–49 completes, 50+ the user's connection is the
limit.

(d) No criteria_order migration. LoadConfigs unmarshals over defaults, same as #55.

(e) `[BD]` is the usual anime-pack tag and was invisible to the extractor. Bare `\bTV\b`
matched AniList's `(TV)` format marker in titles.

**Don't "fix" by:** putting source in episodeCriteria "so one sort does both"; gating on
MediaListStatus; auto-migrating criteria_order; treating empty source as a codec-style
tie; putting audio on episodes; auto-replacing a saved WEB episode when a BD appears.

**Amendment (see [#195](195-a-release-is-ranked-by-uncensored-then-resolution.md)):** source now
ranks every release, airing episodes included, and the FINISHED-only second sort
(`SortFinishedSeriesResults`, `finishedSeriesCriteria`) is gone: each source family (BD, WEB, DVD &
TV) has a ranking of its own, and the family decides after uncensored and resolution, **before**
health, which moved inside each family's order. (b) still holds: an empty source is WEB-DL. (c) holds
for resolution only; "health before source" is reversed by the user's choice. (e) holds. The "Don't
fix by" lines about putting source in the episode sort and audio on episodes no longer apply, and
neither does (d) or "auto-migrating criteria_order": the old ranking is migrated into the families
on read, which puts the family before health, by the user's choice.

**Amendment (see [#69](069-codec-now-applies-to-episodes-and-a-name-with-no.md), 2026-12-12):** codec's
empty tie, which (b) and "What it looks like" compare against, is gone: an untagged name ranks as the
codec list's first codec. Source's rule here (empty = `web-dl`) is unchanged.

