# Books and audiobooks: manga, light novels and audiobooks from Nyaa's Literature, decided step by step

Decided with the user on 2026-12-04. Not built. The first of the sections for what isn't anime
that the [procurement design](2026-11-27-download-procurement-design.md) set apart; it absorbs
[manga-and-novel-downloads.md](../../backlog/manga-and-novel-downloads.md) (the user's request of
2026-11-25). Live action has its own note ([live-action-from-nyaa.md](../../backlog/live-action-from-nyaa.md))
and its own design to come.

## What Nyaa's Literature holds — sampled 2026-12-04

The English-translated (`3_1`) and Raw (`3_3`) feeds, and searches for `one piece` and `epub`:

- **Manga volumes** are the bulk, by a handful of groups that post official digital releases:
  `Drops of God - Mariage v01-16 (2023-2026) (Digital) (Rillant)`,
  `My Hero Academia v04 (Colored) (Digital) (ColouredCouncil)`,
  `New Grappler Baki v01-04 (2026) (Perfect Edition) (Digital) (Rillant)`. About 100–500 MiB a volume;
  packs of tens of GiB. The name rarely says the format; these groups post CBZ.
- **Chapters**: a bare number for a weekly series (`One Piece 1201`, often twice: a scan and a
  `(Digital)` one), ranges for web novels (`Cultivation Chat Group [Ch. 0001-3165][WebNovel].epub`,
  `Martial Peak v1-30 (ch1-3823)`), and weekly bundles across titles
  (`(Partial) Weekly K Manga Chapter Updates - Week 49 2026`).
- **Light novels**: official ones name the publisher (`[Yen Press]`, `[Seven Seas]`,
  `[J-Novel Club]`), fan translations say so (`[Fan-TL]`). Volumes are written every way
  (`v21-25`, `Vol. 10`, `[Volume 1-13+LIGHT!+SWEET!]`, `[Vol.1 - 15, epub]`, `v001`); EPUB is usually
  named, sometimes with PDF or MOBI beside it. About 1–15 MiB a volume.
- **Audiobooks share the category**: `Konosuba ... v01-15 [Audiobook] [Yen Audio] [Ushi & Oak]`
  (4 GiB), `Black Summoner: The Empress Returns Vol. 10 (Audiobook) [Troglodyte]`.
- **Raw** (`3_3`): the Japanese title, then the romaji in brackets:
  `絶対に働きたくないダンジョンマスターが惰眠をむさぼるまで 第01-14巻 [Zettai ni ... vol 01-14]`.

## Measured — 2026-12-04 (build step 1)

**Kinds from the file list** (200 releases: 120 English-translated, 40 Non-English, 40 Raw, their
view pages read 2.5 s apart):

| Category | Told by the file list | What it showed |
|---|---|---|
| English (`3_1`) | **116 of 120** | 93 manga (CBZ), 18 audiobooks, 5 EPUB; 2 with no file list, 1 single `.zip`, 1 `.zst` |
| Non-English (`3_2`) | **39 of 40** | 36 manga, 3 books (EPUB+AZW3, DOCX, one EPUB+CBZ pack); 1 anime video series filed here by mistake |
| Raw (`3_3`) | **0 of 40** | 34 are one `.zip`/`.rar` whose contents Nyaa doesn't list, 6 have no file list |

- Audiobooks hold an `.m4b`/`.mp3` and a cover image per volume. Audio wins over images when
  reading the kind. All 18 were also named `[Audiobook]`/`(Audiobook)`.
- Raw releases can't be read from their files. Their kind comes from the name and the size per
  volume: a manga volume is 50–150 MiB, a light novel's 5–15 MiB. A video file in the list marks a
  release filed in Literature by mistake: skipped.
- 144 of the 200 names mark a volume or chapter. The rest are one-shots and complete works (a
  single book, read as volume 1), French one-volume works, and a magazine issue
  (`ヤングジャンプ 2027 No.01`, skipped like the weekly bundles).

**MangaDex's volume-to-chapter mapping** (20 manga, mostly licensed and popular; its public
`/manga/{id}/aggregate`):
- **English: nearly empty for licensed series.** MangaDex removed their chapters: One Piece,
  Dandadan, Kagurabachi and Sakamoto Days map 0–4 chapters to volumes; Frieren, Dungeon Meshi,
  Vinland Saga and The Summer Hikaru Died map none.
