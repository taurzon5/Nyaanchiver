# 19. Disk space is read via OS stat on `CompletedAnimePath`

**Location:** `internal/files/diskspace_unix.go`, `internal/files/diskspace_windows.go`;
`internal/api/endpoint_status.go` (`handleStatus`); `internal/daemon/helpers.go`
(`checkRootBudgetSpace`); `internal/daemon/health.go` (`diskAlertVolume`, `roomiestRoot`).

**What it looks like:** Reading disk space with a raw platform-specific filesystem syscall on a
local path, when qBittorrent's API already reports `free_space_on_disk` and a portable Go library
might seem cleaner.

**Why it's right:** The dashboard needs both total capacity **and** free space — the disk card
shows both; the syscall pair (`Statfs` / `GetDiskFreeSpaceEx`) is the direct way to get both.
qBittorrent's `free_space_on_disk` reports only free space, only for its own default save path,
and as qBittorrent sees it — which may be another machine or container, through
`qbittorrent_path_map`. The app writes every torrent straight into the library (or a download
root, or the incomplete folder), so the volume that matters is the one the app itself sees at
those paths. `handleStatus` swallows stat errors (empty/unreadable `CompletedAnimePath`) rather
than surfacing them, so a bad path just hides the disk card instead of breaking
`/api/v1/status`.

With `incomplete_path` on another drive, downloads are written there first, so that drive is
stat'ed too (`checkRootBudgetSpace`, `GET /status` `incomplete_disk_*`, the `disk_low` alert's
`diskAlertVolume`) ([#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md)). With
several download roots, each root's volume is stat'ed for its own disk guard and its line in
`GET /status`; the `disk_low` alert watches the root with the most room above its own floor
(`roomiestRoot`), and the library's volume only when no anime download folders are listed (a list of books folders alone counts as none, [#228](228-a-download-folder-has-a-kind-anime-torrents-go-to.md))
([#154](154-several-download-roots-each-placement-records-its.md)).

This entry first compared OS stat with qBittorrent's API back when qBittorrent was the client,
then with the built-in client that had no such API. qBittorrent is the only client again
([#21](021-embedded-torrent-client-hardlink-into-library.md)), and OS stat stays for the reasons
above.

**Don't "fix" by:** reading `free_space_on_disk` from qBittorrent's `sync/maindata` instead (no
total, wrong host when qBittorrent runs elsewhere, one path only); stat'ing only the library when
an incomplete folder or download roots are set.
