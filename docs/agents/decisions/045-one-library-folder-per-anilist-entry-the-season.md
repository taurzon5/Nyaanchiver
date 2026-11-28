# 45. Folder names keep the season marker; the hardlink era's one-folder-per-ENTRY folders stay as they are

**Location:** `internal/files/librarian.go` — `sanitizeName`/`SanitizeName` (used for the series
folder and the episode file names in `internal/daemon/placement.go`); test
`TestSanitizeNameKeepsSeasonMarker`. The series layout itself is
[#138](138-direct-mode-numbers-seasons-along-the-tv-prequel.md).

**What it looks like:** the "right" layout for Jellyfin/TVDB is one folder per series with
`Season 03/` inside, and the name sanitizer looks like the place to strip "Season 2"/"S2"/"2nd
Season"/"Cour 2" from a title, so every season lands in one folder. And the library has old
folders named after a single season, next to series folders — which looks like a mess to merge.

**Why it's right:** on AniList a series with several seasons **does not exist**. Each season is its
own media, with id, cover, synopsis and episode numbering starting at 1. Until `cd496c3` a
`seasonPattern` in the sanitizer stripped the season marker, joining every season into one folder,
and Jellyfin (with `jellyfin-plugin-anilist`) picked ONE entry for the whole folder — season 1:
every new season showed up with the first's cover and metadata (real report: Mushoku Tensei —
entries 108465, 127720, 146065 and 178789 all landed in `Mushoku Tensei Jobless Reincarnation`).
The grouping was not even coherent: the regex ate "Season 2" but not "Part", so "Season 2 Part 2"
ended up in a fifth folder. So the sanitizer only removes characters a filesystem refuses; it never
decides which seasons belong together.

Since direct mode (the only mode since 2026-11-27,
[#21](021-embedded-torrent-client-hardlink-into-library.md)) the app does group seasons, but
deliberately and elsewhere: one folder per **series**, named after the PREQUEL chain's root, with
`Season NN/` inside, numbered along the chain
([#138](138-direct-mode-numbers-seasons-along-the-tv-prequel.md)) — the user's choice, for metadata
providers that number by season (TVDB/TMDB). It accepts the `jellyfin-plugin-anilist` limitation
described above, and the settings hint says so. When the chain is unknown, the folder falls back to
the anime's own title, marker included, which is what keeps two seasons apart there.

Hardlink mode organized one folder per AniList **entry** (this entry's original rule). Those folders
and their `tvshow.nfo` ([#44](044-tvshownfo-is-written-after-the-hardlinks-never.md), whose
backfill still covers them) stay where they are: the app never moves a library file, and their
records keep pointing at them.

**Don't "fix" by:** reintroducing the season strip in `sanitizeName` "to group the franchise";
deduplicating folders by base title; moving the hardlink era's entry folders into series folders
(their records' `LibraryPaths` and the user's media-server matches point at them).