- **All languages: fuller, rarely whole.** Only Oshi no Ko (16 of 16 volumes), Dr. Stone (23 of 26)
  and Berserk (43 of 43, with 271 chapters listed under two volumes) are close to complete. One
  Piece maps 63 of 116 volumes, Spy x Family 15 volumes but 43 of 125 chapters, Frieren 4 volumes.
- **A title search picks the wrong entry**: "My Hero Academia" gave a spin-off, "Spy x Family" a
  one-shot. Checking the AniList id MangaDex keeps with each title would fix that part.

**Not taken: MangaDex doesn't say which chapters a volume covers for most series.** Section 5
changes accordingly.

**Nyaa's Literature search** (`3_1`, 75 results a page): Spy x Family 28 results, Oshi no Ko 15,
Overlord 38, Konosuba 41, Re:Zero 51, Frieren 52, Dandadan 87, **One Piece 838**. Most titles fit in
one or two pages. A weekly-chapter series fills its pages with chapters: One Piece's first page has 7
volume releases. So a volume search on such a title asks Nyaa to sort by size (`s=size&o=desc`),
which brings the packs and volumes first. Its new chapters come from the daily sweep, with no
search.

## Decided

| Step | Question | Answer |
|---|---|---|
| 1 | What counts as downloaded and behind | **Volumes.** A series released only as chapters, and the chapters past its last volume, are downloaded as chapters; a volume covers them once it is out |
| 1 | Which titles | The **AniList** reading list, the **MAL** manga list, titles **added by hand**, and a switch to **take whatever new comes out** (the firehose) |
| 1 | Which files | Books **and audiobooks**, audiobooks as a kind of their own |
| 1 | Reader | **Komga**: a folder per series, a file per volume |
| 2 | Chapters a new volume covers | **All three, as a setting**: the volume replaces them, keep both, or ask in To review (the default, chosen after the measurements) |
| 2 | How wide the firehose goes | **Everything new, filtered** |
| 2 | Audiobooks | **A section of their own** |
| 2 | Languages | **A setting for all of Nyaa's Literature categories, English first** |
| 3 | Picking among releases | **All three, as a setting**: the fixed rule, the ranking lists, or the rule then the lists (default) |
| 3 | Firehose filters | **Both**: simple switches in the section, and the Filters page for finer rules |
| 3 | A series the firehose took | **Not followed**: the user follows it if they want it kept complete (decisions/296) |
| 4 | Audiobooks' titles | **The same sources as books**: lists, the firehose, by hand |
| 4 | File names | **A setting**, off by default: rename for Komga (`Series v01.cbz`) through qBittorrent, seeding on |
| 4 | Where in the web UI | **A section switcher at the top right**: Anime, Books, Audiobooks, Live action |

**Build step 3, decided 2026-12-05** (the questions the code raised; see section 11):

| Question | Answer |
|---|---|
| Where step 3 lands | **A branch** (`books/step-3`), merged once step 3 is complete |
| When books start after the upgrade | **An on/off setting**, off by default |
| Volumes already read | **A setting**: every volume by default, or only those past the reading progress |
| A title that leaves the list (or turns Completed or Dropped) | **A setting**: keep its files and stop following it by default; or delete them; or keep following it |
| Volumes already in the books folder | **A setting**: counted as owned by default (read from the file names), or ignored |
| Large downloads | **The pack ceilings only**: books never wait for "ask first above N GB" |
| A bare number (`Liar Liar 01 (LN)`) | **A volume when it fits**: within the title's volume count and volume-sized; skipped otherwise |
| Searching Nyaa until the firehose | **All three, usable together, each a setting**: the shared search queue, a books worker with its own budget, and English Literature in the daily sweep |

Defaults the user left to the design are marked *(chosen)* below; change any of them.

## Design

### 1. Sections and the switcher

The web UI gets a **section switcher** at the top right: **Anime**, **Books**, **Audiobooks**,
**Live action**. Live action is shown greyed out ("coming later") until its own design is built.
The switcher swaps the sidebar's pages for that section's own: its Status-like list, Add, the
Downloads page filtered to the section, and its settings. The section is remembered per browser.
Shared across sections: **To review** (with a section filter), Notifications, Logs, Report, the
in-app browser, Priorities (one tab per section) and Filters (a section field on each filter).

Anime stays exactly as it is.

### 2. Kinds, read from the files

Three kinds: **manga**, **light novel** (both in Books) and **audiobook** (in Audiobooks). A
release's kind comes from its **file list** (Nyaa's view page, kept as for megapacks,
[decisions/163](../../agents/decisions/163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)), not
from its name, which rarely names the format:

