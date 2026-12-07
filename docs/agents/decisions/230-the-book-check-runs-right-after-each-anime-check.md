# 230. The book check runs right after each anime check under its lock with an error of its own, and reads the reading lists at most every 30 minutes

**Location:**
- `internal/daemon/books.go` — `BookVerification`, `lastBookCheck`, `followedBooks`, `bookViews`,
  `UnfollowBook`, `SetBookSettings`.
- `internal/daemon/loop.go` and `internal/api/endpoint_check.go` — the call right after
  `AnimeVerification`.
- `internal/anilist/books.go` — `GetReadingList`, `GetMALReadingList`, `fetchMALMangaList`,
  `mapMALMangaIDs`, `readingListCache` (`bookListTTL`), `malMangaListCache`, `malMangaIDMapCache`.
- `internal/files/filemanager.go` — `BookStatuses`; `internal/api/endpoint_config.go` (its
  validation, and a body without it keeps the saved one).

Tests: `TestBookVerification`, `TestBookVerification_CarriesOverOnlyTheFailedAccount`, `TestGetReadingList`, `TestGetMALReadingList`,
`TestGetMALReadingList_KeepsAnEmptyList`,
`TestBooks_ListTitles`, `TestUpdateConfig_BookStatuses`, `TestBooksListFilters`.

**What it looks like:**
- A second check function that the loop and `POST /check` call after the anime one, not inside it.
- A list read cached for half an hour while the anime lists are read every pass.
- Its result kept in memory only.
- A title on a reading list has no row in `book_titles` unless it has its own settings.

**Why it's right:** books step 3 of the books spec, decided with the user on 2026-12-05 (section
11).
- **Its own error.** A manga list AniList can't read, or a private MAL manga list, must not fail the
  anime check, raise its banner or feed `check_failing`. The book check reports in `GET /books`
  (`check_error`).
- **Under the same lock** ([#67](067-the-verification-pass-is-one-at-a-time-and-a.md)). From build
  step 3's slice 5 on, the book check adds torrents, and it must not race the anime check's disk
  budget. It takes the lock with `TryLock` after the anime check let go. Busy (a queued search took
  it), it skips this round: the next check reads the lists. It lets go through
  `releaseVerification`, so a check refused while it held the lock still runs.
- **Every 30 minutes at most** (`bookListTTL`). The lists change when the user edits them, and each
  read is a request against AniList's 30 a minute, shared with the anime pass. The anime lists
  must be fresh every pass; the books lists only feed the volumes, which come out weekly at most.
- **A list that fails keeps its own entries from the last check, per account.** A failed read is
  not "this account reads nothing" (as for MAL anime,
  [#95](095-myanimelist-is-a-list-source-not-a-metadata-source.md)): otherwise its titles would
  leave the list for a check, and `book_left_list` would act on them. Only the failed account's
  entries carry over: a title taken off a list that read fine is gone, even while another list
  failed.
- **An empty MAL manga list is no error.** Many keep MAL for anime only, and a manga list with
  nothing on it would otherwise set `check_error` on every check. It reads as no titles, and like a
  failure it keeps that account's last entries, since a list that went private reads the same. The
  empty list is kept in `malMangaListCache` like a list read, so such an account is fetched every
  `bookListTTL`, not on every check. A failed fetch is not kept: the next check tries again, and
  the account's last entries stand meanwhile. Still, it counts as a list read: at the first check
  after a restart nothing carries over, and the search queue lets that case go
  ([#239](239-a-book-titles-search-queue-entry-outlives-an.md)).
- **The book check reads at Critical** (`GetReadingList`, `mapMALMangaIDs`, `GetBooksByIDs`), though
  it repeats on its own ([#72](072-anilist-budget-is-measured-from-the-response.md)). It is part of
  the check: from slice 5 on its titles decide what downloads, as the anime pass's do. Its cost is
  bounded by `bookListTTL` instead: one read per account per 30 minutes.
- **In memory, no rows for list titles** ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)).
  The lists are read again each check. A list title gets a `book_titles` row only for its own
  settings, and loses it when they go back to the defaults.
- **Removing.** A title only on a list can't be removed here (409 `ON_A_LIST`): the list decides.
  A title added by hand and also on a list loses its "by hand" mark and stays followed.
- **MAL's manga ids are a namespace of their own.** MAL manga 1 is not MAL anime 1, so the manga
  list and its id map have caches of their own (amends #95, whose rules hold as they are: MAL is a
  list source, AniList the metadata).

**Don't "fix" by:**

- **Reading the reading lists inside `AnimeVerification`**, or setting the anime check's error
  from them.
- **Waiting for the lock** instead of skipping: a queued search can hold it for minutes, and the
  loop's next check comes anyway.
- **Dropping the titles of a list that failed to read.**
- **Reading the reading lists on every pass** "to be fresh".
- **Writing a row per list title**, or a "last read" time into one.
- **Mapping MAL manga ids through `mapMALIDs`** (the anime map).
