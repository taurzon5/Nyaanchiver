# 296. A book title can be followed without AniList, under an id of the app's own, and the daily scan leaves every followed title to its own downloads

**Location:**
- `internal/daemon/books_follow.go` — `FollowBookByName`, `followKitsuBook`, `kitsuBookTitle`,
  `ownBookMedia` (the record as a `BookMedia`), `followOwnBook`, `followedTitles` and
  `followedByName` (one title, followed once), `adoptBookDownloads`, `numberFollowed` and
  `numberedByFiles`, `SearchBookTitles` (AniList and Kitsu at once), `followedReleases`,
  `unreadBookStates`.
- `internal/files/books.go` — `KitsuBookIDBase`, `NamedBookIDBase`, `IsOwnBookID`; `BookTitle`'s
  `Names`, `Volumes`, `OneShot`, `Cover`; `BookScanRelease.FollowedID` (never saved).
- `internal/daemon/books_scan.go` — `bookJudge.leaveFollowed`, `followedScanReason`, `followedAs`.
- `internal/daemon/books_download.go` — `sameBookTitle`, `aniListBook`, `bookPlacementOf` (the
  record's title over the placement's); `books_check.go` — `joinTwins`, `observeBooks`.
- `internal/kitsu/kitsu.go` — `Get`, `Manga.Abbreviated`.
- `api/endpoint_books.go` — `POST /books {name, kind}`, `GET /books/search`; `cmd/cli/books.go` —
  `books add --name`; `frontend/src/routes/AddBook.svelte`, `components/books/ScanTitle.svelte`.

Tests: `TestFollowBookByName_Kitsu`, `TestFollowBookByName_NameAlone`,
`TestFollowedWithoutAniList_SweepAndSearch`,
`TestDailyScan_LeavesFollowedTitlesAniListCannotRead`, `TestFollowedBookStates_OwnFollowOverAList`,
`TestFollowedTitle_TakesWhatItsFilesNumber`, `TestObserveBooks_KitsuCountIsNoEnd`,
`TestFollowBook_AdoptsEarlierDownloads`, `TestFollowBookByName_RefusesAnAniListTitlesOtherName`,
`TestDailyScan_FilesWhatTheTitleWouldMiss`, `TestOwnFollow_AndItsReadingListTwin`, `TestSearchBookTitles`, `TestSameBookTitle`, `TestJudgeBookScan_Verdicts`, `TestBooks_FollowByName`,
`TestBooksAddByName`.

**What it looks like:** book ids of a billion and more that no site knows, kept in a table whose key is
AniList's media id; and a daily scan that skips a release it could take, because the title is followed.

**Why it's right:**
- **The user's word (2026-12-22):** "add following in a way that allows for daily and search for
  followed downloads too", then "daily downloads should be separate and independent of followed
  downloads, followed downloads are searched and downloaded like in sweeps". Before, a title was
  followed only from a reading list or by its AniList id, though the user doesn't want AniList to
  matter ([#294](294-the-book-scans-file-a-release-by-its-kitsu-title.md)); the scan took a followed
  title's releases ahead of its own matching; and with `book_scan_anilist` on it followed titles by
  itself.
- **Two ways in, each whole on its own.** Following is a title the user chose: matched against every
  daily sweep (`matchSweptBooks`) and searched by the search queue, whether the scan is on or not, and
  whatever the scan's filters say. The daily scan takes the rest of the day's uploads by its filters
  and follows nothing. It skips a followed title's release and says so; both taking it would put one
  volume in two folders when the two know the title by different names. A title AniList can't be read
  for now is still left alone, by its record's name (`unreadBookStates`). The past scan, started by
  hand for older uploads, still files a followed title's release under it, and follows nothing either.
- **What the scan leaves, the title can take.** The sweep match and the search read a release's name,
  and a one-shot, a series named without its volumes or a bare number isn't numbered there: the scan
  read the files for those, so leaving them would lose them. The followed path now does the same, by
  the same rule (`numberFollowed`, at most `maxBookListReads` lists a title, each kept once read). Two
  cases stay the scan's, which files them under the title by its own settings: a release only Kitsu
  shows to be the title's (named by an abbreviation), and all of them with `book_sweep_literature`
  off, when nothing else reads the sweep for it.
- **An id of the app's own, not a second key.** Records, placements, the search queue, the settings and
  the pages all key a title by one int. A Kitsu title is `KitsuBookIDBase` (1,000,000,000) plus its
  Kitsu id, one known by name only `NamedBookIDBase` (2,000,000,000) plus a hash of kind and name. AniList's
  ids are under a million, so nothing collides, and everything that follows a title works for these
  unchanged. The same title followed again gets the same id, and with it its downloads. Positive, not
  negative: a negative id reads as a flag on the command line and fails every `id > 0` check.
- **The record is all there is.** AniList is never asked about such a title. Its names, count, kind
  and cover are Kitsu's when it was followed. They aren't read again: a series that finishes later
  has no count, and is then wanted by what its releases offer, as any running one. Kitsu's count never
  ends its searches either ([#294](294-the-book-scans-file-a-release-by-its-kitsu-title.md): it can be
  one part's), so a title that has them all is still searched once a week.
- **What was downloaded before is the title's.** Following a title gives it the records of its kind
  under any of its names that no followed title has (`adoptBookDownloads`): what the scans took of it (id
  0), or what a reading list brought before the user unticked it. Their ids are rewritten once, on the
  user's act, instead of comparing names on every read. The placement keeps its old id, so
  `bookPlacementOf` asks the record whose it is, and the next volume joins the folder there is.
- **Named as the scans file it.** The record's name is Kitsu's main title, so its folder is the scans'. Kitsu's
  other titles match its releases, but not the abbreviations: a followed title matches by words
  (`BookReleaseMatches`), and "CSM" or "MM" would match too much.
- **One title, followed once.** Following a title already followed under one of its names, from any
  source, is refused: AniList's titles are known by all of AniList's names, read for it. One that
  comes up on a reading list later is joined to the user's own follow (`joinTwins`), which gets the
  list's names and reading progress and is the one matched and searched, for the list's id too. A
  release picked by hand on the list's page is recorded as the own follow's (`ownFollowOf`), leaving
  the list changes nothing (`book_left_list`), and once the user stops following it the list's title
  gets its volumes (`UnfollowBook`).

**Don't "fix" by:**
- Letting the daily scan take or follow a followed title's release "since it saw it first": the user
  asked for the two apart.
- Asking AniList for an id of the app's own: `GetBooksByIDs` would cache it as a title that doesn't exist.
- Comparing an AniList title's records by name on every read: a scan's id-0 release of the same name may
  be another title. They change hands only when the user follows the title.
- Skipping a followed title's release in the scan for a reason the title's own matching doesn't cover.
- Following by name without asking Kitsu first: the releases go by several names, and a name alone
  finds only its own.