| Files | Kind | Format |
|---|---|---|
| `.cbz`, `.cbr`, `.cb7`, a `.zip` of images | manga | CBZ/CBR |
| `.epub`, `.pdf`, `.mobi`, `.azw3` | light novel (manga when AniList says the title is a manga) | EPUB/PDF/MOBI |
| `.m4b`, `.mp3`, `.m4a`, `.flac`, `.opus`, `.ogg` | audiobook | audio |

A release with several formats (EPUB + PDF) is the format the settings prefer, and its other files
are unticked through qBittorrent's file selection, as a pack's unwanted files are today
([decisions/165](../../agents/decisions/165-a-torrents-files-are-chosen-with-qbittorrents-file.md)).
Name hints (`[Audiobook]`, `EPUB`, `[LN]`) are used only until the file list is read. Raw
releases, whose files Nyaa hides in one archive, are read from the name and the size per volume;
a release holding video is skipped (measured, above).

**Formats wanted** *(chosen)*: manga CBZ/CBR; light novels EPUB first, then PDF; MOBI/AZW3 accepted
only when nothing else exists. A setting per kind.

### 3. Titles

- **AniList's MANGA list** (manga, one-shots, light novels: format `NOVEL`) with its own list
  statuses setting, as the anime lists have (*chosen*: Current and Planning).
- **MyAnimeList's manga list**, through the same account setting as the MAL anime list.
- **Added by hand** from the section's Add screen: a search of AniList's manga titles, then the
  title's every release on Nyaa to pick from (the torrent picker for books).
- **The firehose** (section 9).

Each title has an **auto-download** switch: on for list titles and those added by hand, settable on
any. And a separate **audiobook** switch (*chosen*: off for list titles, on for titles added in
Audiobooks), so a light novel can be read and listened to.

Titles are searched by AniList's manga titles and synonyms. This is the reverse of
[decisions/132](../../agents/decisions/132-season-and-part-are-read-from-the-synonyms-that.md),
which keeps manga and novel titles out of anime searches: the matcher takes the title set by kind.
Raw releases are matched on their bracketed romaji, then on the native title as anime is
([decisions/170](../../agents/decisions/170-the-native-title-is-matched-on-its-own-script.md)).

### 4. Reading a release name

A parser of its own (`release/book.go` once the descriptor split exists, `nyaa/book.go` until
then), pinned by a golden set built from the names above:

- **Volumes**: `v01`, `v001`, `v01-16`, `-v01-v05-`, `Vol. 10`, `Vol.1 - 15`, `Volume 1-13`,
  `Volume 5 & 6`, `第01-14巻`, `vol 01-14`; extras (`SS1-2`, `+LIGHT!`, `GT15`) noted as extras,
  not volumes.
- **Chapters**: `Ch. 0001-3165`, `ch1-3823`, `Chapters 0-50`, and a bare trailing number on a
  title AniList knows to be serialized (`One Piece 1201`).
- **Edition**: Colored, Perfect Edition, Omnibus, Deluxe; regular when none.
- **Source**: `(Digital)` (official digital) or a scan; publisher (`Yen Press`, `Seven Seas`,
  `J-Novel Club`, `Kodansha`…) or fan translation (`Fan-TL`, `[... TL]`).
- **Group**: the last parenthesis of a manga name (`(Rillant)`, `(1r0n, Rillant)`), the last
  bracket of a light novel's (`[Stick]`).
- **Completed**: `[Completed]`, `(Complete)`.
- **Weekly bundles** across titles are skipped: they don't belong to one title.

### 5. What a title has, and what is missing

A title's record is the set of **volumes** it has and the **chapters** past them. AniList gives a
title's volume and chapter counts only once it is finished. While it runs, "missing" is what Nyaa
offers past what the title has: the next volume, or the chapters past the last volume.

**Chapters covered by a volume**, the setting `book_covered_chapters`:
- **replace**: once the volume is downloaded, its chapters' files are deleted and Komga shows one
  file per volume;
- **keep**: both stay;
- **ask** *(default)*: the covered chapters wait in To review with Delete and Keep.

Which chapters a volume covers isn't in its name, and MangaDex doesn't know it for most series
(measured, above). So **replace** needs a mapping the app doesn't have. Instead, a new volume puts
the title's bridge chapters in To review with a cut to confirm: the chapters up to the cut are the
volume's. The first time, the user sets the cut. After that the app suggests one from the title's
own past cuts (its chapters per volume). With **replace** chosen, once two confirmed cuts of a title
agree within one chapter, its later cuts are applied without asking.

