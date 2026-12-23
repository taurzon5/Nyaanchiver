# 292. The past book scan reads English Literature by seeders, at most Nyaa's 100 pages, judges it like the daily scan within a size budget, and takes the check lock only to add

**Location:**
- `internal/daemon/books_past_scan.go` — `StartPastScan` (the gates, the defaults), `runPastScan`
  (the pages, the stops, `holdCheckLock` around the adds), `pastScanSearch` (waits for AniList's
  budget), `notePastScanPage`, `GetPastScan`, `StopPastScan`.
- `internal/daemon/books_scan.go` — `bookJudge`: `judge` (the reads), `refresh` (the followed
  titles read again under the lock) and `take` (the adds, the budget), shared with the daily scan ([#291](291-the-daily-book-scan-judges-each-sweep-once-and.md)).
- `internal/nyaa/book_search.go` — `LiteratureBySeeders`, `LiteratureMaxPages`.
- `internal/daemon/books_check.go` — `applyBookRule` (its `budget`).
- `internal/files/books.go` — `BookOriginPastScan`.
- `api/endpoint_books.go` — `handleBookPastScan`, `handleBookPastScanStop`; CLI `books past-scan`.

Tests: `TestPastScan_ReadsBySeedersWithinTheBudget`, `TestPastScan_StartAndStop`,
`TestPastScanSearch_WaitsForTheBudget`, `TestBookJudge_RefreshSeesAutoDownloadTurnedOff`,
`TestBookJudge_RefreshKeepsATitleAniListCantRead`,
`TestJudgeBookScan_FullDiskFailsTheRest`, `TestBooks_PastScanEndpoints`.

**What it looks like:** a second scanner next to the daily scan with its own listing read, run by
hand, that keeps what it judged only in memory and stops halfway through Nyaa's history.

**Why it's right:**
- **By seeders, because "still alive" is the point.** The user asked for older ebooks that are
  still seeded. Nyaa's English Literature sorted by seeders, most first, puts those first, so the
  scan stops at the first release with fewer seeders than asked (`min_seeders` by default) instead
  of walking dead uploads. Sorted by date, it would read thousands of dead releases to find a few
  live ones.
- **Nyaa's 100 pages are the ceiling.** Measured 2026-12-19: pages 1 to 100 answered, page 101 and
  beyond answered 403 (page 1 still answered after it), so a listing shows 7500 releases at most.
  Page 100 still had 5 seeders a release; what has fewer is out of the listing's reach. The query
  narrows the listing (a title, a publisher, a group), so a narrower read reaches deeper into a
  smaller set. `LiteratureBySeeders` refuses a page past 100 rather than ask for a 403.
- **The daily scan's judgment, not a second one.** Its filters (`book_scan_*`), the strict AniList
  match, the unmatched releases filed by name and the fixed rule are the same code, `bookJudge`, so
  the two scans can't drift. A release already downloaded, by the daily scan or anything else, is
  skipped; its origin (`past-scan`) tells the title page which scan took it.
- **A size budget, because the backlog is huge.** 7500 live releases are terabytes. Each run takes
  at most `max_gb` (50 GiB by default). A release larger than what is left is skipped, and
  `applyBookRule` checks each of a title's picks against what is left before adding it and takes the
  add off, so one title's several releases can't go over it together.
- **Allowed with books off when hand downloads are on**
  ([#240](240-with-books-off-nothing-downloads-on-its-own-but-a.md)): the user starts it, like a
  release picked by hand or Get now, so `books_hand_downloads` lets it run; with both off it is
  refused (`BOOKS_OFF`).
- **The check lock only around the adds, with what they decide on read again under it.** A run
  reads a file list for each release that passes the name filters and searches AniList for each new
  title: up to hours at Nyaa's pace. Holding the check lock for that would stop every check and
  queued search. So only those Nyaa and AniList reads run without it. Each page's adds take it
  through `holdCheckLock` ([#243](243-a-users-download-action-waits-for-a-running-check.md)), and
  what an add decides on is read again inside it: the followed titles (`refresh`: a title whose
  auto-download was turned off meanwhile adds nothing, one no longer followed is skipped, one
  followed since takes its own settings), the owned volumes and the records (`applyBookRule`).
  Whether a title is followed, and its settings, come from the records (`FollowedBookIDs`,
  `book_titles`), never from `followedBookStates` alone: that list leaves out the titles AniList
  couldn't be read for ([#239](239-a-book-titles-search-queue-entry-outlives-an.md)), so during an outage it would read every title followed
  by hand as dropped. Their media is kept from when the page was read. That
  is 243's rule for everything the records hold; the release list and AniList's answer are inputs
  like a user's click, read before the lock as a download action reads its form.
- **AniList's budget is waited for.** A long run would spend AniList's budget, and a disposable
  search is refused when it runs low. The scan waits 30 s and asks again, ten times at most, rather
  than leave releases unjudged.
- **Memory, not disk, for what it judged** ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)):
  what a run judged is for the page while the daemon runs, so it is kept in memory: every taken and
  failed release, the latest 200 skipped, and every skip counted by reason. What a run does write:
  its downloads (`book_downloads`), the titles it follows (`book_titles`), and the file list of
  every release it reads, which Nyaa's file-list cache keeps for good
  ([#163](163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)). Measured 2026-12-19 on 20 live
  English Literature releases from pages 1, 50 and 100: a stored list averages 1.8 KB (median 0.7,
  largest 12.9). A 10-page run writes about 1.3 MB of lists at most, a full 100-page run about 13
  MB, and only for the releases that pass the name filters. A run after a restart reads those lists
  from the cache with no request.

**Don't "fix" by:**
- Sorting by date: the scan would read dead uploads first.
- Asking for page 101 or more: Nyaa answers 403.
- Holding the check lock for the whole run: checks and queued searches would wait for hours.
- Judging with a copy of the daily scan's code: the two would drift.
- Saving each run's verdicts: decision 225; nothing reads them after a restart.
- Running it on a schedule: it is a backfill the user starts with a budget, not a daily job; the
  daily scan takes what is new.

**Amendment (the live dry run of 2026-12-19):** 7 of 150 release pages failed in a row with Nyaa
not answering, and one failed AniList search failed every later release of that title for the rest
of the run. Now the past scan waits 20 s and asks Nyaa again, three times at most
(`pastScanFiles`), the error keeps Nyaa's own reason, and a failed search is tried again on the next
page (`judge` clears `searchFailed`). AniList is asked only with `book_scan_anilist` on
([#294](294-the-book-scans-file-a-release-by-its-kitsu-title.md)); the budget wait applies only then.

**Amendment (see [#296](296-a-book-title-can-be-followed-without-anilist-under.md)):** the past scan still files a followed title's release under that
title, and no longer follows one AniList matches: it writes no `book_titles` row.
