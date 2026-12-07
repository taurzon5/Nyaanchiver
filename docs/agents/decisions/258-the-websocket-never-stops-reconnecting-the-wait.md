# 258. The WebSocket never stops reconnecting: the wait doubles up to 30 seconds, and after three failed tries it reports disconnected while it keeps trying

**Location:** `src/internal/frontend/src/lib/websocket/client.ts` — `scheduleReconnect`
(`FIRST_RECONNECT_DELAY_MS`, `MAX_RECONNECT_DELAY_MS`, `TRIES_BEFORE_DISCONNECTED`) and
`disconnect`, which cancels a scheduled try; `lib/websocket/shared.ts` — `ensureWsConnected`, called
on mount by `AppShell`, `Status`, `Downloads`, `Browser` and `Gathered`. Tests:
`tests/unit/wsClient.test.ts`, `tests/unit/sharedWs.test.ts`, and the "revives the WebSocket when
it opens" cases of `Browser.test.ts` and `Gathered.test.ts`.

**What it looks like:** a state named `disconnected` while a retry is still scheduled, and a client
that tries forever when it used to stop after ten.

**Why it's right:** the 2026-12-07 review found that the client gave up after ten tries three
seconds apart (~30 s). A daemon restarted after a longer outage, a laptop waking up or a router
reboot left the app without live updates: only Status and Downloads revived it on their next mount,
and the in-app browser's pages, which follow `browser_status` and `browser_gathered` pushes, never
did. Nothing told the user a reload was needed.

- **Never give up.** The client retries for as long as the tab is open. The wait starts at 3 s and
  doubles (3, 6, 12, 24) up to 30 s, so a long outage costs one connection attempt every 30 s.
- **`disconnected` still means "it has been failing for a while".** After three failed tries
  (~21 s), the state reads `disconnected`: the dot turns red and Downloads shows its banner and its
  Reconnect button, as before. The state only says what the user should see; the retries go on
  underneath, and the first one that works reports `connected`.
- **A screen opening retries now.** `ensureWsConnected` opens a fresh client when the state reads
  `disconnected`, which skips the remaining wait. `disconnect` cancels the old client's scheduled
  try: before, a replaced client still opened its socket when its timer fired, and its pushes
  reached the listeners twice.

**Don't "fix" by:**
- Reporting `reconnecting` for as long as it retries: the red dot and the Downloads banner would
  never show, however long the daemon is gone.
- Putting back a maximum number of tries "to save resources": one attempt every 30 s costs nothing,
  and a dead socket costs every live update until a reload.
- Retrying at a fixed 3 s forever: a daemon down for the night would get twenty thousand attempts
  in its log.
