# 207. A parenthesized group before the marker that is one of the anime's titles is dropped for a second look

**Location:** `internal/nyaa/nyaa_unsure.go` — `TitleSet.Verdict` and `TitleSet.withoutTitleGroup`;
`internal/daemon/search.go` — `matchNames.titleSet` (through `matchNames.mainTitleCuts`), which adds the main-title cuts of
[#206](206-a-title-is-also-searched-up-to-its-first-comma-or.md) to the titles where they are
searched. Pinned by `TestTitleSetDropsAParenthesizedNameBeforeTheMarker`
(`nyaa/nyaa_unsure_test.go`).

**What it looks like:** a special case in the unsure re-judge that throws part of the release name
away, while [#171](171-a-name-with-no-episode-marker-gets-a-second.md) and the cut at
the marker ([#18](018-extracttitletokens-truncates-the-torrent-name-at.md)) go out of their way
never to drop title words that sit before the marker.

**Why it's right:** Judas names a show with both titles before the marker: "[Judas] Mezametara
Saikyou Soubi to Uchuusenmochi Datta node, Ikkodate Mezashite Youhei toshite Jiyuu ni Ikitai
(Reborn as a Space Mercenary) - S01E09 [1080p][HEVC x265 10bit]…". The five English words dilute the
romaji's Jaccard under the 0.4 bar, and Judas' "toshite" for AniList's "to shite" fails the
whole-romaji check too, so the release was only unsure and held for review: the pass took DKB, the
same encode without the English and a quarter of the seeders (186541, 2026-11-30). The
alternative titles AFTER the marker are already tried one at a time
([#75](075-truncation-at-the-marker-is-the-first-attempt-of.md)); before the marker they were not.

The group is dropped only when it is, on its own, one of the anime's titles (here the English title
cut at its colon). That proves the name carries two names of this anime, so the rest is the other
name. A group that names nothing of the anime stays: "[X] Kimetsu no Yaiba (Hashira Geiko-hen) - 05"
keeps its arc subtitle, and a bare "Kimetsu no Yaiba" never takes the arc's episodes (the trap
#171 avoids by keeping title groups in their segment). It runs only in `TitleSet.Verdict`, the
second look an unsure row gets ([#172](172-a-close-but-unsure-name-is-held-for-review.md)): a
name the scraper already took or dropped is untouched.

**Don't "fix" by:**
- Dropping every parenthesized group before the marker. An arc's or a season's subtitle in
  parentheses is a different entry; without it the base title matches outright.
- Moving it into `titleMatchesQuery`. It has only the query, not the anime's other titles, so it
  can't tell the two-title name from an arc subtitle.
- Leaving the main-title cuts out of `titleSet`. Judas' English is the cut "Reborn as a Space
  Mercenary", not the whole English title, so the group wouldn't be recognized.
