# 172. A name one word off the title is held for review, never downloaded on its own

**Location:** `internal/nyaa/nyaa_unsure.go` — `MatchVerdict`, `unsureBand`, `activeUnsureBand`,
`titleVerdict`, `TitleSet`, `ReleaseTitle`; the three scrapers keep such rows with
`TorrentResult.Unsure` and count only sure ones toward the pagination floor (`Scope.floorCount`, once `sureCount`);
`internal/daemon/search.go` — `searchNyaaWithVariants`, `rejudgeUnsure`, `splitUnsure`,
`categoryFallback.found`/`run` (Nyaa's categories, #180);
`internal/daemon/review.go` (`heldFor`, `heldFromAnimeSearch`, `packCovers`, `stillMissing`,
`AcceptHeld`) and `episodes.go` (`heldRows`); `internal/files/reviews.go`
(`reviews.json`); `api/endpoint_reviews.go`; CLI `reviews`; the web UI's `routes/Review.svelte` (To review, next to
Blacklist, with the `lib/stores/heldReviews.ts` badge), `components/ReviewList.svelte` and
`components/AnimeReviewPanel.svelte` on the anime page. Pinned by `TestUnsureBandOptions` and
`TestUnsureBandKeepsSureAndFar` (`nyaa_unsure_test.go`, over `testdata/unsure-names.tsv`),
`review_test.go`, `reviews_test.go`, `endpoint_reviews_test.go`.

**What it looks like:** the title match has three answers instead of two. Under its two checks
(every title word present, Jaccard at the bar, #18) lies a band: every word present and Jaccard at
least **0.75 of the bar** (0.6 for a title of 1–3 words, 0.3 for a longer one), or a word missing and
Jaccard at least **0.5**. A name in that band is *unsure*: the scraper keeps it, flagged; the pass
never downloads it, and stores it in `reviews.json` for the anime's page and the To review page,
with Accept and Reject.

**Why it's right:** the procurement design, step 3 (2026-11-27): "an unsure match is held for
review, never downloaded on its own". The band was **measured, then chosen by the user**: 2,700 live
Nyaa names for 20 anime, 197 near misses labeled by hand (90 the right anime, 107 another entry),
four bands run over them:

| band | held | right | wrong | right still dropped |
|---|---|---|---|---|
| one word off (chosen) | 107 | 59 | 48 (7 titles) | 31 |
| up to two words off | 149 | 73 | 76 (15 titles) | 17 |
| every word present | 186 | 89 | 97 (23 titles) | 1 |
| missing word only | 8 | 8 | 0 | 82 |

(before #171 made 29 of the right ones sure matches). The wider bands also hold the SAO Alternative
spinoff for Sword Art Online, #18's example. The wrong holds of the chosen band are mostly one sequel
named without a season marker ("[HorribleSubs] Tokyo Ghoul re - 05" for Tokyo Ghoul).

- **Held only while needed:** a row is held for an episode the pass wanted and ended without; a held
  release whose episodes all came from elsewhere is dropped at the next pass (`ReviewStore.Sync`).
  An anime with everything downloaded holds nothing.
- **Categories (#180) stop only on sure rows:** an unsure row is "nothing" for the category walk,
  and the unsure rows of every category walked are held. A sure release in a later category wins
  over an unsure one in an earlier category, as before #172 (it was no match then).
- **Every variant's unsure rows come along** (#76 searches every variant): they are re-judged and
  held for review, never ranked as candidates.
- **Re-judged against every name of the anime** (`rejudgeUnsure`): the scraper judges a row against
  the one title it searched; the other titles, the native one and the aliases (#173) may match it
  outright. AniList's **synonyms only hold** (the user's choice): some name another entry ("Meitantei
  Conan: Keisaku Gakkou Hen - Wild Police Story" for Detective Conan, "Bonds of Siblings" for Kimetsu
  season 1), so a match on one never starts a download.
- **Accept** downloads the release (the episode path for one episode; a pack mapped on the entry's
  numbering axis like a chosen pack, #79, recording only the episodes it was held for; a movie as a
  movie) and keeps its title (`ReleaseTitle`) as a learned alias:
  the next release named that way matches outright. The other held releases of that title leave the
  list with it.
- **Reject has two independent choices** (the user: "allow for both or either or none"): remember
  this release, and remember its title (every release named that way, the rest of the held ones
  included). Neither: it only leaves the list and may come back. Remembered rejections are listed per
  anime and can be undone.
- **Pickers list no unsure row:** they are hand picks of sure candidates, as before; the review list
  is where unsure ones are decided. They search and re-judge with the aliases like the pass, so a
  release an Accept taught the anime shows there too.
- **A pack is held for what it covers:** only the wanted episodes it covers on the pass's axis
  (#79), so a later part's pack is not held for this part.

**Known limitation:** synonyms and aliases can only judge again the rows a searched title brought:
Nyaa returns names holding every searched word, so a release named only by a synonym never reaches
the matcher in today's per-anime search. The daily sweep (spec step 2), which matches every new
upload against every anime, is where they reach that far.

**Don't "fix" by:**
- Downloading an unsure release when nothing sure exists: the band is half wrong anime by design.
- Widening the band: measured above; the second band holds a spinoff #18 rejects.
- Letting a synonym match outright: another entry's synonym would download that entry.
- Stopping the variant search early (#76): the unsure rows of the later variants would be lost
  with their sure ones.

**Amendment (see [#196](196-a-download-over-the-ask-first-size-waits-for-the.md)):** the store also
holds a second kind, `large`: a sure match over `ask_first_above_gb` waiting for the user's OK.
Accept downloads it without keeping an alias, and Skip (a Reject that remembers the release) makes the
pass leave it out. `Sync` returns the releases it newly held.

**Amendment (see [#207](207-a-parenthesized-group-before-the-marker-that-is-one.md)):** the re-judge
(`TitleSet.Verdict`) also looks at a name without a parenthesized group before its marker when that
group is itself one of the anime's titles ("[Judas] <romaji> (<English>) - S01E09"). A group that
names nothing of the anime stays, so the band and the rule above are unchanged for every other name.
And, for an anime that searches them ([#206](206-a-title-is-also-searched-up-to-its-first-comma-or.md)),
the main-title cuts are among the names an unsure row may match outright.
