# 27. `saveEpisodesToFile` merges by hand — it uses neither `SaveEpisodesToFile` nor a bare `UpsertEpisodes`

**Location:** `internal/daemon/episodes.go` — `saveEpisodesToFile` and `mergeSavedEpisode`; the two `FileManager` primitives in `internal/files/filemanager.go`.

**What it looks like:** The daemon loads every saved episode, merges field by field, and only then calls `UpsertEpisodes` — when the `FileManager` already exposes two perfectly good one-liners. Either `SaveEpisodesToFile(eps)` or `UpsertEpisodes(eps)` would compile and look cleaner.

**Why it's right:** The three functions have genuinely different semantics and each is wrong on its own here.

- (History: the key used to be `EpisodeID`, the AniList schedule-node id; today it is `EpisodeKey{AnimeID, Episode}` — see #52.) `SaveEpisodesToFile` is **append-only with dedupe by key**: for an ID that already exists it drops the incoming record *entirely*. That was the original bug. On the upgrade path to the embedded client, the rain session boots empty, so `episodeInTorrents` is false for every saved episode and the loop re-downloads all of them — and every one of those updates was silently discarded. The stale record kept `EpisodeNumber: 0` (a field that did not exist before the upgrade, so it deserialises as zero for all pre-existing records) and the stale `EpisodeHash`. The first caused every episode of an anime to be organized as `Anime - E00.mkv`; the second broke `JobOrganize`'s saved-episode ↔ torrent join by hash, so the job retried 20 times over ~2.5h and gave up, forever.
- `UpsertEpisodes` **replaces the record wholesale**. That is exactly what `organizeTorrent` needs when writing `LibraryPaths` back, and it is what makes it wrong here: it would clobber `ManuallyManaged`, a user flag the automatic loop must never clear (clearing it lets the loop delete an episode the user pinned).

The merge is the only place that knows which fields belong to *this* download (hash, number, `IsBatch`, names, totals, date — all taken from the new record), which belongs to the *user* (`ManuallyManaged`, OR-ed so a manual download can still set it), and which is *derived* (`LibraryPaths`, reset to nil because the old paths are the previous release's files — leaving it set would make `organizeTorrent` think the episode was already organized and never record the new torrent's files).

The API handlers in `endpoint_episode_actions.go` reach the same requirement by a shorter route: they call `UpsertEpisodes` directly, never `SaveEpisodesToFile`. Wholesale replacement is safe there — and only there — because every `daemon.ManualDownload*` constructor returns a record with `ManuallyManaged: true` and `LibraryPaths` unset, so the record already carries what `mergeSavedEpisode` would have computed. `handleDownloadEpisode` is the call site that actually needed this: unlike redownload and replace, it does **not** delete the old record first, so append-only dedupe silently dropped the whole update whenever a record already existed. Pinned by `TestHandleDownloadEpisode_UpdatesExistingRecord`, which uses a real `FileManager` over a temp dir — the api package's `mockFileManager` implements both primitives identically and cannot see the difference.

**Amendment (see [#21](021-embedded-torrent-client-hardlink-into-library.md), 2026-11-27):** the
rule holds with qBittorrent as the only client. The bug's history above is the built-in client's
upgrade, whose session booted empty; that client is gone. `LibraryPaths` were hardlinks then and
are the torrent's own placed files now ([#136](136-direct-mode-places-a-torrent-before-the-add-and.md));
either way they belong to the previous release, so the merge still resets them.

**Don't "fix" by:** collapsing the daemon's merge into either primitive; "simplifying" `mergeSavedEpisode` to `merged.ManuallyManaged = existing.ManuallyManaged` (breaks manual download setting the flag on a fresh record); or switching the API handlers to `SaveEpisodesToFile` "for consistency with the daemon". If a future `ManualDownload*` variant stops setting `ManuallyManaged`, the handlers must move to the daemon's merge rather than keep the bare upsert.

**Amendment (see [#209](209-get-now-takes-a-waiting-episode-the-way-the-check.md)):** a second bare `UpsertEpisodes` writes a record with
`ManuallyManaged: false`: Get now, in `applyFindAgain` with `findHow.automatic`. Instead of the
merge it re-reads the saved episodes right before the upsert and drops any episode that gained a
record meanwhile (a Download clicked while Get now was adding its torrent), so it never overwrites
a record and its flag. The window left is the time between that read and the write; the torrent
Get now added then stays in the client with no record. Pinned by
`TestGetNowDoesNotOverwriteARecordSavedMeanwhile`.

**Amendment (2026-12-07, see [#243](243-a-users-download-action-waits-for-a-running-check.md)):** Get now, Download, Redownload,
Replace and Find again now take turns on the check lock, so a Download can no longer land while
Get now adds its torrent, and the window above is closed for them. The re-read before Get now's
upsert stays. When this was written it covered two writers outside the lock, a review accepted
(`AcceptHeld`) and a standalone added with a magnet; both take the lock since the same day too
(#243's amendment), so the re-read is now a safeguard for any writer of episode records that
doesn't take the lock.
