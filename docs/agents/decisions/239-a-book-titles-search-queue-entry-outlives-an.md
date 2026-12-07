# 239. A book title's search queue entry outlives an AniList outage and goes only once the title is surely not followed

**Location:** `internal/daemon/books_check.go` — `observeBooks`, `runQueuedBookSearch`,
`delayBookEntry`, `dueBookEntry`; `internal/daemon/books.go` — `listsReadInFull`.
Tests: `TestObserveBooks_KeepsTheSchedulesWhileAniListIsDown`,
`TestRunQueuedBookSearch_WaitsWhileAniListIsDown`, `TestSearchQueue_BookEntries`.

Amends [#232](232-a-book-titles-missing-volumes-are-picked-by-the.md) (one entry per followed title).

**What it looks like:**
- `observeBooks` leaves alone the entry of a followed title it has no state for, and keeps the
  entry of a title that looks unfollowed while the last book check didn't read every list.
- A queued book search whose title can't be read doesn't drop its entry. It moves it
  `queueErrorWait` on and charges nothing, as a search that couldn't run.
- The books worker skips the entries of titles not followed now, as `dueEntry` does.

Read quickly, it all looks like stale entries kept for nothing.

**Why it's right:** found in the 2026-12-07 review (U3). A title's state needs its AniList media
(`followedBookStates` leaves out a title whose media can't be read), and a list title is followed
only once a book check has read its list. With AniList down at start, there is no state and no list:
- `observeBooks` deleted every book entry, as titles no longer followed;
- the books worker, which didn't check whether a title is followed, dropped the rest one by one;
- when AniList came back, every title joined again due at once, and the week between searches
  (`bookSearchEvery`) was lost for all of them in one burst of Nyaa searches.

The entry is the only schedule that survives a restart (#232), so only what is known removes it:
- **A followed title with a state** that needs no search (auto-download off, a finished title with
  every volume) loses its entry, as before.
- **A followed title with no state** (its media unreadable) keeps its entry untouched.
- **A title not followed** loses its entry only when the last book check read every list
  (`listsReadInFull`: no list failed; an empty MAL manga list counts as read,
  [#230](230-the-book-check-runs-right-after-each-anime-check.md)). Before the first book check, or
  after one where a list failed, "not on a list" may only mean "not read yet".

One case is knowingly let go: the first book check after a restart, with a MAL manga list that
went private. It reads like an empty list, which counts as read, and with no earlier check to
carry its titles over (#230), they look unfollowed: their entries go, and join again due at once
when the list reads again. Counting an empty MAL list as not read would instead keep, forever, the
entries of titles truly removed by every user whose MAL account holds no manga, the common case.

A search that finds its title unreadable waits `queueErrorWait` without charging either budget:
nothing reached Nyaa ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)). Without the
wait, the worker would pick the same entry again a second later.

**Don't "fix" by:**

- **Dropping the entries of titles missing from `followedBookStates`**: that list is "titles AniList
  could be read for", not "titles followed".
- **Dropping an entry because the title isn't in the reading lists** before every list was read.
- **Re-adding a dropped title's entry due at once** "since it is new": that is the burst this
  prevents.
- **Charging a budget** for a search that stopped before Nyaa.
