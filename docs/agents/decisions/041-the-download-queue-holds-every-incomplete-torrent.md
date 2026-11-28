# 41. The app has no download queue of its own: qBittorrent's queue decides what runs, and `queued` and its position come from qBittorrent

**Location:** `internal/torrents/qbittorrent.go` — `qbitStatusSlug` (`queuedDL` → `queued`),
`toInfoLocked` (`QueuePosition` from qBittorrent's `priority`), `Pause`, `Resume`, `Prioritize`,
`PrioritizeAll` (`topPrio` from the last hash, then `start`), `SetMaxActiveDownloads`,
`syncManagedSettings`/`qbitWantedQueue`; `internal/torrents/backend.go` — the `TorrentBackend`
docs of those methods; `internal/daemon/manual_download.go` — `addAndPrioritize`;
`internal/api/endpoint_torrents.go` — `POST /torrents/prioritize` and
`POST /torrents/{hash}/prioritize`. Frontend: `lib/utils/torrentStatus.ts`, `torrentFilters.ts`
(`KNOWN_STATUSES`, `isProblemTorrent`), `routes/Downloads.svelte` (`canPause`/`canResume`/
`canPrioritize`). Pinned by `TestQBit_ManagedQueueFollowsMaxConcurrentDownloads`,
`TestQBit_PrioritizeAllKeepsTheOrderReceived`, `TestHandleTorrentsPrioritizeAppliesTheOrderReceived`,
`TestHandleTorrentsPrioritizeIgnoresUnknownAndCompletedHashes`.

**Reverses** what this entry said until 2026-11-27: the built-in client had a download queue of
the app's own (`torrents/queue.go`), which held every incomplete torrent in `queue.json`, paused
and resumed rain's torrents to keep `max_concurrent_downloads`, and produced the `queued` slug
itself. It went with rain ([#21](021-embedded-torrent-client-hardlink-into-library.md)):
qBittorrent has a queue, and two queues deciding what runs would fight.

**What it looks like:** `max_concurrent_downloads` is a setting the app may ignore, the queue
position on screen is a number the app never computes, and "Resume" on a queued torrent does not
start it.

**Why it's right:**

- **qBittorrent's queue is the only one.** A torrent qBittorrent holds back is `queuedDL`, shown as
  `queued`; its `priority` is the 1-based `QueuePosition`. `QueuePosition` 0 means not queued:
  every running, completed and stopped torrent. The app reaches qBittorrent's queue only when
  `qbittorrent_manage_settings` is on: then `max_concurrent_downloads` becomes qBittorrent's
  `max_active_downloads`, with the seeding and total caps lifted
  ([#144](144-with-qbittorrent-the-apps-torrents-never-have-a.md)). Off, it is the user's
  qBittorrent and its own queue settings apply; the app's setting is ignored.
- **Resume does not mean "start now".** `Resume` starts the torrent and qBittorrent's queue
  decides when it runs; a resume that skipped the queue would punch through the limit the UI shows.
  "Start now" is `Prioritize`: front of the queue, then start. That is why a queued row has both
  Prioritize and Play, and a stopped torrent stays stopped until one of them: qBittorrent's queue
  never starts a stopped torrent on its own.
- **The batch keeps the order received and skips what it can't do.** `PrioritizeAll` gives
  qBittorrent `topPrio` from the last hash to the first, since each call goes in front of the
  previous ones, so the batch ends up in the order the user clicked. N single calls would reverse
  it. Unknown and already-completed hashes are skipped: a list of 12 episodes must not fail whole
  because one finished between the render and the click. The single endpoint keeps its errors
  (`Prioritize` checks before delegating). It is one request, so the result message has no
  `{success} of {total}`.
- **`queued` is not a problem.** `isProblemTorrent` leaves `queued` out with `stopped`: 0 peers is
  what being queued means, and the problems pill would go red every time the limit worked.

**Don't "fix" by:**
- Bringing back a queue in the app (pausing and resuming qBittorrent's torrents to keep a limit):
  it fights qBittorrent's queue, which starts and stops the same torrents.
- Sending `max_concurrent_downloads` to a qBittorrent the app doesn't manage: it is the user's.
- Making `Resume` jump the queue, or `PrioritizeAll` a loop of `Prioritize` (reverses the batch).
- Taking `queued` out of `isProblemTorrent`.
- Putting the queue position inside `statusLabel()` (the same function builds the toolbar status
  filter, where "In queue #7" means nothing), or renumbering rows by group so the numbers become
  contiguous (the gaps say the queue is global).
