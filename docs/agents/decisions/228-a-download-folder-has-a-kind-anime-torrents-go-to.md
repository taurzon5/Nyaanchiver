# 228. A download folder has a kind: anime torrents go to anime folders only, and a list of books folders alone leaves the library to anime

**Location:**
- `internal/files/filemanager.go` — `DownloadRoot.Kind`, `RootKindAnime`, `RootKindBooks`,
  `Config.Roots` (anime), `Config.BookRoots`, `Config.AllRoots`, `Config.HasAnimeRoots`.
- `internal/api/endpoint_config.go` — `validateDownloadRoots`, the incomplete folder's probe and
  `validateQBittorrent`'s path map (`AllRoots`); `endpoint_torrent_client.go` — `qbitTestFolders`
  (`AllRoots`); `endpoint_anime_settings.go` (the anime folder override); `endpoint_status.go` —
  `StatusDisk.Kind`; `endpoint_shoko.go` — `setImport` (anime folders only).
- `internal/daemon/helpers.go` — `RootDisks`; `health.go` — `roomiestRoot` (`HasAnimeRoots`);
  `placement.go` — `availableRoots` (`Roots`).
- `frontend/src/routes/Config.svelte` — `hasAnimeRows` (the library row, its
  hint, the Shoko lines); `components/AnimeRootPicker.svelte`.

Tests: `TestRoots_BooksFoldersNeverTakeAnime`, `TestUpdateConfig_BooksFolderStaysOutOfTheLibrary`,
`TestUpdateConfig_BooksFolderIsNeverNamedLibrary`,
`TestPutAnimeSettings_Root`, and the `Config.roots` and `AnimeRootPicker` component tests.

Amends [#154](154-several-download-roots-each-placement-records-its.md).

**What it looks like:** `Config.Roots()` no longer returns `download_roots` as listed. It skips the
books folders, and when nothing is left it returns the library, as it does for an empty list. Three
functions answer "which folders", and the obvious one, `Roots`, is the one that leaves folders out.

**Why it's right:** books get download folders of their own (the books spec, section 8: Komga reads
`<root>/Manga/<Series>/` and `<root>/Light Novels/<Series>/`), decided on 2026-12-05 for build step 3.
Every anime caller of `Roots()` (`availableRoots`, so `rootOrder`, the disk budget's `check` and
`reserve`, the disk alert, Shoko's folders) must keep seeing anime folders only:
- **A books folder in `Roots()`** would take anime torrents: the budget fills the first folder with
  room.
- **A list of books folders alone** would otherwise be the whole list, and anime would lose the
  library: "the library is a root only while the list is empty" ([#154](154-several-download-roots-each-placement-records-its.md))
  becomes "while no anime folder is listed".
- **What must see every folder reads `AllRoots()`:**
  - the disk status (each disk with its `kind`);
  - qBittorrent's folder test and its path map;
  - the incomplete folder's probe;
  - `RootNamed` and `RootMinFreeGB`.

  Books are torrents in the same qBittorrent, and they use the same incomplete folder.
- **A books folder is not the library, nor inside it, nor around it.** Jellyfin or Shoko scanning
  the library would read `Manga/` as a show. Next to it is fine.
- **A books folder is never named `library`** (`validateDownloadRoots`). While no anime folder is
  listed, `Roots()` holds the library under that name, and `RootNamed` (so a title's own folder)
  would find it before the books folder. Refused always, not only while no anime folder is listed:
  removing the last anime folder would bring the clash back.
- **The anime folder override names an anime folder only.** The per-anime picker leaves books
  folders out.
- **`kind` absent is anime.** Every folder saved before the field keeps its meaning, and the
  settings page saves an untouched folder without the field.

**Don't "fix" by:**

- **Returning `download_roots` whole from `Roots()`** "because the caller can filter". Every anime
  caller would have to, and the first one that forgets sends anime into the Manga folder.
- **Dropping the library when only books folders are listed.** Anime would have nowhere to go.
- **Reading `AllRoots()` in `availableRoots`**, or anywhere a torrent's folder is picked.
- **Allowing a books folder inside the library** "because it's a separate folder anyway".
- **Writing `kind: "anime"` on every folder.** Absent means anime, and an older version reads the
  folder the same.

**Amendment (see [#295](295-books-folders-are-set-apart-from-anime-each-taking.md)):** a books folder can narrow itself to one kind of book (`book_kinds`) and
put its series straight in it (`layout: flat`); books go to the folders that take their kind,
`Config.BookRootsFor`, a fourth "which folders" function beside the three above. The Takes select
is gone from Library: the books folders are set in Configuration → Books (a new books folder is
kind `books` from the start), apart from the anime folders in Library, which lists anime folders
only; `config.json` keeps both in the one `download_roots` list. Each list's empty or repeated
name is a save error of the group that lists it.
