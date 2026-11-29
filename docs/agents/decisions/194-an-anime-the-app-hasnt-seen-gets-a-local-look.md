# 194. An anime the app hasn't seen gets a local look in every stored sweep, then joins the search queue at once

**Location:** `internal/daemon/sweep_match.go` — `checkRows.isNew`, `allRows`, `offlineFor`;
`internal/daemon/searchqueue.go` — `knownAnimes`, `observeQueue` (`isNew`, `waitingFirst`);
`internal/files/search_queue.go` — `SearchQueueState.Known`, `SearchReasonNew`;
`internal/files/sweeps.go` — `SweepStore.All`; `internal/api/endpoint_standalone_animes.go` —
`StandaloneAnimeRequest.Now`, `StandaloneAnimeAddResponse.Queued`; `cmd/cli/animes.go` —
`animes add --now`. Tests: `TestObserveQueueJoiningRules`,
`TestStandaloneAdd_FollowsTheQueueUnlessNow`.

**What it looks like:**
- a check matches most anime against the last day's sweep, but some against a whole month of them;
- an anime added in the app (Add anime, `animes add` with no magnet) isn't searched: it is tracked
  and the answer says "queued", unless the user asked for **Download now**;
- a new anime keeps its place in the queue with an episode that aired an hour ago, which any other
  anime would only queue a day later;
- at the first start after the upgrade every anime is new.

**Why it's right:** the user decided on 2026-11-27 that newly added anime join the search queue, on
2026-11-29 that the stored sweeps serve "an anime just added (a local look before its search waits
in the queue)", and, asked whether an anime added in the app skips the queue: "follows the queue,
unless user clicks on download now".

- **The local look.** An anime that just appeared (in an AniList or MAL list, or added in the app)
  has never been matched against the stored sweeps; what they hold costs no request. Every check
  after that only needs the last day's.
- **At once, until its first search.** Nothing before the local look looked for it online, so it
  can't wait a day like an episode the daily sweep already looked for; and it keeps its place, all
  its missing episodes, until the queue searched it once.
- **Download now** is the hand action: it searches at once, as the add did before, like the picker
  and a manual episode download, which skip the queue too.
- **The first start** has no `Known` list, so every anime gets the local look and those with an
  episode missing join the queue: the backlog the queue exists for. The first sweep reads the whole
  catch-up window (no newest id yet), and its rows are the last day's for a day.

**Don't "fix" by:**
- searching an anime added in the app at once without "now": the user chose the queue;
- matching every anime against every stored sweep on every check: a month is about 10 000 rows;
- giving a new anime the 1-day wait, or dropping its entry before its first search.
