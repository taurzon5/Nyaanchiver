# 28. A placement never takes over a library file that is already there: it gets the torrent's short hash

**Location:** `internal/torrents/placement.go` — `planFiles` (the `taken(dest) || exists(dest) ||
exists(dest+partSuffix)` branch, `withSuffix`, `shortHash`); `internal/daemon/placement.go` —
`placementRequest` (the `target.episode > 0` term before `episodeFileName`). Pinned by
`TestPlanFiles_ExistingOrClaimedDestinationGetsTheHash` and
`TestPlanFiles_SameFlatNameInOneTorrentStaysUnique` (`internal/torrents/placement_test.go`).

**What it looks like:** when a torrent's destination in the library already exists (or another
torrent's placement claims it), the new file is named `ep [01234567].mkv` instead of `ep.mkv`. Two
files of one episode side by side, one with a hash in its name, look like a bug; replacing the old
file, or reusing it, looks cleaner.

**Why it's right:** the library file IS the torrent's data: qBittorrent writes the torrent straight
to its placed path and seeds from it ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md)).
Pointing a new torrent at a path that already holds a file makes qBittorrent check that file as
this torrent's data and overwrite every piece that doesn't match — someone else's episode (the
user's, or another torrent's) silently destroyed. Replacing it first is no better: it deletes a
file the app may not own and breaks the torrent that seeds it. A unique name keeps both, and the
file map is frozen once made, so the name never changes under a running torrent. The flows where
the user asked for a swap (redownload, replace episode) remove the old torrent and its files first,
so the new release gets the plain name.

The `target.episode > 0` guard is defence in depth for a related failure: AniList has no episode 0,
so a zero unambiguously means *missing data* rather than a real episode. Keeping the raw filename
(unique per release) is strictly better than emitting `Series - S01E00.mkv`, which would collide
across every episode of the anime. [#27](027-saveepisodestofile-merges-by-hand-it-uses-neither.md)
fixes the cause; this guard makes sure no future path reintroduces it.

This entry replaced the hardlink-mode rule, where `Librarian.Organize` made a fresh library
hardlink over a same-named file with different bytes (`os.SameFile` told "our link" from "a
collision"). Hardlink mode and `Organize` were removed on 2026-11-27
([#21](021-embedded-torrent-client-hardlink-into-library.md)): there is no library name separate
from the torrent's data any more, so nothing can be "relinked".

**Don't "fix" by:** dropping the hash suffix and adopting an existing file as the torrent's data
(qBittorrent overwrites it); deleting the existing file to free the name; dropping the `> 0` term
because "the persistence layer guarantees a real episode number now" — the guard exists precisely
because that guarantee is not enforceable at this layer.
