# 166. An x joining two title words is optional in title matching and in the search titles

**Location:** `internal/nyaa/nyaa_match.go` — `xJoinerOptional`, `tokensMatchQueryX`, `reXJoiner`
(both attempts of `titleMatchesQuery`, #75, go through the retry); `internal/nyaa/nyaa.go` —
`removeSpecialCharacters` ("×" → " x "), `withoutXJoiner` and the last variant of
`GenerateSearchTitleVariants`. Pinned by `TestTitleMatchesQuery_XJoinerWithAndWithoutX` and
`TestGenerateSearchTitleVariants_XJoiner` (`src/tests/unit/nyaa_test.go`).

**What it looks like:** a third way for a name to match, next to the marker cut and the
alternative titles: when the plain check fails, it runs again with every standalone "x" token
dropped from both the name and the query. A gate decides when that is allowed, and the search
titles get a last variant with the "x" removed.

**Why it's right:** SPY×FAMILY (AniList 140960) had **no candidate at all** (found on 2026-11-27
during the procurement design). Its romaji is "SPY×FAMILY"; the matcher splits "×" like any
non-letter, so the query was `spy family`, and the releases are named "Spy x Family", "SPY×FAMILY"
and "Spy Family". The "x" of the first form made the Jaccard 2/3, under the bar for a short title
(#18). The search side was broken too: `removeSpecialCharacters` dropped the "×" and glued the
words into "spyfamily", which Nyaa finds nothing for. Measured on live Nyaa after the fix: the
queries `SPY×FAMILY`, `spy x family` and `spy family` each find the same 11 matched releases, 8
named with the "x" and 3 without; before, none.

- **Two words left, always:** dropping one "x" from a title of two words or more moves nothing
  else, and the Jaccard bar still guards against spinoffs (#18 is untouched: no threshold of its
  own for the retry, #75's rule).
- **One word left, only for a real joiner:** "Hunter×Hunter" tokenizes to `hunter`; the "x" between
  two words of the title itself (`reXJoiner`) allows the retry. An "x" that ends the title is a
  word of it ("Sonic X", "Rockman X"): no retry there, so "Sonic X" never takes a release named
  "Sonic". A plain one-word query ("Hunter") never takes "Hunter x Hunter".
- **Search titles:** "×" becomes " x ", the form groups write. The x-less variant is added only
  when at least two **distinct** words are left ("hunter x hunter" would become "hunter hunter", a
  one-word title), and it goes after the "x" forms.

**Accepted trade-off:** a joiner title whose words repeat ("Hunter×Hunter") also matches a
release named only "Hunter" on the retry; no such anime has turned up, and the alternative was
never finding the joiner title at all.

**Don't "fix" by:**
- Adding "x" to `titleTechnicalTokens`: it would drop the "x" everywhere, also from "Sonic X", which
  would then match any "Sonic".
- Dropping the one-word gate: a bare "hunter" query matches every "Hunter" release.
- Counting words instead of distinct words in `withoutXJoiner`: "hunter hunter" passes and searches
  Nyaa for a title that only an anime named "Hunter" carries.
- Turning every special character into a space in `removeSpecialCharacters`: "Kaguya-sama" and
  apostrophes would change their search titles, and what each search brings with them. Only "×"
  stands for a word.
- Lowering the Jaccard bar for "x" titles: #18.

**Amendment (see #170):** the x-less variant is no longer the very last one: the native title
comes after it.

**Amendment (see #76):** every variant is searched and the results ranked together now, so a
variant's place no longer protects an earlier one's result; the x-less variant's order only decides
which copy of a release both bring is kept.
