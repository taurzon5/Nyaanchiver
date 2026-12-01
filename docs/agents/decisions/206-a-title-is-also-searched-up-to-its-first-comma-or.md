# 206. An anime with no related anime is also searched by its title up to the first comma or colon

**Location:** `internal/nyaa/nyaa.go` — `MainTitleVariants` and `mainTitle` (the cut and the
three-word floor); `internal/daemon/search.go` — `animeNames` (the gate), `matchNames.variants`
(the cut after the other title variants, before the aliases), `matchNames.titleSet` (the cut is
also a title an unsure row is judged against again) and `matchNames.mainTitleCuts`; `internal/anilist/franchise.go` —
`Media.HasRelatedAnime`. `searchAnime` takes the whole `Media` for it, like `searchSingleEpisode`.
Pinned by `TestMainTitleVariants` (`src/tests/unit/nyaa_test.go`), `TestHasRelatedAnime`
(`anilist/franchise_test.go`) and the golden case `space-mercenary-main-title`.

**What it looks like:** a shorter, broader query next to the whole title, which already finds the
anime, and only for some anime. It reads like a duplicate search that only costs a request, with
an arbitrary condition on it.

**Why it's right:** light-novel adaptations carry the whole novel title on AniList, and many groups
name the release by its part before the comma or colon. Reborn as a Space Mercenary (186541,
2026-11-29): AniList's romaji is "Mezametara Saikyou Soubi to Uchuusen-mochi datta node, Ikkodate
Mezashite Youhei to shite Jiyuu ni Ikitai"; Erai-raws posts "Mezametara Saikyou Soubi to
Uchuusenmochi Datta node - 09", and Judas and DKB write "toshite" for "to shite". Nyaa ANDs the
query words, so both romaji variants returned 0 rows, and the anime saw only the groups that write
the whole English title (ToonsHub, VARYG, AnoZu, Yameii): 7 candidates an episode, none HEVC. The
cut "mezametara saikyou soubi to uchuusenmochi datta node" returned 63 rows, Erai-raws, Judas and
DKB among them: 12 candidates an episode.

Where the cut is searched it is also one of the titles an unsure row is judged against again
(`matchNames.titleSet`), which is what lets [#207](207-a-parenthesized-group-before-the-marker-that-is-one.md)
recognize "(Reborn as a Space Mercenary)" in Judas' two-title name as the anime's own.

The gate: a row is judged against the query that brought it (`titleVerdict`), so a row that holds
every word of the cut matches **outright**, not as unsure ([#172](172-a-close-but-unsure-name-is-held-for-review.md)).
For a sequel or side story "<Base>: <Arc>" whose season isn't known, the prequel's "[Group] <Base>
- 05" has no season marker, passes the season filter, and would download as this entry's episode
5. An anime with no related anime (no prequel, sequel, side story, spinoff, alternative, parent or
summary that is an anime; its source novel and manga don't count) shares its main title with no
other entry, so the cut can only bring its own releases. 186541's relations are its novel
(ADAPTATION) and its manga (ALTERNATIVE): it qualifies. A movie search never uses the cut.

Every variant is searched and ranked together ([#76](076-searchnyaawithvariants-stops-at-the-first-variant.md));
the cut comes after the other title variants, so the variant order (which copy of a release two
variants both bring is kept) is unchanged for every anime that already matched. The cost is one
more search request per qualifying title.

**Don't "fix" by:**
- Searching the cut for every anime. The matcher takes its rows outright, and a related entry's
  episodes would download (above). A related anime's short-named releases are left to the aliases
  ([#173](173-an-anime-s-aliases-are-searched-last-and-matched.md)) and the review list.
- Moving the cut into `GenerateSearchTitleVariants`. It has no relations to decide with, and every
  caller of it (the pass, the picker, the sweep's offline search) would get the cut ungated.
- Dropping the three-word floor. "Mushoku Tensei: Isekai Ittara Honki Dasu" would search "mushoku
  tensei", every season and spinoff.
- Cutting at a colon with no space after it. "Re:Zero kara Hajimeru Isekai Seikatsu" would search
  "re".
- Cutting at the last separator instead of the first. The groups shorten to the main title.
- Counting a relation of unknown format as a source. Unknown is treated as an anime: the safe side.
