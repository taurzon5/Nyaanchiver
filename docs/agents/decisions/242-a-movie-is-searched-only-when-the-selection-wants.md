# 242. A movie is searched only when the selection wants its episode 1, and a movie AniList lists no episode for gets one

**Location:** `internal/daemon/episodes.go` — `EpisodeList` (the movie branch), the
`len(sel.toDownload) > 0` guard before `resolveMovie` in `processAnimeEpisodes`, and `resolveMovie`
(no made-up episode any more); `internal/daemon/debug.go` — `RunAnimeDebug` uses `EpisodeList` too
(decisions/058); `internal/daemon/sweep_match.go` — `withinStoredWindow`;
`internal/daemon/manual_download.go` — `findEpisodeNode` and `ManualDownloadAnimeWithMagnet`;
`internal/api/endpoint_anime_episodes.go` — the anime page's list. Tests:
`TestMovie_InQBittorrentGetsNoNewTorrent`, `TestMovie_ReleasedGetsNoNewTorrent`,
`TestMovie_WatchedIsNotDownloaded`, `TestMovie_WithNoEpisodeOnAniListDownloadsOnce`,
`TestMovie_WithNoEpisodeOnAniListIsLeftForTheOnlineSearch`,
`TestMovie_WithNoEpisodeOnAniListTakesAMagnetForItsEpisode`,
`TestMovie_WithNoEpisodeOnAniListTakesAnAnimeLevelMagnet`,
`TestHandleAnimeEpisodes_ListsTheEpisodeOfAMovieAniListListsNoneFor`.

**What it looks like:**
- the episode list gets an episode 1 AniList never listed, "aired", for a movie in theaters;
- a movie on the list is not searched on Nyaa every pass any more, even though a better upload may
  be out.

**Why it's right:** a movie used to skip the selection. `resolveMovie` searched every pass, and when
the selection left nothing to download it made up an episode 1 and downloaded the movie's best
upload, with no check that episode 1 was saved, in qBittorrent, released or watched. Found in the
2026-12-07 review and reproduced: a movie already in qBittorrent got a second multi-GB torrent when a
new upload appeared, and its record moved to the new hash, orphaning the first; a watched movie
(progress 1) whose file was gone was downloaded again. A movie AniList lists no episode for
(RELEASING, no total, no airing node) had a second fault: its record was never in the pass's checked
episodes, so with `delete_watched_episodes` on the off-list cleanup deleted it the pass after it
downloaded, and the next pass downloaded it again.

So the movie's one episode goes through the same selection as every episode: `EpisodeList` gives the
movie an aired episode 1 when AniList lists none and the list starts at 1 (a watched movie's list
starts past it), and `resolveMovie` runs only when the selection wants that episode. Saved and in
qBittorrent, released (decisions/119) or watched: nothing is searched. Saved but gone from
qBittorrent: redownloaded, the same rule as any episode (`handleAlreadySavedEpisode`).

A re-upload was never an upgrade path: the old torrent was orphaned, not replaced. Replacing a
downloaded release with a better one is Find again's job (decisions/208), and the automatic upgrade
the `upgrade` airing pick names is step 7's, not built yet (decisions/192).

**Not covered:** Find again (`FindAgainAnimeNow`) still takes episode 1 for any movie whose list is
empty, a watched one included: the user's click asks for it.

**Amendment (2026-12-07):** two more readers take `EpisodeList`. A new anime's local look
(`withinStoredWindow`) took the stored sweep's movie rows for such a movie instead of leaving it to
the online search, against [#194](194-an-anime-the-app-hasnt-seen-gets-a-local-look.md): its episode 1 has no airing date, so it is
left missing for the search queue, as every movie is. The anime page's episode list showed no row
for it, so the movie the check downloaded had nowhere to show; it shows episode 1 now, and the
row's buttons find it (`findEpisodeNode`).

**Amendment (2026-12-09):** the anime page's anime-level Replace with a magnet
(`ManualDownloadAnimeWithMagnet`) takes `EpisodeList` too. It read `anilist.EpisodeList`, so for
such a movie it recorded nothing and answered that no episode aired, after the torrent was already
in qBittorrent; it records episode 1 now, the row the page shows.

**Don't "fix" by:**
- searching a movie every pass "to catch a better release": without the selection it downloads
  again what the user has or watched, and orphans the first torrent;
- making up episode 1 inside `resolveMovie` again: the episode then skips the saved, in-client and
  watched checks, and is never checked, so the off-list cleanup deletes it;
- giving a watched movie its episode 1: `shouldSkipEpisode` would skip it, but a list that starts
  past it is the rule for every anime (`firstEpisodeToConsider`).
