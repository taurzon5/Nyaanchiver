# 291. The daily book scan judges each sweep once and takes a release AniList doesn't know under its name's title, told apart by name instead of an id

**Location:**
- `internal/daemon/books_scan.go` — `scanDailyBooks` (once per sweep, the saved mark, the retry
  window), `judgeBookScan` (the verdicts, the groups), `scanNameReason`, `scanFilesReason`,
  `followedScanTitle`, `anilistScanTitle` (the strict AniList match), `unmatchedBookMedia`,
  `GetBookScan`.
- `internal/daemon/books_download.go` — `sameBookTitle`, `bookTitleKey`, and their callers
  `bookPlacementOf`, `bookRootOrder`, `bookDownloadsOf`.
- `internal/daemon/books_check.go` — `applyBookRule` (takes the origin), `bookFileList`.
- `internal/daemon/books.go` — `BookVerification` (runs the scan before `matchSweptBooks`);
  `internal/daemon/sweep.go` — `sweepCategories` (reads English Literature for the scan too).
- `internal/files/books.go` — `BookScanStore` (the `book_scan` table), `BookOriginScan`;
  `files/filemanager.go` — `book_daily_scan` and the `book_scan_*` filters;
  `api/endpoint_config.go` — `validateBookScan`.

Tests: `TestJudgeBookScan_Verdicts`, `TestJudgeBookScan_UnmatchedOff`, `TestScanNameReason`,
`TestScanDailyBooks_EachSweepOnce`, `TestScanDailyBooks_WaitsForTheBooksFolder`,
`TestSweepCategories_DailyScan`, `TestSameBookTitle`, `TestUpdateConfig_BookScanFilters`.

**What it looks like:** the books spec's firehose (section 9), with three choices that read odd.
The scan runs inside every book check yet does its work once a day. It downloads a release that no
AniList title matches, with no title id at all, where the rest of the books side keys everything on
the AniList id. And the AniList match it does make is stricter than the followed titles' one.

**Why it's right:**
- **Once per sweep, with the mark on disk.** The sweep reads each upload once (decisions/190), and
  the scan judges the sweeps read since the last one it saved (`BookScan.SweepReadAt`), then saves
  that mark with its verdicts in one row, once per sweep (decisions/225). Every check passes over
  it in a map lookup. A restart doesn't judge a sweep again, so a release the user deleted isn't
  taken back. The first scan judges the newest sweep only: what came before is a past scan's job,
  which the user set apart for later.
- **What has to wait, waits.** With no books folder there, nothing is judged and the mark stays, so
  the day's uploads wait for the drive instead of being skipped. A release whose files Nyaa
  couldn't show, or whose title AniList couldn't be searched for, leaves the mark where it was:
  the same sweep is judged again after `bookScanRetry`, and a release it took the first time reads
  as taken again from its record (origin `scan`), with nothing added twice. A try that has to be
  retried isn't saved: the page reads it from memory (`bookScanRetrying`), so a failing sweep
  doesn't rewrite the row every 30 minutes. After `bookScanRetryWindow` the failures are saved and
  the scan moves on, so a page that is gone isn't asked for forever. A full disk is saved as failed
  at once, with every release of the sweep not added yet, each with why: the next sweep's releases
  wait for the same disk.
- **AniList is optional, as the user chose (2026-12-19).** The spec had a release with no match
  wait in To review; the user said "anilist match is optional, scrape every day". So one with no
  match is downloaded too (`book_scan_unmatched`, on by default) into `Manga/<its name's title>` or
  `Light Novels/<…>`, with media id 0. Such releases are told apart by name: `sameBookTitle`
  compares the name with case and punctuation left out when both ids are 0. Without it, every
  id-0 title would read as one: the second unknown series would join the first one's folder and
  count its volumes as owned. Through the same lookups, an unknown title's later volumes skip what
  its earlier releases hold, so the same volumes aren't taken twice from two uploads.
- **The fixed rule decides, for every group.** The scan groups the day's releases by title (a
  followed one, one AniList knows, or one known by name) and hands each group to `applyBookRule`
  with origin `scan`. Of `Saint 001-013 as v01-03 (Oak)` and its `(Oak-AVIF)` twin, the rule takes
  one; a release of volumes the title owns is skipped. A matched title AniList knows is followed
  once something of it is taken, as the spec says, through `followBookMedia` (FollowBook's second
half, with the media the search read): it is followed **by hand**
  from then on, so it shows Stop following and `book_left_list` never applies to it (it is on no
  list). Stopping it keeps its files, as for any title added by hand.
