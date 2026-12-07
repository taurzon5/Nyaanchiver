# 250. A title made only of numbers is matched on its numbers, and a title with nothing to match matches no release

**Location:** `internal/nyaa/nyaa_match.go` — `titleWords`, `titleMatchesQuery`;
`internal/nyaa/name_cache.go` — `nameParts.cutNumbers`/`altNumbers`, `queryWords`,
`withTitleNumbers`, `attempts`, `noLetters`; `internal/nyaa/nyaa_unsure.go` — `titleVerdict`, `bestScore`,
`hasMatchWords`, `TitleKey`. Pinned by `TestTitleMatchesQuery_TitleMadeOfNumbers`
(`src/tests/unit/nyaa_test.go`) and `TestOfflineSearchOfANumberTitleTakesOnlyItsRows`
(`internal/nyaa/rows_test.go`).

**What it looks like:** the tokenizer drops every plain number from a name as an episode number,
then hands the numbers back on the side, and the title check adds some of them back, but only when
the title has no letter at all (`nameParts.noLetters`), and only the numbers that title has.

**Why it's right:** "22/7", "86" and "009-1" tokenize to nothing: every word is a number. An empty
query used to be a "permissive match", so each of these titles matched **every** release. A check
judges every stored row of the day against every title ([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)),
so any anime's episode 5 was a sure match for 22/7's episode 5 and could be downloaded under it
(review of 2026-12-07).

- **The numbers are the title.** For a title with no letter, its numbers are its words. The release
  name gets back only the numbers that title has: "22-7 (2020) - 05" matches "22/7", and the year
  stays out as it does for any title. The usual two checks follow (every title word present, then
  the Jaccard bar), so "86 - Eighty Six - 05" doesn't pass for "86" (1 of 3 words); the English
  title "86 EIGHTY-SIX" takes it.
- **Only for a title with no letter.** A title with words keeps ignoring a name's numbers, as
  [#18](018-extracttitletokens-truncates-the-torrent-name-at.md) set: "Mob Psycho 100" still
  matches on "mob psycho". The common path adds nothing and allocates nothing.
- **Nothing to match matches nothing.** Any other title without a word the matcher reads
  (punctuation, "Movie 2 Special" whose words are all release tags, a Cyrillic synonym such as
  "Зом 100: Список дел") is never a match, neither sure nor unsure
  ([#172](172-a-close-but-unsure-name-is-held-for-review.md)): on its number alone it would be the
  title "100", another anime. That also closes the same hole in `BookReleaseMatches`, which tries
  each release title as the query.
- **One reading everywhere.** `TitleSet` no longer skips a title made of numbers (`hasMatchWords`),
  and `TitleKey` keys it by its numbers, so the found files can guess 22/7 as a file's anime too
  (the file is still tied to its torrent by hashes, [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)).
- **It needs [#251](251-a-number-the-title-owns-before-the-episode-is.md).** "22-7 - 05" read as
  season 7 and "86 - 05" as season 86 dropped the matching rows anyway. A number that opens the
  name, after the group tag only, is the title's.

**Don't "fix" by:**
- matching an empty query permissively again "so a title the tokenizer can't read still finds
  something": it finds everything;
- keeping every number of a name as a title word for every title: episode numbers and years would
  sink the Jaccard of titles like "Mob Psycho 100";
- giving the name all of its numbers against a number title: a year or a stray number would sink
  "22/7" under its bar.
