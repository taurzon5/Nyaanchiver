# 279. The found files' category walk goes on while a category's torrents match none of the files, one search slot per category

**Location:** `internal/daemon/found.go` — `foundStep` (the `cands.matched || len(categories) == 0`
check, the walk after the search), `foundCandidates` (`walked`, `matched`, `walk`, `noteMatch`,
`unmatchedReason`, `persist`, `loadFoundCandidates`), `foundCandidate.online`, `searchFoundAnime`
(its `left` and `walked`), `foundCategoriesLeft`, `foundCategoriesOn`, `matchFoundCandidates`
(`noteMatch`); the search of a walked category again is
[#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)'s (`asked`, `unasked`);
`internal/daemon/search.go` — `categoryFallback.walked`, set in `run`; `internal/files/found.go` —
`FoundCandidates.Walked`, `Matched`, `FoundCandidate.Online`; `found_budget_hint` in
`frontend/messages/en.json`. Tests: `TestFoundStep_ACategoryWhoseTorrentsMatchNoFileGoesOnToTheNext`,
`TestFoundStep_TheWalkStopsAtTheFirstCategoryThatMatchesAFile`,
`TestFoundCandidates_WrittenOnlyWhenTheListChanges`.

**What it looks like:**
- the found files' search doesn't keep [#180](180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)'s
  fallback: a category that found releases can still send the walk on to the next one;
- an anime's found search can take up to one search-queue slot per Nyaa category, where
  [#191](191-the-search-queue-runs-the-online-searches-on-its.md) counts a whole anime's search as
  one;
- the walk is decided after the search, from what the `.torrent` files proved, not from the rows;
- a candidate remembers whether the online search or a stored sweep brought it, and a match of a
  sweep's row doesn't end the walk;
- the set's row stores which categories were walked and whether a file matched.

**Why it's right:** found on 2026-12-09 while reviewing the found files: the found search walked
the categories like the check, a later category searched only when the earlier ones found nothing.
So a file downloaded from a raw or a non-English release was never looked for in its category
while the anime had any English release: the English torrents were read, none held the file, and
the file was marked unmatched with raw never asked.

- **"Found" means a file matched.** For the check, an English release found is one it can take.
  For the found files, a category is only worth stopping at if one of its torrents holds one of
  the files, and only the `.torrent` file can say (#215: length and piece hashes, never the
  name or Nyaa's rounded size). So the walk can't be judged inside the search: the category's
  candidates are read first, `foundFetchesPerStep` at a time, and only once they are all read
  does `foundStep` decide. A file matched by a torrent the walk brought (`noteMatch`, set even if
  adopting then fails: the torrent holds the file) ends the walk, and what's left is unmatched. No
  match and a category left: that category is searched next.
- **One slot per category, only when nothing matched.** Searching on in the same step would make
  a search before the candidates are read; searching on outside a slot would run the found files'
  searches outside the budget, which #215 forbids. So each further category takes the next slot
  the queue gives the found files, is counted against the budget and the spacing
  (`spendSearchSlot`), and every request still waits its turn behind the request gap
  (`nyaa_request_delay_seconds`). An anime whose files match in the first category costs exactly
  what it did. Inside one slot the walk is still #180's (and #278's): a category with no pack is
  walked past at once, as before.
- **Each category once per set.** `walked` holds the categories Nyaa answered for; the next search
  starts at the first one not in it (`foundCategoriesLeft`, in the queue's categories, so a
  category turned off isn't searched and one turned on joins). A category that went unanswered
  isn't walked: the search starts there after the outage wait.
- **Only the online search's torrents end the walk.** The stored sweeps are read before any search
  and hold a day of uploads in any category; a sweep row that matches a late file (a new scan
  while the set is fresh) says nothing about the categories, so `foundCandidate.online` marks
  what the walk brought and only those set `matched`.
- **Kept across a restart** ([#271](271-an-animes-found-file-candidates-live-in-the-found.md)):
  `walked`, `matched` and each candidate's `online` are in the set's row, written when they change.
  The set-level `online` flag they replace is gone: a set the online search filled is one with a
  category walked. A row written before this change has no `walked`, so an anime with a set
  younger than 12 hours at the upgrade has its walk start again at English once.
- **The reason says what was searched.** A file left over is unmatched "in the stored daily sweeps
  or Nyaa's english category" (or the categories walked), never "on Nyaa": the walk may have
  stopped before raw.

**Worst case:** a set's search requests are still at most one search per category on (categories ×
title variants × `max_search_pages`), as when every earlier category found nothing; what changed is
that they can now take up to one slot per category instead of one, and that the `.torrent` files of
every category walked are read, not only the first one's.

**Don't "fix" by:**
- deciding the walk from the rows (a release found, a size that fits): an English release with the
  file's rounded size is not the file, and stopping there leaves the raw unsearched;
- searching the next category in the same step or without a slot: the budget is the user's, and
  their episodes' searches come first (#215, #191);
- searching on after a category matched a file: the user's rule is the first category that matches;
  the other files are unmatched, for Retry or a torrent named by hand;
- counting a stored sweep row's match as the walk's;
- searching a walked category again within the set, or forgetting `walked` and `matched` on a
  restart: each costs a slot for nothing;
- changing the check's walk: its releases are what it downloads, and a raw must not beat an English
  release it can take (#180).

**Amendment (2026-12-09, see [#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)):**
"each category once per set" holds for the walk itself. A walked category is searched once more
when a waiting file's episode is one its searches didn't ask for (a file that joined later, `asked`):
for those episodes alone, in a slot of its own, counted like the walk's, one category per slot in
the walk's order, before the walk goes on. A torrent such a search brought is the online search's:
its match ends the walk. The worst case per set is now C·(1 + L) category searches, L being how many
times files of episodes not asked yet joined while the set was fresh. "Searching a walked category
again within the set" above is still wrong for episodes it asked for already.
