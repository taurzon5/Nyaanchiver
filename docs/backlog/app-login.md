# A login for the app

Found on 2026-11-27 while designing the in-app browser. Not started. Delete this file when it is
fixed or dropped.

## Symptom

The app has no login. On a system install (`install.sh --system`, the LXC) it listens on every
interface (`:8091`) so it can be opened from another machine, which means anyone on that network
can start and remove downloads, change settings (including the saved qBittorrent credentials, which
`GET /api/v1/config` hides but a `PUT` can replace) and, once the in-app browser exists, use that
browser with whatever sites it is signed in to.

## What to check

- A password (or a reverse-proxy header) checked by a middleware in front of `/api/` and the web
  UI, and the WebSocket, with the CLI given a way to sign in.
- What stays open without it on 127.0.0.1 (the tray, the CLI on the same machine).
- The in-app browser's proxy sits behind the same check
  ([the design](../superpowers/specs/2026-11-27-in-app-browser-design.md), step 5).