- **A strict match for titles nobody followed.** Following the wrong title would make the search
  worker download a series nobody asked for, so a title not yet followed matches only when one of
  the release's titles equals one of the AniList names, case and punctuation aside, and the kinds
  agree (the files' kind, not the name's). A followed title keeps the looser matching the sweep's
  offline match uses (`BookReleaseMatches`).
- **Measured:** English Literature had 63 uploads in 8 days (2026-12-11 to 12-19), about 8 a day,
  mostly official digital manga packs. So the scan reads about 8 file lists and makes about as many
  AniList searches a day.

**Don't "fix" by:**
- Judging the sweep rows on every check, as `matchSweptBooks` does: each judgment reads a file list
  and may search AniList, and a release judged again after the user deleted it would come back.
- Advancing the mark when the books folder is away: the day's uploads would be lost, not delayed.
- Using the media id alone in `bookPlacementOf` or `bookDownloadsOf`: every id-0 title would share
  one folder and one set of owned volumes.
- Matching titles nobody follows with `BookReleaseMatches`: it matches either way round by tokens,
  so a short name matches the longer titles that hold its words, and a wrong match follows a title.
- Putting unmatched releases in To review by default: the user chose to download them.

**Amendment (see [#292](292-the-past-book-scan-reads-english-literature-by.md)):** the judging is
`bookJudge` now, in two halves the past scan shares: `judge` reads each row's name, files and title
without a lock, `take` adds each title's releases by the fixed rule. The daily scan still runs
both inside the book check, under the check lock, as before. A release recorded with origin `scan`
reads as taken again only in the daily scan (its retry); the past scan records `past-scan` and
reads any recorded release as already downloaded.

**Amendment (see [#294](294-the-book-scans-file-a-release-by-its-kitsu-title.md), the live dry run of 2026-12-19):** AniList is no longer the scan's
default: `book_scan_anilist` is off, so a release that isn't a followed title's is filed by its Kitsu
title (`book_scan_details`, on) or its own, and `book_scan_unmatched` only matters with AniList on.
With it on and `book_scan_unmatched` on, a search AniList refuses files the release by title
instead of failing it; with `book_scan_unmatched` off it still fails it, and the sweep is judged
again, since then only AniList may take it. A retry of a
sweep keeps the verdicts the try before settled (`settled`) and judges only what failed. A release
named with bare numbers only takes its volumes from its files' marked ones (not from a file that is one
chapter of a volume: `heldVolumes`,
[#226](226-a-book-releases-bare-number-is-left-unmarked-the.md)), and a single numberless
file of a one-shot is volume 1.

**Amendment (see [#295](295-books-folders-are-set-apart-from-anime-each-taking.md)):** "what has to wait" covers each kind: with the manga folder there and the
light novels' away, the scans judge nothing until it is back (`scanFoldersAway`, for the kinds
`book_scan_kinds` takes that have a folder set), since the light novels would fail while the manga
went on and the mark would move past them. A folder that goes away mid-scan stops it and keeps the
mark for as long as it stays away, past `bookScanRetryWindow` too (a retry, which then waits at the
gate). A kind with no books folder set is skipped, saying
so, not waited for. The series folder is `Manga/<title>` or `Light Novels/<title>` in a folder with
the default layout, `<title>` in a flat one, which takes one kind only, so a same-named manga and
light novel share it only once a flat folder is switched to the other kind
([#295](295-books-folders-are-set-apart-from-anime-each-taking.md)).

**Amendment (see [#296](296-a-book-title-can-be-followed-without-anilist-under.md)):** the daily scan is independent of the followed titles. A release of
one is skipped ("a title you follow, which downloads on its own") and left to `matchSweptBooks` and the
search queue, so nothing of it is taken twice; the scan files it under the title only when those would
miss it (`book_sweep_literature` off, or a release only Kitsu shows to be the title's). A match with
AniList's title is filed under it but followed by nobody. Following a title gives it the releases the
scans took of it before.
