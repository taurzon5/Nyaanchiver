# 240. With books off nothing downloads on its own, but a release picked by hand and a title's search now still do

**Location:** `internal/files/filemanager.go` — `Config.BooksEnabled`; `internal/daemon/books.go` —
`BookVerification` (returns at once while off); `books_check.go` — `bookSearchStep`;
`searchqueue.go` — `searchQueueStep` (book entries left out while off); `sweep.go` —
`sweepCategories`. Not read by `DownloadBook` (`books_download.go`) nor `GetBookNow`
(`books_check.go`). Tests: `TestBookVerification`, `TestSweepCategories_Literature`,
`TestDownloadBook_KomgaLayout` (books off in its config).

Amends [#231](231-a-book-torrent-follows-the-oped-pattern-and-lands.md).

**What it looks like:** `books_enabled` is off by default, and the docs said "nothing downloads
while it is off". Yet `books download` and `books get-now` add torrents with it off, and no check
of the setting stands in their way.

**Why it's right:** found in the 2026-12-07 review (U13): the code and the docs disagreed, and
either could have been the fix. The docs changed; the code stays.
- **What the switch is for.** It starts the app's own book machinery: the reading lists read every
  check, the automatic volumes of every list title (auto-download is on by default), the search
  queue's book entries, the books worker and the sweep's Literature category.
- **Refusing the hand actions would push the user to turn that on** to download one volume. Every
  title on their reading lists would then start downloading. That costs disk and requests for
  something they didn't ask for.
- **Following a title by hand already works while off** (`books add`), and a release picked by hand
  is the same kind of action: the user names exactly what comes.
- A book torrent added while off is handled as any other: organize, the orphan sweep and the
  removal read its record, not the switch.

**Don't "fix" by:**

- **Refusing `books download` or `books get-now` while books are off** with
  `books_hand_downloads` on (the default).
- **Reading the reading lists or running the automatic volumes while off** "because a title was
  added by hand": the switch is what keeps the lists unread.
- **Gating a book torrent's organize or cleanup on the switch**: a torrent added while off would be
  left half done.

**Amendment (2026-12-07, the user's request):** a second switch, `books_hand_downloads` (on by
default), lets the user turn the hand actions off too: with books off **and** it off,
`DownloadBook` and `GetBookNow` refuse with `ErrBooksOff` (409 `BOOKS_OFF`), so nothing of books
downloads at all. With books on it changes nothing. Following a title by hand still works, since it
downloads nothing. A body without the key keeps the saved value (`keepBookSettings`). Pinned by
`TestBooksOff_HandDownloadsOffRefusesEveryDownload`. Don't "fix" by defaulting it off: that is the
refusal this entry argues against, for every install that never touched the switch.

**Amendment (see [#292](292-the-past-book-scan-reads-english-literature-by.md)):** a third download
the user starts runs with books off while `books_hand_downloads` is on: the past scan, which picks
its releases itself within the budget the user gives it, and follows the titles AniList knows. With
both settings off it is refused with `BOOKS_OFF`, as the other two are. The daily scan is not one of
these: it runs only with books on.
