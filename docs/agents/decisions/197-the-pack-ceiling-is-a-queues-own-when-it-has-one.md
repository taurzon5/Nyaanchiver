# 197. The pack ceiling is a queue's own when it has one, and packs above it are kept flagged for download anyway

**Location:** `internal/files/queues.go` — `QueueLimits`, `DownloadQueue.Limited`;
`internal/daemon/queues.go` — `animeConfig`, `queueSearcherFor`, `animeFallback`;
`internal/daemon/verification.go`, `searchqueue.go`, `standalone.go`, `debug.go`, `preview.go`,
`sweep_match.go`, `findagain.go` and `oped.go` (each judges an anime with `queue.Limited(configs)`,
the last two through `animeConfig`; OP/ED reads only the seeders floor); `internal/daemon/search.go` —
`categoryFallback.batchGB`, `scopes`; `internal/nyaa/categories.go` — `Scope.WithBatchCeiling`,
`Scope.batchTooBig`; `internal/nyaa/nyaa.go` — `TorrentResult.AboveCeiling`, `Scope.floorCount` (`categories.go`), the pack
branch of `ScrapNyaaForAnime`; `internal/daemon/preview.go` — `packsAboveCeiling`,
`TorrentCandidate.AboveCeiling`; `internal/daemon/episodes.go` / `report.go` —
`IssuePacksAboveSizeLimit`; `internal/api/endpoint_queue_limits.go`; `src/cmd/cli/queue_limits.go`.
Tests: `TestScrapNyaaForAnime_OversizedBatchDoesNotStopPagination`,
`TestScrapNyaaForAnime_ScopeCeilingReplacesTheGlobalOne`,
`TestProcessAnimeEpisodes_PacksAboveTheCeilingAreReported`, `TestQueueLimits`,
`TestQueueLimitsCommandsHitTheirEndpoint`, the picker and Priorities component tests.

**What it looks like:**
- the size ceilings and the seeders floor are global settings, yet a download queue overrides them
  field by field, and every path that judges an anime builds a copied `Config` for it;
- the search keeps packs above the ceiling in its results after #80 went to the trouble of dropping
  them;
- the pack ceiling is pushed into `nyaa` globally **and** carried by each `Scope`.

**Why it's right:**
- **Per queue.** The user, 2026-11-29: "global default, anime queue overrides" (a queue's own
  values replace the globals for its anime; filters can't touch them). A copied `Config` per anime is
  the narrowest change: every filter, the fallback walk's "found something" and the report already
  read the three fields from it. `Limited` returns `cfg` itself when the queue has none, so the
  default queue judges exactly as before.
- **The ceiling travels with the search.** #80's floor must count what **this** search's anime can
  download; with one pushed global, a queue with a 300 GiB ceiling would stop paging early (its packs
  under 300 counted as unusable) or one with 20 GiB would end the descent on packs it then drops. The
  fallback walk sets its config's ceiling on each scope; the global push stays for calls with no
  config (tests, the package alone).
- **Kept, flagged, not counted.** The procurement spec, step 5: "a pack refused for its size can
  still be downloaded by hand ('download anyway')". A dropped row can't be offered. `AboveCeiling`
  rows don't count toward the floor (#80 holds) and `filterBySize` still cuts them from what the pass
  may take; the whole-title picker lists them after the packs that fit, greyed with a chip, never
  recommended, and its button says "Download anyway" (the hand add has no ceiling, #160). When the
  pack path ran and took no pack, the report adds the limit `packs_above_size_limit` (how many, the
  ceiling) and the anime's page links it to the picker: the user's choice of "picker and anime page".

**Don't "fix" by:**
- Dropping the flagged rows in the scrape again: download anyway has nothing to offer.
- Counting them toward the pagination floor: #80's One Piece trap.
- Reading the pushed global ceiling where a scope carries one: a queue's packs are judged by the
  wrong ceiling.
- Putting the limits in `anime_settings` or in filters: the user chose the queue.
