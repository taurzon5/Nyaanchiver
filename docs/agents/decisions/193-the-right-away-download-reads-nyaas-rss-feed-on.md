# 193. The right-away download reads Nyaa's RSS feed on every check, only for airing anime that have it on

**Location:** `internal/nyaa/rows.go` — `ReadFeed`, `parseFeed`, `feedURL`, `feedMagnet`,
`nyaaTrackers`; `internal/daemon/sweep_match.go` — `rightAway`, `newCheckRows` (the feeds),
`offlineFor`; `internal/files` — `Config.RightAwayAiring`, `DownloadQueue.RightAway`;
`internal/api/endpoint_procurement.go` — `PUT`/`DELETE /queues/{id}/right-away`;
`internal/api/endpoint_queues.go` — `Queue.RightAway`; `cmd/cli/sweep.go` — `queues right-away`.
Tests: `TestParseFeed`, `TestRightAwayReadsTheFeedForAiringAnime`, `TestQueueRightAway`.

**What it looks like:**
- the check, which otherwise never goes online
  ([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)), reads one RSS feed per category
  every `check_interval`;
- the feed's rows are matched only for an airing (`RELEASING`) anime whose queue has right-away on,
  not for every anime;
- the feed's magnet is built by the app from the info hash, with a fixed tracker list;
- right-away is off by default, and the default queue has no setting of its own.

**Why it's right:** the user decided on 2026-11-29 (the download procurement spec, step 2, build
details): a separate "right-away download" option for airing anime reads Nyaa's RSS feed (the 75
newest uploads of a category, about 6–9 hours of English-translated) on every check and takes a
matching airing episode at once instead of waiting a day for the sweep; a global setting with a
per-queue override, like the other procurement settings; **off by default**.

- **Only what needs it.** No airing anime with right-away on, no request. With it on, one request per
  first category of those anime's searches: the check's offline searches judge only the first
  category ([#180](180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)'s amendment), so a feed of
  a later one would never be matched.
- **Matched with the sweep.** The feed's rows join the sweep rows the anime is matched against
  ([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md),
  [#192](192-an-airing-episodes-wait-is-measured-from-when-its.md),
  [#194](194-an-anime-the-app-hasnt-seen-gets-a-local-look.md)), judged
  by the same scrapes; a row in both is one release (the magnet dedupes it). The airing wait
  ([#192](192-an-airing-episodes-wait-is-measured-from-when-its.md)) measures from the check's time.
- **A new anime too.** An airing anime the app hasn't seen gets every stored sweep for its local
  look ([#194](194-an-anime-the-app-hasnt-seen-gets-a-local-look.md)) and, with right-away on, the
  feed on top (`TestNewRightAwayAnimeGetsTheFeed`).
- **The magnet.** The feed gives the info hash, not a magnet; the app writes the magnet Nyaa's
  listing would (`dn`, then Nyaa's five trackers in its order).
- **The HEVC/AV1 replacement** of a first release taken this way comes with step 7's upgrades.

**Don't "fix" by:**
- reading the feed for every anime, or when nothing has right-away on: it would be the per-check
  traffic the sweep removed;
- storing the feed's rows as a sweep: the sweep's newest-id point would skip the listing's uploads
  between the feed's oldest row and the last sweep;
- giving the default queue its own value: it is the global setting.
