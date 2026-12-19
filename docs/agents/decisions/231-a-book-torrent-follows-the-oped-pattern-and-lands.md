# 231. A book torrent follows the OP/ED pattern and lands flat in the Komga layout of a books folder

**Location:**
- `internal/daemon/books_download.go` — `DownloadBook`, `addBook`, `organizeBook`,
  `reconcileBooks`, `bookReferencedHashes`, `dropBookDownload`, `bookRootOrder`, `bookPlacementOf`,
  `bookSeriesDir`.
- The hooks: `jobs.go` (`organizeTorrent`), `verification.go` (`reconcileBooks`), `placement.go`
  (`pruneOrphanPlacements`), `helpers.go` (`HandleTorrentFailure`), `episodes.go`
  (`RemoveTorrentWithEpisodes`), `diskbudget.go` (`newDiskBudget`).
- `internal/files/books.go` — `BookDownload`, `BookDownloadStore`, the `book_downloads` table.
- `internal/torrents/placement.go` — `PlacementBook`; `internal/daemon/jobs.go` — `executeJob` (no
  Shoko import for a book).
- `internal/nyaa/book_search.go` — the Literature category names, `SearchBookReleases`,
  `FindBookCandidate`; `nyaa/book_files.go` — `BookFiles`.
- `internal/api/endpoint_books.go` — candidates, a candidate's files, download; `cmd/cli/books.go`.

Tests: `TestDownloadBook_KomgaLayout`, `TestDownloadBook_NeedsABooksFolder`,
`TestBookDownload_Hooks`, `TestPlanFiles_BooksGoFlatIntoTheSeriesFolder`, `TestSearchBookReleases`,
`TestBookFiles_OneFormatPerVolume`, `TestBookFiles_OneFormatPerVolumeAcrossFolders`,
`TestBookFiles_FormatsKeepTheOtherKindsDefaults`, `TestBookFiles_Kind`, `TestBooks_DownloadNeedsABooksFolder`,
`TestBooksDownload`.

**What it looks like:**
- A book torrent gets a record of its own (`book_downloads`) beside `releases`, and six places that
  handle torrents gain a books branch.
- Its files ignore the torrent's folders.
- Books search Nyaa through a function of their own, with category names the anime settings don't
  know.

**Why it's right:** books step 3 of the books spec (slice 4: a release picked by hand). The plan for
the step found what the anime side does with a torrent that has no episode record:
- **The orphan sweep deletes it.** `pruneOrphanPlacements` deletes the files of a placement that has
  no torrent and nothing referencing it. Under disable_seeding, a finished book leaves qBittorrent,
  so its files would go.
- **Organize waits for episode records** and retries 20 times without them, so the `.part` names
  would stay and Komga would see nothing. (Since 2026-12-07 organize finalizes a placed torrent
  with no record of any kind, [#84](084-a-pack-without-a-range-in-its-name-gets-its.md); a book
  torrent still needs its record for the sweep, the release and staying away from Shoko, and is
  never finalized without it, nor while `book_downloads` can't be read.)
- **A failure or a removal would leave the record**, and the volume would read as owned forever.

The creditless OP/ED torrents
([#211](211-a-finished-animes-creditless-openings-and-endings.md)) solved exactly this, so books take
the same pattern:
- the record is written before the add, and taken back if the add fails;
- organize finishes the torrent and releases it under disable_seeding with its files kept;
- it is never handed to Shoko: `executeJob` sends no import for a book hash, whatever folder it
  is in;
- under disable_seeding, a book torrent still in qBittorrent is removed even when its record already
  says released: a crash between the flag and the removal must not leave it there for good
  ([#119](119-disable-seeding-means-no-upload-at-all-and-a.md)). The flag is written first, and only
  when it isn't set;
- a release picked by hand is prioritized, like every manual download; the automatic ones (slice 5)
  wait their turn, as the OP/ED search's do;
- the sweep counts the record as a reference, and an unreadable table means it sweeps nothing;
- a failure (`HandleTorrentFailure`, so a stall drop too) and a removal from Downloads drop the
  record; a torrent that had finished keeps it on an error
  ([#247](247-a-torrent-that-errors-after-it-finished-is-left.md));
- the disk budget sizes a torrent still waiting for its metadata from its record.

**The Komga layout** (the books spec, section 8): `<books folder>/Manga/<Series>/` and `Light
Novels/<Series>/`, one Komga library per kind.
- **Every taken file goes flat into the series folder.** Komga reads each subfolder as a series of
  its own, so a pack's `Vol 1/` folder would split the title.
- **A clash keeps the torrent's own path**, as for anime.
- **A title's next release joins the folder it already has** (`bookPlacementOf`). That is not
  `pinSeriesDir`, which keeps only the folder's base name and would drop the `Manga/` part.
- **The folder comes from `BookRoots`** ([#228](228-a-download-folder-has-a-kind-anime-torrents-go-to.md)):
  first the title's own folder, then the one already holding the series, then the books folders in
  order. Never an anime folder.

**The release, and its files:**
- **The kind comes from the file list** (`BookFiles`, measured: 155 of 160 translated releases).
  A video, an audiobook (until build step 9) or nothing to take is refused.
- **One format per volume**: files whose names differ only by extension are one volume, and the
  most preferred format the release has is taken (`book_formats`; a kind it doesn't list keeps its
  defaults, and case doesn't matter). A name that numbers its book is compared without its folder
  (a pack may keep `EPUB/` and `PDF/` apart); one that doesn't keeps it, the folder then being the
  volume (`Vol 1/Title.epub`, `Vol 2/Title.pdf`). Covers and metadata files are not taken.
- **Literature has category names of its own** (`literature-english`…), never the anime ones. An
  unknown anime category reads as `1_2`, and `nyaa_sections` must not accept a books name.
- **The anime ignore list and ranking don't judge book rows.**
- **The search sorts by size**: a weekly series fills its first pages with chapters.
- **The search's rows are kept for 10 minutes**, so listing the candidates and downloading one
  costs a single search.

**Not done yet:** the plan's `books` tag on the torrents in qBittorrent. The backend has no tagging,
so book torrents share the app's category untagged.

**Don't "fix" by:**

- **Giving a book torrent episode records**, "volumes as episodes": the anime cleanups delete them
  (#229).
- **Keeping the torrent's folders** (`PlacementPack`) for books.
- **Writing the record after the add**: between the two, the sweep would see an unreferenced
  placement.
- **Searching books through the anime scopes**, or adding the Literature codes to `categoryCodes`.
- **Pinning a book series with `pinSeriesDir`.**
- **Handing a book torrent to Shoko.**

**Amendment (see [#240](240-with-books-off-nothing-downloads-on-its-own-but-a.md)):** a release picked
by hand, and a title's search now, download with `books_enabled` off too, unless
`books_hand_downloads` is off as well: the switch starts the app's own book machinery, not the hand
actions.

**Amendment (see [#295](295-books-folders-are-set-apart-from-anime-each-taking.md)):** "lands flat" above is the files flat inside the series folder; the
series folder itself sits in the Komga layout's `Manga/` or `Light Novels/` subfolder, a books
folder's default, or straight in the folder with that folder's `layout: flat`. The folder comes from
`BookRootsFor(kind)`, the folders that take the title's kind: the title's own folder counts only if
it takes the kind, and `PUT /books/:id/settings` refuses one that doesn't. A title's next release
finds its folder by the placement's record kind (`bookPlacementOf`), since a flat path doesn't say.
