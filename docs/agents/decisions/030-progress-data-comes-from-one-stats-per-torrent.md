# 30. Progress data comes from one qBittorrent `sync/maindata` snapshot the backend keeps, and the web UI pulls it only while a screen is open

**Location:** `internal/torrents/qbittorrent.go` — `loop`/`poll` (`sync/maindata` every
`pollInterval`, 2 s, merged by `mergeLocked`), `List`/`Get` (read the merged snapshot through
`toInfoLocked`, no request to qBittorrent), `qbitIsComplete`, `qbitStatusSlug`, `Files` (its own
request, per torrent); `internal/api/endpoint_torrents.go` — `buildTorrentResponse`;
`frontend/src/routes/Downloads.svelte`, `Status.svelte`, `AnimeDetail.svelte`. Pinned by
`TestHandleTorrentsSortsUnfinishedFirstThenAlphabetical` (a stopped, finished torrent is still
`completed`) and `TestQBit_CompletionFiresOnceThenFinalizeRenamesPartFiles`.

Until 2026-11-27 this entry was about the built-in client, whose `Stats()` was a blocking
round-trip into each torrent's goroutine; it now describes qBittorrent, the only client
([#21](021-embedded-torrent-client-hardlink-into-library.md)). The shape of the rule held: one
read per torrent from one source, and the web UI pulls on demand.

**What it looks like:** `TorrentInfo` carries a dozen progress fields filled from one
`sync/maindata` row, and the web UI polls `GET /api/v1/torrents` on a plain client-side timer
while a screen that needs it is mounted, instead of the familiar "push updates over the
existing WebSocket". Three screens poll it independently: `Downloads.svelte` every 2 s
(`POLL_MS`), `Status.svelte` every 5 s (`TORRENTS_POLL_MS`) for the global speed card, since
Status is the default `#/` route, and `AnimeDetail.svelte` adaptively, 2 s while that anime has an
active torrent and 15 s otherwise, re-scheduled with `setTimeout` so the delay can change between
ticks without two timers. All are cleared on unmount.

**Why it's right:**

- **The backend polls anyway, so a request costs nothing.** Completions and failures reach the
  daemon from the same `sync/maindata` poll (`eventsLocked`), so the backend runs it whether or
  not a screen is open. `sync/maindata` is incremental (`rid`): qBittorrent sends only what
  changed. `List`/`Get` read the merged snapshot under the backend's lock, so a screen polling
  every 2 s sends nothing to qBittorrent. Asking qBittorrent per request, or per field, would
  multiply its load by the open tabs.
- **The UI pulls on demand.** No server-side push, no ticker of its own: the endpoint is only hit
  while one of those screens is open.
- **Per-file data stays out of the list.** `Files` is a request to qBittorrent for one torrent
  (`torrents/files`); the list route never calls it. Peers and trackers are not read at all.
- **`Completed` comes from progress, not from the state.** `qbitIsComplete` is "metadata known and
  progress 1": a finished torrent the user stopped is `stoppedUP`, not seeding, and both the
  organize retry and the startup reconciliation gate on `Completed`, so deriving it from the state
  would hide a stopped, finished torrent from organizing.
- **The status is a hand-written slug.** `qbitStatusSlug` maps qBittorrent's states onto the
  app's slugs, the same contract the frontend keeps in `torrentStatus.ts`/`KNOWN_STATUSES`, so a
  new qBittorrent state can't leak raw into the UI. `moving` exists because the app only gives
  qBittorrent a download path for staging ([#145](145-with-qbittorrent-a-staged-torrent-downloads-into.md)).
- **Progress falls back to the piece ratio.** `buildTorrentResponse` uses bytes first and
  `PiecesHave`/`PiecesTotal` (qBittorrent's progress, scaled) when the byte figure is missing. The
  fallback came from the built-in client, which zeroed the bytes of a stopped torrent; it costs
  nothing and keeps a torrent from rendering an empty bar it doesn't have.

The one disk read in `List`/`Get` is `withMoveProgress`, and only for a torrent qBittorrent is
moving into the library; it runs outside the lock.

**Don't "fix" by:**
- Asking qBittorrent from `List`/`Get`, or calling `Files` from the list endpoint.
- Moving the poll to the WebSocket without gating it on connected clients.
- Deriving `Completed` from qBittorrent's state.
- Exposing qBittorrent's state string instead of the slug.
- Dropping the piece-ratio fallback.
