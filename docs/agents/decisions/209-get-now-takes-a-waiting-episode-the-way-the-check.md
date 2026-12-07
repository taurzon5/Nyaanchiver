# 209. Get now takes a waiting episode the way the check would and keeps it the app's own download, unlike Download and Find again

**Location:** `internal/daemon/findagain.go` — `GetEpisodeNow`, `findHow.automatic` (in
`applyFindAgain`: `ManuallyManaged: !how.automatic`, an episode with a record left alone, origin
`get_now`); `internal/daemon/searchqueue.go` — `WaitingSweep`, `WaitingQueue`, `QueuedEpisodes`;
`internal/api/endpoint_anime_episodes.go` — `waiting` per episode and `next_sweep_at`;
`internal/api/endpoint_find_again.go` — `handleGetEpisodeNow` (`POST …/episodes/{n}/get-now`, 409
`EPISODE_NOT_WAITING`, the Shoko refusal); `FollowedByCheck` and the watched/followed refusal in
`GetEpisodeNow`; the anime page's principal button in
`frontend/src/lib/domain/episodeActions.ts`. Tests: `TestGetNowRecordsTheEpisodeAsTheChecksOwn`,
`TestGetNowLeavesAnEpisodeWithARecordAlone`, `TestGetEpisodeNowRefusesAnEpisodeNotWaiting`,
`TestGetNowDoesNotOverwriteARecordSavedMeanwhile`,
`TestHandleAnimeEpisodes_SaysWhatAMissingEpisodeWaitsFor`, `TestAnimesGetNow`,
`AnimeDetail.getNow.test.ts`.

**What it looks like:** a third button that downloads one episode now, next to Download (which
already searches Nyaa at once) and Find again (which already takes the best release by the
ranking). Get now is Find again's single-episode search with a different flag on the record, and
it refuses episodes the other two take.

**Why it's right:** the checks match the daily sweep offline ([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md))
and the search queue only takes a missing episode `search_queue_after_hours` after it airs
([#191](191-the-search-queue-runs-the-online-searches-on-its.md)). So a weekly episode released at
noon waits for the midnight sweep. The Laid-Off Cheat-Granting Mage (207329) episode 9 was on Nyaa
by 11:42 on 2026-12-01 and the app would only take it after midnight. The user asked for a button
on each such episode to download it right away. The other two buttons give the wrong result for
that:
- **Download** ignores the size and seeder limits ([#160](160-a-manual-episode-download-ignores-the-size-and.md))
  and records the episode `ManuallyManaged`. The check's deletes then skip it for good (watched
  episodes, an anime no longer tracked), and the page says "won't be deleted".
- **Find again** uses the check's search, ranking and limits, but its records are `ManuallyManaged`
  too ([#208](208-find-again-keeps-the-old-release-until-the-new-one.md)), and it replaces a
  downloaded release.

Get now is what the check would have done after the sweep, only earlier. It uses the same search,
ranking and limits, and saves a record the check treats as its own (`ManuallyManaged` false), so
nothing about the episode differs from one the sweep brought (but for the `airing_pick` wait, below). It never replaces. An episode
already downloaded or blocked is refused (409) before the search. A blocked episode is the user's
"no" ([#32](032-delete-torrentshash-default-is-delete-block-keep.md)), lifted by Download or Find
again, not by Get now. An episode a check took between the click and the search is left alone.
It spends no search-queue budget: the budget paces the app's own searches, and this one is a
click. Nothing replaced means no confirm step.

Only what a check would take: an anime the last check followed (`FollowedByCheck`, the check's own
list: a status it downloads, not blacklisted), from the episode after the watched ones. On any other
anime no sweep brings the episode, and a record the check treats as its own would be deleted by
the next check (`identifyEpisodesNotInWatching`), undoing the click; Download is the way there. An
episode already in Shoko is refused too (the handler asks the last pass's Shoko status): Download
in the menu is for a copy the user really wants ([#147](147-episodes-already-in-shoko-leave-the-list-both.md)).
Get now applies no `airing_pick` wait ([#192](192-an-airing-episodes-wait-is-measured-from-when-its.md)):
the click asks for the episode now. Its record is written with a bare upsert, after re-reading the
saved episodes so a Download clicked meanwhile keeps its manual record ([#27](027-saveepisodestofile-merges-by-hand-it-uses-neither.md)).

The page learns what an episode waits for from `waiting`. `queue` means the anime's search-queue
entry holds the episode; `sweep` covers every other aired, unwatched, missing episode not in Shoko
and not blocked, of an anime the last check followed, with `next_sweep_at` for the time. Before the
first check since the start nothing waits. A right-away anime (RSS) also shows `sweep`:
its next check reads the feed sooner, and the button works the same. Without the sweep store
(tests, debug) nothing waits and the page keeps Download as before.

**Don't "fix" by:**
- Pointing the button at Download: the episode becomes manual and skips the limits, the opposite
  of "what midnight would have brought".
- Pointing it at Find again: manual records again, and a confirm dialog about replacing that
  doesn't apply.
- Letting Get now replace a downloaded episode, or lift a block: Find again and Download do that,
  each with its own semantics.
- Charging the search queue's budget: it would make the click wait or fail when the day's budget is
  spent, and the budget exists to pace the app's own searches.

**Amendment (see [#196](196-a-download-over-the-ask-first-size-waits-for-the.md), [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** "the way the check would" includes the filters, the queue's
own limits, the skipped releases and the ask-first gate: over `ask_first_above_gb` Get now
downloads nothing, answers `ask` and holds the release in To review at once ([#196](196-a-download-over-the-ask-first-size-waits-for-the.md)).

**Amendment (2026-12-07, see [#243](243-a-users-download-action-waits-for-a-running-check.md)):** Get now waits for a running check
(and a running Download, Find again or queued search) on the check lock before it reads anything,
so a Download clicked meanwhile runs before or after it, never during. The re-read before the
upsert stays for the writers outside that lock ([#27](027-saveepisodestofile-merges-by-hand-it-uses-neither.md)).