### 6. Picking a release

The setting `book_ranking`:
- **rule**: most wanted volumes covered first, then the biggest file;
- **lists**: the books tab of Priorities: groups, official before fan translation, regular before
  colored edition, digital before scan, and the preferred format;
- **rule then lists** *(default)*: most wanted volumes covered, then the lists, then the biggest
  file.

A pack is taken when it covers what is missing (the window rule of anime packs,
[decisions/079](../../agents/decisions/079-pack-choice-asks-does-it-cover-the-window-not-is.md)), its
other volumes' files unticked when the title already has them.

### 7. Languages

`book_sections`, like the anime's `nyaa_sections`
([decisions/180](../../agents/decisions/180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)):
**English-translated** (`3_1`), **Non-English-translated** (`3_2`) and **Raw** (`3_3`), tried in that
order as a fallback, with Trusted only. *Chosen*: English only by default; "all" ticks the three.
A title can set its own.

### 8. Library

- **Books** go to a download folder of their own kind (`download_roots` gain a `kind`: anime,
  books, audiobooks), laid out for Komga: `<root>/Manga/<Series>/` and
  `<root>/Light Novels/<Series>/`, so one Komga library per kind *(chosen)*.
- **Audiobooks** go to their own folder for Audiobookshelf: `<root>/<Series>/<Volume NN>/`.
- **File names**: as released by default. The setting `book_rename` renames through qBittorrent,
  so seeding goes on: `Series v01.cbz`, `Series v01-03.cbz` for a pack file that holds several,
  `Series c1201.cbz` for a chapter, `Series v01.epub`.
- The disk guard, `download_roots` and the folder picker apply. Size ceilings per kind *(chosen)*:
  manga pack 60 GiB, light novel pack 2 GiB, audiobook pack 20 GiB.
- Metadata: none written into the files, which would break seeding. Komga reads series and volume
  numbers from the folder and file names; its own metadata plugins cover the rest.

### 9. The firehose: everything new, filtered

Off by default (`book_firehose`, `audiobook_firehose`). When on, every new Literature upload in the
chosen categories is a candidate. It is read from the daily sweep
([decisions/190](../../agents/decisions/190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)),
which gains the Literature categories, so the firehose costs no extra Nyaa requests.

- **Simple switches** in the section's settings: kinds (manga, light novel), formats, a size range,
  official only, excluded words.
- **The Filters page** for finer rules: a filter gets a section field, and book fields (kind,
  format, edition, source, publisher).
- A candidate that passes is matched to an AniList manga by its title. A match is downloaded and
  its title filed under AniList's (followed by nobody: decisions/296). One with no match waits in To review
  (Follow by name, or Ignore).

**Built 2026-12-19, for books (decisions/291), with the user's changes:** the setting is
`book_daily_scan` (shown as "Daily scan"), off by default, and the AniList match is optional: a
release with no match is downloaded into a folder named after its name's title
(`book_scan_unmatched`, on) instead of waiting in To review. The simple switches are the
`book_scan_*` settings; the Filters page's book fields are not built. Each sweep is judged once; the
first scan judges the newest sweep only. The **past scan** for older Literature uploads still seeded
was built the same day (decisions/292): by hand, most seeded first, within a size budget, with the
same filters. Later that day, after a live dry run and on the user's word ("i will mostly download
all series and then get metadata for it"), AniList matching became a setting, off by default, and
a release is filed by its Kitsu title (decisions/294). Audiobooks' firehose waits for step 9.

### 10. Web UI and CLI

- **Books** and **Audiobooks** each get, through the switcher: a list of titles with their volumes
  and what is missing; a title page (volumes, chapters, releases, its settings); Add; the torrent
  picker; Downloads filtered to the section; and a settings group (kinds, formats, ranking mode,
  languages, covered chapters, rename, firehose).
- **CLI parity** for every endpoint: `books …` and `audiobooks …`, mirroring `animes …`
  ([conventions.md](../../agents/conventions.md)).
- The disk-write rule holds
  ([decisions/225](../../agents/decisions/225-the-app-writes-to-disk-only-what-it-needs-to-run.md)):
  no per-check timestamp in stored records, and the sweep stays once a day.

### 11. Build step 3: titles, library and the fixed rule

What the code needed that the sections above don't say, decided with the user on 2026-12-05 or as
engineering calls in the plan.

