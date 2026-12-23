# 232. A book title's missing volumes are picked by the fixed rule from a search queue entry of its own, a books worker's budget and the daily sweep's Literature uploads

**Location:**
- `internal/daemon/books_check.go` — `ownedBookVolumes`, `wantedBookVolumes`, `volumeFits`,
  `candidateVolumes`, `pickBookReleases` (the fixed rule), `applyBookRule`, `searchOneBook`,
  `matchSweptBooks`, `observeBooks`, `runQueuedBookSearch`, `runBookSearchWorker`,
  `bookSearchStep`, `leftBookTitles`, `GetBookNow`.
- `internal/daemon/searchqueue.go` — `observeQueue` (keeps book entries), `dueEntry` (their order and
  the followed check), `searchQueueStep` (the shared queue runs them only with
  `book_search_queue`), `runQueuedSearch` (the dispatch).
- `internal/daemon/books.go` — `BookVerification` (calls the above), `withSearches`.
- `internal/daemon/sweep.go` — `sweepCategories` (English Literature); `internal/nyaa/rows.go` —
  `listingCode`.
- `internal/files/search_queue.go` — `SearchReasonBook`, `BookDay`, `BookUsed`,
  `BookLastSearchAt`; `files/filemanager.go` — the `book_*` settings.

Tests: `TestPickBookReleases_FixedRule`, `TestPickBookReleases_Filters`, `TestWantedBookVolumes`,
`TestSearchQueue_BookEntries`, `TestSweepCategories_Literature`, `TestLeftBookTitles`.

**What it looks like:**
- Book titles in the anime search queue's table, under a reason of their own.
- A second worker reading the same table with a budget of its own.
- The anime sweep reading a books category.
- A rule that picks a 1.5 GiB pack over the three volumes actually missing.

**Why it's right:** books step 3 of the books spec, slice 5, as decided with the user on 2026-12-05
(section 11).

- **Searching: all three ways, each a setting, usable together.**
  - **`book_search_queue`** (on): a title's entry in `search_queue`, `SearchReasonBook`, runs on the
    shared worker after the anime entries and before the OP/ED ones, from the shared budget.
  - **`book_search_budget`** (0 = off): the books worker runs the same entries, spaced over the day,
    from a budget of its own (`BookDay`, `BookUsed`). Both on, whichever reaches a due entry first
    runs it, and its next search moves a week on, so the other skips it. Both take
    `verificationMu`, so they never overlap a check or each other, and each reads the entry again
    once it holds the lock (`bookEntryDue`): both may have picked it while it was due, and the one
    that waited searches nothing (`TestRunQueuedBookSearch_SkipsAnEntryTheOtherWorkerRan`).
  - **`book_sweep_literature`** (on): the daily sweep also reads English Literature (`3_1`). Each
    book check matches its rows offline, so a running title's new volume needs no search.
- **One entry per followed title with auto-download.** It is due at once when new, then a week
  after each search: volumes come out every few months, and the sweep brings the new ones in
  between. A finished title with every volume has none. The entry is the schedule that survives a
  restart, and the last search's result (missing volumes) is in memory.
- **The anime queue code leaves book entries alone.** `observeQueue` would drop every entry the
  anime check didn't see. `dueEntry` would skip ids missing from the anime snapshot, so book entries
  are checked against the followed titles instead. `runQueuedSearch` would search them as anime.
