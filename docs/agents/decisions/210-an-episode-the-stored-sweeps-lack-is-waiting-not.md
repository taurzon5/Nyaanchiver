# 210. An episode the stored sweeps lack is waiting, not not-found, until the search queue has searched Nyaa for it

**Location:** `internal/daemon/report.go` — `IssueAwaitingSweep`, `IssueAwaitingSearchQueue`,
`CheckReport.Waiting`, `splitWaiting`, `asNotFound`; `internal/daemon/verification.go` (the split
after `observeQueue`, offline checks only); `internal/daemon/health.go` — `passAlerts.waiting` fed to
`trackEpisodeStuck` as not found; `internal/api/endpoint_last_check.go` (`waiting` never null);
`frontend/src/lib/domain/checkIssue.ts`. Tests: `TestSplitWaitingSaysNotFoundOnlyAfterNyaaWasSearched`,
`TestWaitingEpisodesStartTheStuckClock`.

**What it looks like:** a check that found no release for an episode reports it in a third list
instead of `problems`, under two codes that say "not yet" — and the code depends on the search
queue's state, which the check didn't use to look for the episode.

**Why it's right:** since the checks match the stored daily sweep instead of Nyaa
([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)), an episode released after the
last sweep is missing from every check until the next one, and the search queue only takes it
`search_queue_after_hours` after it aired ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)).
The report still called that `no_torrent_found`, and the anime page said "The last verification
could not download episodes of this anime. No torrent found on Nyaa." for The Laid-Off
Cheat-Granting Mage (207329) episode 9 on 2026-12-01, which was on Nyaa and simply waiting for the
midnight sweep. Nothing had searched Nyaa. Same reasoning as `awaiting_earlier_episode`
([#100](100-an-empty-per-episode-search-waits-before-repeating.md)): a code may not claim a search
that didn't happen.

The split reads the queue as the check left it: an episode not on the queue waits for the sweep
(`awaiting_sweep`); one on it with no queue search since it aired waits for the queue
(`awaiting_search_queue`); one the queue searched since it aired is `no_torrent_found` again, now
true. Only `no_torrent_found` is split: the size and seeder codes come from rows the sweep did
have ([#81](081-report-code-precedence-is-a-cascade-not-a-set.md)). An online check (no sweep store)
splits nothing.

Waiting episodes are not problems, so the anime page's notice, its per-episode mark and the Status
panel, which read `problems`, leave them out; the row already says what the episode waits for
([#209](209-get-now-takes-a-waiting-episode-the-way-the-check.md)). The episode_stuck clock
([#128](128-download-failed-reports-a-real-failure-once-per.md)) still counts them as not found, so an
episode missing two days after it aired is announced exactly as before, sweep or queue included.

An episode the queue searched since it aired, and missed, is a problem again ("No torrent found")
while the anime page's row still says it waits for the queue and offers Get now
([#209](209-get-now-takes-a-waiting-episode-the-way-the-check.md)): both are true, Nyaa was asked
and the queue will ask again.

**Don't "fix" by:**
- Dropping waiting episodes from the report: the CLI's `last-check` and the API would lose why an
  episode isn't there.
- Leaving them out of the stuck clock: the alert would start only after the queue's first miss, a day
  or more later than "two days after it aired".
- Calling the queue's search per episode: the queue keeps one `LastSearchAt` per anime, and "searched
  since this episode aired" is exactly what that answers.