**Settings** (`config.json`, through `config set` until step 4's settings group):

| Field | Default | What |
|---|---|---|
| `books_enabled` | `false` | Books on: the reading lists are read, titles checked and volumes downloaded |
| `book_statuses` | `["CURRENT","PLANNING"]` | The AniList and MAL reading-list statuses followed (section 3) |
| `book_read_volumes` | `true` | Download the volumes already read; `false` takes only those past the reading progress |
| `book_left_list` | `keep` | A title that leaves the list: `keep` its files and stop following it, `delete` them, or `follow` it still |
| `book_count_existing` | `true` | Volumes already in the series folder count as owned, read from their file names |
| `book_formats` | manga `cbz`, `cbr`; light novels `epub`, `pdf`, then `mobi`, `azw3` | Section 2's wanted formats, in order |
| `book_max_pack_gb` | manga 60, light novel 2 | Section 8's ceilings; the only size gate (no ask-first) |
| `book_search_queue` | `true` | Book titles enter the shared search queue, after the anime entries |
| `book_search_budget` | `0` | A books worker's own searches per day; 0 runs none |
| `book_sweep_literature` | `true` | The daily sweep also reads English Literature (`3_1`), which the check matches offline |

**Engineering calls:**
- Book titles and downloads have **their own tables** (`book_titles`, `book_downloads`) and their own
  AniList and MAL caches: the anime cleanups delete anything in the anime tables the anime check
  didn't see, and the caches would collide on keys.
- A book torrent follows the **creditless OP/ED pattern**
  ([decisions/211](../../agents/decisions/211-a-finished-animes-creditless-openings-and-endings.md)):
  its record is written before the add, and organize, the orphan sweep, the failure path and the
  removal each read it.
- **A separate book check** runs right after each anime check, under the same lock, with its own
  error: a book problem never fails the anime check.
- **Literature is a section of its own** in the category code: the anime category settings never
  accept its names, and the anime ignore list and ranking never judge its rows.
- **Every kept file goes flat into the series folder**: Komga reads each subfolder as a series.
- **A books folder can't sit inside the anime library** (or the other way round): Jellyfin would scan
  `Manga/` as a show.
- **The same qBittorrent category**, with a `books` tag. *(Built without the tag: the backend has no
  tagging yet; decisions/231.)*
- A **bare number** is the caller's half of
  [decisions/226](../../agents/decisions/226-a-book-releases-bare-number-is-left-unmarked-the.md).

## Build order

1. **Measure** *(done 2026-12-04, above)*: the file-list kind reading on 200 Literature releases;
   MangaDex's volume-to-chapter mapping for 20 series (not taken); how Nyaa's Literature search
   pages.
2. **The parser** and its golden set (section 4) *(built 2026-12-05: `nyaa/book.go`, 300 measured
   names in `nyaa/testdata/book-names.json`; not called yet)*.
3. **Titles and the library**: AniList's MANGA list, the MAL manga list, by-hand titles; the
   `kind` on download folders; the Komga layout. Volumes only, picked by the fixed rule. Its
   endpoints ship with their CLI commands (section 11). *(Built 2026-12-05, decisions/228–232.)*
   In five slices on `books/step-3`:
   1. the `kind` on download folders;
   2. titles added by hand;
   3. the reading lists and the book check;
   4. downloading a chosen release into the Komga layout;
   5. the automatic volumes, by the fixed rule, and the three ways of searching.
4. **The Books section** in the UI and the section switcher. *(Built 2026-12-19: the list, Add book,
   a title's page, its releases with their files, Configuration → Books, and the Anime | Books
   switcher. Downloads and Configuration follow the section (decisions/295, the same day), and the
books folders, set in Books, can each take one kind and lay series out flat. Section 1's shared pages aren't all
   shared yet: To review, Found files, the in-app browser, Gathered and the Blacklist are anime
   pages for now, so the Books navigation leaves them out and opening one switches to Anime; Books
   has no To review of its own yet.)*
5. **Chapters**, and the covered-chapters setting.
6. **Ranking lists** on Priorities, and the ranking mode.
7. **Languages**, and the per-title categories.
8. **The firehose**: the sweep's Literature categories, the simple switches, the Filters page's
   book fields. *(Books' daily scan built 2026-12-19, English Literature only, simple
   switches only; see section 9.)*
9. **Audiobooks**: the section, its folder, the audiobook switch per title, its firehose.

Each step ships on its own; decisions are recorded as they are built.

## Open

- Light novels in the Non-English and Raw categories: whether any are worth a default.
