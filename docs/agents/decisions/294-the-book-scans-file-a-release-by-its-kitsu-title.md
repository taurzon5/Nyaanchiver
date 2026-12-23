# 294. The book scans file a release by its Kitsu title, volume count and one-shot kind, and AniList is asked only when the user turns it on

**Location:**
- `internal/kitsu/kitsu.go` — `Search` (Kitsu's manga search, its own `Accept` type, a day's
  cache), `Manga.Name` (canonical first), `Manga.FinishedVolumes`, `Host`.
- `internal/daemon/books_scan.go` — `bookJudge.judge` (the title step: a followed title, AniList
  only with `book_scan_anilist`, then Kitsu with `book_scan_details`, then the name's own title;
  the one-shot rule, `volumeOne`), `detail`, `oneShotMedia`, `tickedFiles`, `bookDetailsSearch`;
  `bookDownloadsOf` (the kind for a title with no AniList id) and
  `bookSeriesDir` (a slash becomes a dash) in `books_download.go`.
- `internal/daemon/books_check.go` — `wantedBookVolumes` (Kitsu's count only adds for a title with
  no AniList id).
- `internal/files/filemanager.go` — `book_scan_anilist` (off), `book_scan_details` (on),
  `book_scan_unmatched` (with AniList on only); `LoadConfigs` (the rc.4 shape migration).
- `internal/daemon/testmain_test.go` — `bookDetailsSearch` refuses in every test unless stubbed.

Tests: `TestJudgeBookScan_KitsuDetails`, `TestJudgeBookScan_KindsCountsAndSlashes`,
`TestJudgeBookScan_AniListOffByDefault`,
`TestJudgeBookScan_AniListRefusedFilesByName`, `TestSearch` (kitsu).

**What it looks like:** a second metadata site next to AniList, which the books side is built on,
used for titles nobody follows, while AniList's matching, the obvious choice, is off.

**Why it's right:**
- **The user's workflow (2026-12-19):** "i will mostly download all series and then get metadata
  for it, maybe some of the releases will need to be downloaded using anilist after all this", and
  "anilist matching does not need to be given importance, look for other sites for details". The
  scans are for filling the books folders; the metadata comes after, in the reader. AniList stays
  the books side's backbone for the titles the user follows (lists, `books add`), and a scan still
  files a release of a followed title under it, matched from memory with no request.
- **AniList was the scans' weak point.** The first live dry run (2026-12-19) had 9 of 20 daily
  releases fail: AniList refused disposable searches to keep its budget after about 20 requests in
  a minute. Off by default, the scans ask it nothing; on with `book_scan_unmatched` on, a refused
  search files the release by title instead of failing it (with it off only AniList may take a
  release, so a refusal still fails it and the sweep is judged again).
- **An rc.4 config keeps its meaning** ([#090](090-there-is-no-configjson-versioning-the-migration.md)): rc.4 matched on AniList always, and
  `book_scan_unmatched: false` meant "only AniList's matches". A config with that and no
  `book_scan_anilist` turns AniList matching on, once (`LoadConfigs`,
  `TestLoadConfigsKeepsAniListOnlyScans`). Accepted: a release rc.4's scan filed under its own name
  (media id 0) doesn't match the Kitsu name its series gets now, so a later release of it may go to
  a second folder and take those volumes again. The scan was off by default and out for hours.
- **Kitsu for the details, measured.** 40 release titles from the dry run, searched on four sites
  through the VPN: MangaUpdates found 36 but its search gives no volume count and mostly the manga
  of a light novel; MangaDex 30, no light novels; Jikan none (it reset every request through the
  VPN); Kitsu 33, with the kind (manga, novel, oneshot) and a volume count for 23. AniList found 32.
  Kitsu needs no key and has no budget to spend.
- **What Kitsu gives the scan:**
  - The name to file under: Kitsu's canonical title, else its English one. Groups name a series
    differently (`Kaette Kudasai! Akutsu-san | Please Go Home, Miss Akutsu!` against `Please Go
    Home, Miss Akutsu!`): by their own names they would land in two folders and download the same
    volumes twice. Under Kitsu's name both are one title, one folder, one set of owned volumes
    (`sameBookTitle`, with the kind: a light novel's records are never its manga's). Canonical, not
    English: the second dry run filed Nagatoro under Kitsu's English "Please don't bully me,
    Nagatoro" and The Eminence in Shadow under "To Be a Power in the Shadows!", old fan
    translations; the canonical title is the one Kitsu curates.
  - The volume count, only once the series is finished (`FinishedVolumes`), so a bare number fits as
    a volume (`volumeFits`) and the title knows what it lacks. It only adds: what the releases
    offer is wanted too (`wantedBookVolumes`, for a title with no AniList id), since Kitsu's entry
    can be one part of a series. Chainsaw Man's main entry is its first part, finished at 11
    volumes: as a cap it held a v01-19 pack to 11 and skipped a v01-20 one as owned (the third dry
    run). A running series' count lags too, so it isn't read at all.
  - The one-shot kind. A single-file release with no number at all (`Goodbye, Eri (2023)
    (Digital)`) was skipped; it is now volume 1 when Kitsu (or AniList, or the followed title)
    says the title is one book.
- **As strict as the AniList match:** a Kitsu entry counts only when one of the release's titles is
  one of its names, case and punctuation aside, and its kind agrees (Kitsu's `novel` with a light
  novel's files). A wrong match would only name a folder wrongly, but a name the metadata step
  then can't find is worse than the release's own.
- **Kitsu decides nothing either:** a failed or empty lookup files the release by its own title. No
  retry, no failed verdict.

**Don't "fix" by:**
- Turning AniList matching back on by default: its budget fails releases, and the user doesn't
  need the match.
- Filing by the release's own title when Kitsu knows the series: one series in several folders.
- Filing under Kitsu's English title first, trusting a running series' volume count, or letting
  Kitsu's count cap what a release offers.
- Letting Kitsu's looser search hits match (a token match): a wrong name for the metadata step.
- Taking a numberless release as volume 1 without a one-shot from somewhere: a complete series
  in one file isn't volume 1.
- Asking Kitsu in tests: `TestMain` refuses it; a test stubs `bookDetailsSearch`.

**Amendment (see [#296](296-a-book-title-can-be-followed-without-anilist-under.md)):** the past scan files a release under a followed title; the daily
scan leaves it to the title's own downloads, unless they would miss it. A match with `book_scan_anilist` on is no longer
followed. Kitsu's titles can be followed themselves, under the name the scans file them by.
