# 6. Non-blocking send on WebSocket broadcast channel

**Location:** `internal/api/websocket.go` — `NotifyStateChange`, `Broadcast`

**What it looks like:** `select { case wsm.broadcast <- message: default: /* drop */ }` — silently drops messages when the channel is full.

**Why it's right:** `NotifyStateChange` is called from the daemon loop (inside `SetStatus`). If the WebSocket consumers are slow, blocking here would stall the entire verification loop. WebSocket clients are UI-only; they get eventual consistency, not strict delivery. The channel has a 256-message buffer, so drops only happen under extreme backpressure.

**Don't "fix" by:** making the send blocking or adding a retry loop. That couples daemon throughput to UI client speed.

**Amendment (in-app browser):** `Broadcast` sends the browser's `browser_status` and
`browser_gathered` the same way. Its callers can't block either: `browser.Manager.notify` runs on
the browser's start, stop and every viewer joining or leaving the proxy, and `handleBrowserPages`
answers the gathering add-on, which posts every page browsed.

**Amendment (see [#234](234-the-app-has-one-login-account-in-authjson-signed.md)):** the non-blocking send now lives in `send`, which both
`NotifyStateChange` and `Broadcast` call, and which also drops a message once `Close` has run. The
broadcast channel is never closed: `Close` closes `done`, which stops `broadcastLoop`. Don't
"fix" by closing the broadcast channel again at shutdown: a status change or a browser event racing
the shutdown would send on a closed channel and panic.
