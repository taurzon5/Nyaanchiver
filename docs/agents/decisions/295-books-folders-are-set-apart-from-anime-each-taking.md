# 295. Books folders are set apart from anime, each taking one kind of book or both and laying its series in kind subfolders or flat, and Downloads and Configuration show the switcher's section only

**Location:**
- `internal/files/filemanager.go` — `DownloadRoot.BookKinds`, `DownloadRoot.Layout`,
  `RootLayoutKindFolders`, `RootLayoutFlat`, `DownloadRoot.TakesBook`, `Config.BookRootsFor`.
- `internal/daemon/books_download.go` — `bookSeriesDir` (takes the folder: flat or kind subfolder),
  `bookPlacementOf` (the kind from the placement's record), `bookRootOrder` (folders that take the
  kind), `noBooksFolderFor`, `BookTorrents`; `books_past_scan.go` — `scanFoldersAway`; `books_check.go` — `ownedBookVolumes`, `applyBookRule`;
  `books_scan.go` — `scanFilesReason` (no folder for a kind is a skip); `books.go` —
  `SetBookSettings` (a title's own folder must take its kind).
- `api/endpoint_config.go` — `validateDownloadRoots` (the two fields, books folders only);
  `api/endpoint_torrents.go` — `TorrentResponse.Kind`, `BookTitle`, `BookID`.
- `frontend/src/routes/Config.svelte` — `GROUP_SECTIONS`, `shownGroups`, `goToGroup`, the Books
  folders section, the anime-only Download Folders; `routes/BookDetail.svelte` — the folder picker
  lists the folders that take the title's kind; `routes/Downloads.svelte` — `sectionTorrents`;
  `lib/utils/torrentFilters.ts` — `groupKey` for books.

Tests: `TestDownloadBook_KindFoldersAndLayout`, `TestOwnedBookVolumes_FlatFolder`,
`TestJudgeBookScan_NoFolderForAKind`, `TestUpdateConfig_BookFolderKindsAndLayout`, `TestBooks_Settings`,
`TestScanDailyBooks_WaitsForEachKindsFolder`, `TestScanDailyBooks_FolderGoneMidScanKeepsTheMark`,
`TestHandleTorrentsMarksBookTorrents`; component tests
`Config.roots.test.ts`, `Config.books.test.ts` ("anime and books settings apart"),
`Downloads.sections.test.ts`, `Books.test.ts` (the title page's folders).

**What it looks like:** one `download_roots` list in `config.json`, shown as two lists in two
places; a books folder that may hold manga with no `Manga/` folder; and two pages that hide half
the app depending on a switch at the top right.

**Why it's right:**
- **The user's word (2026-12-19):** "add a separate directory options for ebooks", "i want it
  separate from anime", then "book and anime downloads… they should be separate" and "settings
  should be separate for anime and books". Books already never went to anime folders (decisions/228),
  but their folders were set in Library's Download Folders, among the anime ones, with a kind
  select. Now Library lists the anime folders and Configuration → Books its own, so one is never
  edited while looking at the other. `config.json` keeps one list: the disk status, qBittorrent's
  folder test, the path map and the fill order code read every folder from it, and two lists would
  be two places to forget one.
- **A folder can take one kind, and lay its series out flat** (the user asked for both layouts as
  settings). A reader library per folder is how Komga and Kavita work, and a light-novel reader
  (Kavita, Calibre) often isn't the manga one. `book_kinds` absent takes both, `layout` absent
  keeps `Manga/<Series>` and `Light Novels/<Series>`: every folder from before reads as it did, and
  nothing on disk moves. A folder for one kind with `layout: flat` puts `<folder>/<Series>`, so the
  reader's library points at the folder itself.
- **Flat takes one kind.** In a flat folder taking both, a manga and a light novel of one name
  (common: a light novel and its adaptation share the AniList title) would share `<folder>/<Series>`,
  and with `book_count_existing` each would count the other's files as its volumes: the shared
  folder [#291](291-the-daily-book-scan-judges-each-sweep-once-and.md) and
  [#231](231-a-book-torrent-follows-the-oped-pattern-and-lands.md) guard against. So `PUT /config`
  refuses `layout: flat` unless `book_kinds` names one kind, and the settings page offers "Straight
  in the folder" only then (choosing both kinds again puts the folder back on the subfolders).
- **A flat folder's series has no `Manga/` part to tell its kind**, so `bookPlacementOf` reads the
  kind from the placement's `book_downloads` record (it always has one: written before the add,
  decisions/231), and falls back to the prefix only for a placement without one.
- **A title's own folder must take its kind.** `bookRootOrder` already passes over one that
  doesn't, so saving it would be a setting that does nothing: `PUT /books/:id/settings` refuses it
  (`NOT_A_BOOKS_FOLDER`, naming the kind), and the title page offers only the folders that fit.
  Get now, a hand action ([#240](240-with-books-off-nothing-downloads-on-its-own-but-a.md)), is refused the same way when no
  folder takes the title's kind (`GetBookNow`), instead of adding nothing in silence.
- **No folder set for a kind is a skip; a kind's folders away is a wait.** With a manga folder
  only, a light novel the scan meets is skipped and says so ("no books folder takes light novels");
  the manga beside it is still taken. A download picked by hand is refused with that reason. With a
  light-novel folder set but its drive away, the scans judge nothing until it is back
  (`scanFoldersAway`), as with every books folder away ([#291](291-the-daily-book-scan-judges-each-sweep-once-and.md)):
  otherwise the light novels would fail while the manga went on, and the daily scan's mark would
  move past them. A folder that goes away mid-scan stops it and keeps the mark for as long as it
  stays away, past the 6-hour retry window too. A full disk still stops a scan, as before.
- **Downloads and Configuration follow the switcher.** The section store already chose the
  navigation (the books spec, section 1); the two shared pages now read it too. Downloads lists the
  torrents of that section only: a book torrent is one with a `book_downloads` record or a book
  placement (`TorrentResponse.Kind`), grouped by its title. Configuration shows the groups of that
  section and the shared ones (Downloads, Torrent Client, General, Logs, Notifications); Priorities
  is anime's. A save whose missing field is in the other section's group, or a link to it (`?group=`,
  Books' "Open Lists" for the reading-list accounts), moves to that section first.

**Don't "fix" by:**
- Allowing flat on a folder that takes both kinds: same-named manga and light novels would share
  a series folder and its owned volumes.
- Splitting `download_roots` into two config fields: every folder check reads one list, and an old
  config would need a migration for no gain.
- Telling a flat placement's kind from its path: it has none.
- Stopping a scan when a kind has no folder set: the other kind's releases would wait for nothing.
- Judging the other kind while one kind's folders are away: the daily scan's mark would move past
  the releases that failed.
- Showing every group in both sections: the user asked for them apart; only what both use is in
  both.
