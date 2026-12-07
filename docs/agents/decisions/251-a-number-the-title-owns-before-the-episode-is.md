# 251. A number the title owns before the episode is never its season, and a number pair is a batch only when it goes up

**Location:** `internal/nyaa/nyaa_regex.go` — `seasonPattern.bareNumber`, `seasonMatch`,
`reTitleNumberBefore`, `reBatchNumberRanges`; `internal/nyaa/nyaa.go` — `ExtractSeason`, `IsBatch`, `hasRisingNumberPair`;
`internal/nyaa/nyaa_match.go` — `firstMarkerIndex`. Pinned by
`TestNyaaModule_TitleNumberBeforeTheEpisodeIsNotASeason`, `TestExtractSeason_TitleNumberBeforeTheEpisode`,
the title-number cases of `TestIsBatch_DetectsBatchTorrents`, `TestNyaaModule_HatarakuS2P2_PartHardFilter`
and `TestNyaaModule_NieRCour2_CourTreatedAsPart` (`src/tests/unit/nyaa_test.go`).

**What it looks like:** the "2 - 07" and "2 EP07" season patterns skip a match when a word like
`No.`, `Level`, `Part` or `Cour`, another number joined by `-`, `/` or `.`, or nothing but the
group tag comes right before the number, and walk on to the next match. The three batch patterns made of two numbers moved out of
`reBatchPatterns` and count only a pair that goes up, scanned by hand instead of with `FindAll`.

**Why it's right:** a number right before ` - NN` is often the title's own, and both readers took it
for something else (review of 2026-12-07):

| Name | Read as | Effect |
|---|---|---|
| `Kaiju No. 8 - 05` | season 8 | every episode dropped: the entry has no season, so only season 1 passes |
| `Akuyaku Reijou Level 99 - 05` | season 99 and a batch `99 - 05` | dropped twice over |
| `Mob Psycho 100 - 05` | a batch `100 - 05` | the episode search drops batches ([#53](053-episode-search-drops-batches-and-movies-and-uses.md)) |
| `Mushoku Tensei - … Part 2 - 01` | season 2 | the first season's second cour dropped all of Erai-raws' releases |
| `22-7 - 05`, `009-1 - 05` | season 7, season 1 | a title made of numbers lost its episodes |
| `[Erai-raws] 86 - 05` | season 86 | the same, for a title that is one number |

- **Skip the match, keep the pattern.** "Machikado Mazoku 2 - 07" and "Hibike! Euphonium 2 - 01 ~ 13"
  ([#83](083-the-pack-names-range-is-the-first-plausible-match.md)) are still season 2: a bare number is the season unless what precedes it says it
  numbers something else. The words are the ones that number the thing they follow; `Part` and
  `Cour` number a part, which `ExtractPart` reads, and a cour was already never a season
  ([#10](010-cour-n-treated-as-part-n-not-as-a-distinct-concept.md)). A season follows a title, so
  a number that opens the name, after the group tag only, is the title. The same skip moves
  `firstMarkerIndex`'s cut past the title's number, so "22-7" keeps both of its numbers for the
  title match ([#250](250-a-title-made-only-of-numbers-is-matched-on-its.md)).
- **A range goes up.** `batchRange` already threw away an inverted pair ([#83](083-the-pack-names-range-is-the-first-plausible-match.md)); `IsBatch`
  now does the same, so `100 - 05` and `99 - 05` are a title number and an episode. A real batch
  range always goes up.
- **The scan starts again at the second number.** `FindAll` doesn't overlap: in Erai-raws' batch
  "Mob Psycho 100 - 01 ~ 12" the falling pair `100 - 01` takes the `01`, and `01 ~ 12` was never
  seen, so the batch went down the episode path as episode 1 (#53's bug). `hasRisingNumberPair`
  restarts just before the second number of a falling pair. Every pattern needs a space or `(`
  before its first number, so the restart can't make #83's junk sub-matches (`021-2022`).
  `batchRange` keeps its own non-overlapping scan: there a missed range ends on the safe path.
- **The trade-off.** A season 2 part 2 entry used to take "Hataraku Maou-sama Part 2 - 01" only
  because the part number happened to equal the season. That name says no season, and a name with
  no season fails a season request, like a name with no part fails a part request ([#8](008-hard-part-filter-nil-part-torrents-rejected-when.md)):
  it can be the first season's part 2, a different anime's episode. Releases that state both
  ("2nd Season Part 2 - 01", "S2 Part 2 - 01") pass, and SubsPlease's continuous numbering goes
  through the offset fallback ([#9](009-prequel-offset-gate-requires-part-2.md)).

**Don't "fix" by:**
- dropping the "2 - 07" pattern: "Machikado Mazoku 2 - 07" names its season that way;
- reading `Part N` as the season again "because season 2 part 2 entries lost releases": the same
  read drops every first-season part 2;
- a cap on the season number instead of the words: "Kaiju No. 8" is a plausible season 8;
- requiring the batch pair to go up only in some of the three patterns: no real range goes down;
- going back to `FindAll` in `IsBatch`: a falling title pair hides the range after it.
