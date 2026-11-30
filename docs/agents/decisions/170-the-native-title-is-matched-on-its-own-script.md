# 170. The native title is matched on its own script's words, and searched last

**Location:** `internal/nyaa/nyaa_match.go` — `cjkTitleTokens`, `reCJKWord`, `reJapaneseMarker`, the
first lines of `titleMatchesQuery`; `internal/nyaa/nyaa.go` — `cleanNativeTitle` and the last variant
of `GenerateSearchTitleVariants`; `internal/daemon/search.go` — `buildTitleVariants`. Pinned by
`TestTitleMatchesQuery_NativeTitle` and `TestGenerateSearchTitleVariants_NativeLast`
(`src/tests/unit/nyaa_test.go`).

**What it looks like:** two tokenizers side by side. A query that holds Japanese, Chinese or Korean
script is compared only against the name's words in that script; a Latin query keeps reading only
a-z and digits, as before. A native word is a whole run of that script ("葬送のフリーレン" is one
word), not a character or a bigram. The native cut also stops at Japanese markers (`第01話`, `第2期`,
`全26話`, `#547`, `♯522`), which the Latin cut (`firstMarkerIndex`) does not use.

**Why it's right:** the procurement design (step 3, 2026-11-27) made the native title one of the
titles matched; raw releases carry it ("[LowPower-Raws] 鬼滅の刃 (BD 1080P x264 FLACx2)",
"NARUTO -ナルト- 疾風伝 第275話 「旋風」"). Before, `reMatchNonAlpha` dropped every non-ASCII
character, so a native query had **no** tokens and `titleMatchesQuery`'s "no tokens, permissive"
fallback would have accepted every row.

- **Script-separated, measured.** On live Nyaa (20 anime, 2,700 names, 2026-11-27,
  `live_match_measure_test.go`), mixing both scripts in one token set broke today's matches: "[SanKyuu]
  名探偵コナン | Detective Conan 0230" gains a word against "Detective Conan" and falls under the
  0.8 bar, and a pure raw keeps tags the Latin list doesn't know ("flacx2") against the native
  title. Kept apart, every Latin match stays as it was.
- **What it brings today, measured on the section the app searches (English-translated, `c=1_2`):**
  22 of 1,871 names matched the native title and no Latin one: 19 SanKyuu packs of Detective Conan
  ("[SanKyuu] 名探偵コナン | Detective Conan 0230-0231 …", found by the native search itself), two
  Your Name BDs and one movie. The raws are where the native title matters most (82 more names in
  `c=1_4` in the same run), and they are out of reach until the Nyaa categories of step 1 let a
  search read the raw section; this change is what those searches will match with.
- **A run, not bigrams:** bigrams would turn a 4-character title into 3 tokens and a long one into a
  "long query" with the lax 0.4 bar. A run keeps the bar a short title deserves: "劇場版 名探偵コナン
  緋色の弾丸" (a movie) is 1 of 3 words against 名探偵コナン and stays out.
- **Searched last:** after the x-less variant (#166), so any title the romaji or English already
  finds keeps its result (#76). A native title with no native script ("ONE PIECE", "SPY×FAMILY") adds
  no variant. `removeSpecialCharacters` keeps only a-z and digits, so the native title has a cleaner
  of its own that only turns punctuation into spaces ("【推しの子】" → "推しの子").

**Cost:** one more Nyaa search only when every earlier variant came back empty, for any anime whose
native title holds native script (nearly all). On the per-episode path that is an episode not
uploaded yet or dead, and #100's backoff (1 h doubling to 24 h) is what bounds it; the anime search,
which runs every pass, reaches the native variant only for an anime with no release at all under
its romaji and English titles.

**Known limitation:** the episode number of a raw written only as `第01話` or `#547` is not read
(`ExtractEpisodeNumber` doesn't know those markers), so such a raw matches but has no episode;
" - 04" raws ("[Vortex-Raws] ソードアート・オンラインII - 04") work. Reading Japanese markers as the
episode is its own change to the episode patterns.

**Don't "fix" by:**
- Putting native words into `titleTokens` for every query: measured above, it sinks today's Latin
  matches on mixed names.
- Splitting a native run into characters or bigrams (the bar, above).
- Adding the Japanese markers to `firstMarkerIndex`: that moves the Latin cut of every name that
  carries one, which #18 and #75 were measured without.

**Amendment (see #173):** the native title is the last of the AniList titles; an anime's aliases
come after it.

**Amendment (see #76):** every variant is searched now, so "searched last" no longer protects an
earlier variant's result, and the cost paragraph above understates it: the native title costs one
more search on every pass, not only when the others found nothing.

**Amendment (see [#206](206-a-title-is-also-searched-up-to-its-first-comma-or.md)):** "last" is
among the AniList title variants of `GenerateSearchTitleVariants`. For an anime with no related
anime, the main-title cuts come after the native title, and the aliases after them.
