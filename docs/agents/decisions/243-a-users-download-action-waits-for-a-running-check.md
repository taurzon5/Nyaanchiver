# 243. A user's download action waits for a running check, holding the check lock from its reads to its save

**Location:** `internal/daemon/searchqueue.go` — `holdCheckLock` (polls every second), the exported
`HoldCheckLock`; `internal/daemon/findagain.go` — `GetEpisodeNow`, `FindAgainEpisodeNow`,
`FindAgainAnimeNow` (take a `ctx`); `internal/daemon/standalone.go` — `DownloadStandaloneAnime`
(Download now) and `DownloadStandaloneAnimeWithMagnet` (a standalone added with a magnet), both
take a `ctx`; `internal/daemon/review.go` — `AcceptHeld` (takes a `ctx`);
`internal/api/endpoint_episode_actions.go` — `holdCheckLockFor` in
`handleDownloadEpisode`, `handleRedownloadEpisode`, `handleReplaceEpisodeWithMagnet`,
`handleReplaceAnimeWithMagnet`; `internal/api/endpoint_episode_batch.go` —
`handleBatchRedownloadEpisodes`; `internal/api/client.go` — those calls use `sendSlow`. Tests:
`TestGetEpisodeNowWaitsForARunningCheck`, `TestDownloadActionsGiveUpWhenTheRequestEndsDuringACheck`,
`TestHandleDownloadEpisode_WaitsForARunningCheck`, `TestAcceptHeldWaitsForARunningCheck`,
`TestDownloadStandaloneAnimeWithMagnetWaitsForARunningCheck`.

**What it looks like:** an HTTP request that blocks, for as long as a check runs, before it does
anything; the search queue's lock taken by API handlers; a click that answers seconds late.

**Why it's right:** a check reads the saved episodes once at its start and writes its new records at
its end (decisions/067), and its write merges over whatever record the episode has by then
(`saveEpisodesToFile`). A user's download that lands in between (Download, Get now, Find again,
Download now, all found in the 2026-12-07 review) is overwritten: the check, which saw the episode
missing, added its own torrent, and its save points the episode at it. Two torrents of one episode,
and the user's hand-picked one has no record. The search queue's worker already avoided this by
holding the check lock for each search (decisions/191), and a book's search now waits the same way
(decisions/232). A user's action now does too: it waits for a running check, then reads and writes
with the check's result in hand, and a check triggered meanwhile is refused and kicked once the
action lets go (decisions/067). Get now then finds the episode downloaded (`ErrEpisodeNotWaiting`),
Find again compares with the release the check took, and Download now sees the check's records.

The lock covers the action's reads through its save. For the daemon's own functions that save their
records the lock is inside them; for Download, Redownload and Replace the API handler saves (and
removes the old download first), so the handler holds it, through `HoldCheckLock`.

The wait lasts while the request lives (its context): a client that gives up leaves nothing half
done. The CLI's 30 s default would give up behind a long check, so those calls use the slow
timeout. `holdCheckLock` polls every second (5 s before): a click waits little past the check's end.

**Known limit:** Download over an episode the check took while Download waited still adds the
user's pick and moves the record to it, as Download over any downloaded episode does; the check's
torrent keeps no record. Redownload and Replace remove the current download first, so they don't.

**Amendment (2026-12-07):** the review accept (`AcceptHeld`) and a standalone added with a magnet
take the lock too; they were left out on the belief that a running check can't touch what they
write. It can. A check saw the held episodes missing, so its end of pass (`syncHeld`) held the
release the user had just accepted again, a large one with a second `approval_needed`, and a sure
release it found for them got the records. The magnet add's anime can be the check's too: the add's
guard reads a failed AniList fetch as "nothing tracked", and Download now, which the same guard
lets through, already waited for that reason.

**Don't "fix" by:**
- answering "a check is running, try later" instead of waiting: the user clicked to have it now,
  and the check ends in seconds;
- taking the lock only around the add: the check's save comes after it, and the user's record
  must be written after the check's;
- waiting with `context.Background()`: a request the client abandoned would still download later.
