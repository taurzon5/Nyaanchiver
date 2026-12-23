# 229. Book titles are AniList MANGA media kept in tables and caches of their own, apart from the anime ones

**Location:**
- `internal/anilist/books.go` — `BookMedia`, `SearchBooks`, `GetBooksByIDs`, `bookByIDCache`,
  `bookSearchCache`.
- `internal/files/books.go` — `BookStore`, the `book_titles` table, `BookTitle`.
- `internal/daemon/books.go` — `SetBookStore`, `FollowBook`, `UnfollowBook`, `SetBookSettings`,
  `ListBooks`.
- `internal/api/endpoint_books.go`, `cmd/cli/books.go`.

Tests: `TestGetBooksByIDs_KeepsOutOfTheAnimeCaches`, `TestBooks_AddByHandAndList`,
`TestBooks_SearchMarksFollowed`, `TestBooks_Settings`, `TestBooks_Remove`,
`TestBooksAddAndSettings`.

**What it looks like:** a second copy of what the anime side already has:
- a `BookMedia` beside `Media`;
- a by-id read and a search beside `GetMediaByIDs` and `SearchMedia`;
- a `book_titles` table beside `standalone_animes` and `anime_settings`.

A book could be "an anime whose episodes are volumes", in the tables that exist.

**Why it's right:** books step 3 of the books spec (decided with the user on 2026-12-05). The plan
for the step read the anime side and found that sharing breaks it:
- **The anime cleanups delete what the anime check didn't see.** `identifyEpisodesNotInWatching`
  and the status-deletion vote go through `downloaded_episodes`, and `/animes` lists the leftovers.
  A book in those tables would be an anime that left the list, its files deleted.
- **The anime caches would mix the two.**
  - Every anime query asks for `type: ANIME`.
  - `mediaByIDCache` keys by bare media id and stores nil for an id the query doesn't return, so a
    manga id read through it becomes "AniList doesn't know this anime".
  - The list caches key by user and statuses, so a manga list with the same statuses would overwrite
    the anime list.
  - MAL anime and manga ids overlap.
- **One row per title.** `book_titles` is a keyed table: following a title or changing its settings
  writes that title's row only ([#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md),
  [#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)). The books caches live in memory:
  the record keeps the title's name for when AniList can't be read, and an expired entry serves
  while it is down.
- **A title's kind comes from its AniList format**: `NOVEL` is a light novel, `MANGA` and `ONE_SHOT`
  are manga. It only labels the title; the kind of each download comes from its files (the books
  spec, section 2).

**Don't "fix" by:**

- **Storing books in the anime tables** "with volumes as episodes".
- **Reading a manga through `GetMediaByID(s)`**, or through any anime cache key.
- **Saving the books caches in the AniList snapshot** to keep them across restarts: the record has
  the name, and a day-old snapshot rewrite is a write the app doesn't need.
- **Keying `book_titles` by anything but the AniList media id.** The reading lists and MAL resolve
  to it, as anime's do ([#43](043-an-animes-identity-is-mediaid-status-is-a-per.md)).

**Amendment (see [#296](296-a-book-title-can-be-followed-without-anilist-under.md)):** a title can also be followed without AniList, under an id of the
app's own (from 1,000,000,000 up, `files.IsOwnBookID`), and its record is then all there is of it.
AniList's titles are keyed by their media id as above, and an id of the app's own never goes to AniList.