- **The fixed rule** (section 6, "rule"):
  - **Wanted:** 1 to AniList's count for a finished title, else every volume the releases offer.
    Minus the owned ones: the book torrents' volumes and, with `book_count_existing`, the files
    already in the series folder, read by name. Without `book_read_volumes`, minus the volumes read
    on every list (the slowest reader's progress).
  - **A release passes** when it is:
    - of the title's kind (the name's hint, then its file list);
    - seeded at least `min_seeders`;
    - under `book_max_pack_gb`, the only size gate (no ask-first, the user's choice);
    - holding volumes, not chapters only, nor one chapter of a volume (`Vol.01 Ch.003`,
      [#226](226-a-book-releases-bare-number-is-left-unmarked-the.md)).
  - **A bare number is a volume when it fits** (the user's choice): within AniList's count and
    volume-sized (manga at least 20 MiB a volume, a light novel at most 60). This is the caller's
    half of [#226](226-a-book-releases-bare-number-is-left-unmarked-the.md).
  - **The order:** the most wanted volumes covered, then the most bytes per volume, repeated for what
    is still wanted. The pack wins over three singles because it covers more of what is missing.
    Its files of owned volumes are skipped, so only what is missing is downloaded: a file is
    judged by its marked volumes, or by its bare number when that lies within the pack's volumes,
    and a side volume (0, a decimal) comes along unless owned
    ([#241](241-a-picked-book-pack-takes-its-files-by-volume-a.md)).
  - **At most `maxBookListReads` file lists per search**, each kept once read
    ([#163](163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)).
  - **The automatic adds are not prioritized**; a title's auto-download off computes what is missing
    and adds nothing.
- **`book_left_list` acts on a title seen leaving the lists while the app runs**, between two book
  checks:
  - **keep:** nothing; it stops being followed and its files stay;
  - **follow:** it is marked as added by hand;
  - **delete:** its book torrents and files go, with a Kept placement keeping its files
    ([#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)).

  A title that left while the app was off is not seen leaving and stays kept, the safe side. A list
  that failed to read keeps its titles ([#230](230-the-book-check-runs-right-after-each-anime-check.md)),
  so a failure is never a departure. Nor is a settings change: a title gone only from lists the app
  stopped reading (a status or a username removed) left nothing
  ([#238](238-a-title-leaves-the-reading-lists-only-when-taken.md)). delete never removes a release picked by hand
  ([#121](121-the-blacklist-deletes-what-the-daemon-downloaded.md)), and removes nothing at all under
  keep forever (`auto_delete_downloads` off, [#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)).
- **A queued book search that can't run costs nothing** ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)):
  qBittorrent down stops it before any Nyaa request, it isn't charged to either budget, and the
  entry waits `queueErrorWait`. A search that ran is charged, and a failed add brings the entry back
  after that same wait instead of a week.
- **A title's search now** (`POST /books/{id}/get-now`) runs outside the queue and its budgets, under
  the check lock, waiting on the request's context
  ([#67](067-the-verification-pass-is-one-at-a-time-and-a.md)).
- **The anime side never reads the Literature rows** of the stored sweeps (`animeRows`), and the
  book check matches them with the online search's own functions (`nyaa.ParseBookRows`,
  `MatchBookCandidates`), each row read once per check.
- **A page older than the books settings keeps them as saved** (`keepBookSettings`): a body without
  a `books_*`/`book_*` key saves the saved value, never false or 0.

**Don't "fix" by:**

- **Letting `observeQueue` or `dueEntry` treat book entries as anime ones.**
- **Searching every followed title on every check**, or every day: AniList's and Nyaa's budgets go to
  books that come out every few months.
- **Picking the single volumes over the pack** "to download less": the pack's owned volumes are
  skipped files, and fewer torrents seed better.
- **Reading a bare number as a volume without the count and the size.**
- **Acting on `book_left_list` from the record alone** (a title with downloads and no list): a title
  removed by hand, or one that left while the app was off, would be deleted.
- **Prioritizing the automatic adds.**

**Amendment (see [#241](241-a-picked-book-pack-takes-its-files-by-volume-a.md)):** a picked pack's
files are read by volume: a bare number within the pack's volumes is that volume, so a pack named
`Title 01.cbz`… no longer brings the owned volumes again, and its side volumes (0, decimals) come
along unless owned.

**Amendment (see [#239](239-a-book-titles-search-queue-entry-outlives-an.md)):** a title's entry
is dropped only for what is known: a followed title that needs no search, or a title not followed
after a book check that read every list. A followed title AniList can't read now keeps its entry,
and its queued search waits `queueErrorWait`, charged nothing.

**Amendment (see [#238](238-a-title-leaves-the-reading-lists-only-when-taken.md)):** `book_left_list`
acts only on a title taken off a list the app still reads. A title gone because `book_statuses` or
a username changed is let go as under `keep`. Everything else above holds.

**Amendment (see [#265](265-a-series-folders-bare-numbered-file-is-a-volume.md)):** the files
already in the series folder are read by name as before, and a bare-numbered one (`Title 01.cbz`)
counts as its volume when every bare number there fits AniList's volume count and the file is
volume-sized. Straight in a books folder, a marked file also has to be of the title's kind, by its
format, its size and the kinds the folder takes ([#295](295-books-folders-are-set-apart-from-anime-each-taking.md)).

**Amendment (see [#291](291-the-daily-book-scan-judges-each-sweep-once-and.md)):** the daily scan hands each title's releases from a sweep to
`applyBookRule` too, with origin `scan` (`applyBookRule` takes the origin; `matchSweptBooks` and
`searchOneBook` pass `auto`), and runs before `matchSweptBooks` in the book check. A title AniList
doesn't know goes through the same rule with media id 0 and its name's title, so `ownedBookVolumes`
reads its records and folder by name (`sameBookTitle`). The fixed rule's file lists come through
`bookFileList`, which the tests swap.

**Amendment (see [#292](292-the-past-book-scan-reads-english-literature-by.md)):** `book_max_pack_gb`
is no longer the only size gate for every caller: `applyBookRule` takes a `budget`, which the past
scan passes (a pick whose taken files don't fit what is left is left out, and each add is taken off
it). The daily scan, `matchSweptBooks` and `searchOneBook` pass none, so for them the pack ceiling
is still the only one.

**Amendment (see [#294](294-the-book-scans-file-a-release-by-its-kitsu-title.md)):** for a title with no AniList id (a scan's release filed by its Kitsu or
own title), `wantedBookVolumes` wants 1 to Kitsu's count, read only once the series is finished,
and every volume the releases offer too: Kitsu's count can stand for one part of a series, so it
only adds. That count also decides whether a bare number fits (`volumeFits`), and a single
numberless file of a one-shot is volume 1. AniList titles keep the rule above.

**Amendment (see [#296](296-a-book-title-can-be-followed-without-anilist-under.md)):** a title followed without AniList keeps its queue entry with every
volume owned: Kitsu's count can be one part's. Before the fixed rule, `numberFollowed` reads the files of
the releases whose names give no usable volume, at most `maxBookListReads` more lists per search.
