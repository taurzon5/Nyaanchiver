# 25. The app connects to qBittorrent at startup, independently of the daemon loop

**Location:** `cmd/daemon/main.go` — `ensureStartupSession`, called right after `jobQueue.Start()`;
`internal/daemon/verification.go` — the `backend.Ensure(configs.CompletedAnimePath)` call inside
the verification pass.

**What it looks like:** `Ensure` is called once at startup and again on every verification pass,
which reads like a redundant call that could be dropped from one side. (It is called elsewhere too,
each time just before the backend is used: before every add (`readyToAdd`,
[#284](284-every-path-that-adds-a-torrent-into-the-library.md)), by the books check, and by a config
save that changes the seeding settings. Those are not what this entry is about.)

**Why it's right:** The startup call and the pass's call serve different purposes and both are
needed.

- **Startup call:** qBittorrent seeds on its own, whatever the app does, but the app's side of
  the connection is what turns qBittorrent's state into the app's events: completions (organize,
  the `.part` renames, the move out of the incomplete folder), failures (`HandleTorrentFailure`),
  the managed queue and disable_seeding's upload floor. If only the verification pass connected,
  stopping the daemon loop from the WebUI (or booting with it stopped) would mean no polling at
  all: a finished torrent would keep its `.part` names, so the media server never sees it, until
  the loop runs again. Connecting at startup makes this a property of the *process*, not of the
  loop. `SetMaxActiveDownloads` and `SetUploadDisabled` run before it, since `Ensure` applies them
  when it connects.
- **Verification-pass call:** the daemon must be able to boot with an incomplete config (no
  `completed_anime_path`), or with qBittorrent not reachable yet. In that case the startup call
  logs and does nothing, and the pass's `Ensure` is what connects once it can. It also handles a
  changed `completed_anime_path` or qBittorrent setting at runtime (reconnect), pings qBittorrent
  every pass so a qBittorrent that went away fails the pass instead of the pass reading a stale
  snapshot, and is where the `created == true` return feeds startup reconciliation.

Ordering detail: `ensureStartupSession` runs **after** `jobQueue.Start()`. The first poll can fire
a completion immediately, and `Start()` loads the persisted job list *over* whatever is in memory
— enqueueing before it would silently discard the job. The shutdown defers keep their LIFO order
(`jobQueue.Stop()` drains organize jobs that still use the backend, then `torrentManager.Close()`
stops the polling); do not reorder them. `RetireRain` runs earlier in `main.go`, before the job
queue starts ([#21](021-embedded-torrent-client-hardlink-into-library.md)).

This entry was written for the built-in client, whose seeding stopped with the session; with
qBittorrent the seeding no longer depends on the app, but the events still do, so both calls stay.

**Don't "fix" by:** removing the `Ensure` from the verification pass (breaks the incomplete-config
boot, a qBittorrent that comes up after the app, and reacting to setting changes), removing the
startup call (completions wait for the loop), moving startup reconciliation out of the
verification pass, or calling `ensureStartupSession` before `jobQueue.Start()`.
