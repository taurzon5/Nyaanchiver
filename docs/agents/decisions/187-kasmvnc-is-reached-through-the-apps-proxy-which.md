# 187. KasmVNC is reached through the app's proxy, which holds its password; the display has a cookie

**Location:** `internal/browser/proxy.go` — `ProxyHandler`, `tunnel`, `Target.authorize`;
`internal/browser/process_linux.go` — `launchInstance` (`-interface`, `-KasmPasswordFile`,
`-DisableBasicAuth`, `-cert`, `-auth`), `writeKasmPassword`; `internal/browser/secrets.go` —
`writeXauthority`, `writeSelfSignedCert`; `internal/api/server.go` — `BrowserProxyPrefix`
(`/browser/vnc/`); and, for the picture (amendment below), `internal/browser/manager.go` — `Start`,
`rescale`; `internal/browser/profile.go` — `userJS`, `NormalizeScale`;
`frontend/src/lib/domain/browserFrame.ts` — `browserFrameURL`, `frameNeedsResize`, `viewerScale`;
`frontend/src/routes/Browser.svelte` — `keepFrameSized`, `loadStatus`. Pinned by `TestProxy_ServesTheClient`, `TestProxy_TunnelsTheWebSocket`,
`TestStart_LANNeedsOwnPassword` (`internal/browser/manager_test.go`).

**What it looks like:** a password nobody types — made at each start and kept in memory — for a
server that listens on 127.0.0.1 only; a reverse proxy and a hand-written WebSocket tunnel where
KasmVNC already serves its own web client on its own port; and an Xauthority file for a display
nothing else should know about.

**Why it's right:**

- **One port.** The web UI frames KasmVNC's client from `/browser/vnc/` on the app's own port, with
  `?path=browser/vnc/websockify` (the client builds its WebSocket address from that setting).
  KasmVNC's port stays on 127.0.0.1, so a system install opens no second port (step 1 of
  [the spec](../../superpowers/specs/2026-11-27-in-app-browser-design.md)).
- **The random password is against other local processes and users,** not the network: 127.0.0.1 is
  reachable by everything on the machine. The proxy adds `Authorization` itself, so the viewer is
  never asked. The user chose it as the default among three modes (`browser_access`: `random`,
  `password`, `none`; step 5).
- **The LAN switch needs the user's own password** and turns TLS on with a self-signed certificate
  kept in `browser/run/`: a random password can't be typed on another device, no password would open
  the browser to the whole LAN, and basic auth over plain HTTP would cross it in the clear.
  `validateBrowser` and `Manager.Start` both refuse it otherwise.
- **The X display has a cookie** (`-auth`, `MIT-MAGIC-COOKIE-1`, FamilyWild): an X server started
  without one lets any local client attach, read every keystroke and take screenshots.
- **Each tunnelled WebSocket is a viewer.** `httputil.ReverseProxy` would carry the upgrade too, but
  gives no hook for when it ends; the idle stop needs that count.

**Don't "fix" by:**
- Pointing the frame at KasmVNC's port: a second port to open, and the viewer gets a password prompt.
- Dropping the password because "it's loopback only".
- Letting the LAN switch run with `random` or `none`.
- Replacing the tunnel with `ReverseProxy` without another way to count viewers: the browser would
  stop under a user looking at it, or never stop.

**Amendment (2026-11-28, "a little blurry"):** the frame's address also carries the picture.
KasmVNC's client defaults to its medium preset (quality 4–9), which while the page moves sends at most 960×540
and stretches it, and renders at CSS pixels on a scaled screen. The user chose High by default with
a setting (`browser_quality`, `browserFrameURL`) and HiDPI on automatically when
`devicePixelRatio` > 1. With HiDPI the display has the screen's real pixels, so Firefox must draw at
the same scale or everything is half size: the page sends its ratio with `POST /browser/start`,
`user.js` gets `layout.css.devPixelsPerPx`, and a Firefox running at another scale restarts
(`Manager.rescale`), since Firefox reads it only at start. Measured on 2026-11-28 at 2×: a few
seconds after a fresh start the client's display dropped to 735×426 in an 882×678 frame until a
resize event made it ask again; the Browser page checks every 3 s (`frameNeedsResize`) and sends
one. Don't "fix" by dropping that check because the size was right at first, or by sending the
scale only at a fresh start (a second screen with another ratio gets the wrong size). Pinned by
`TestStart_Scale` (`internal/browser/manager_test.go`) and the browserFrame assertions in
`frontend/tests/unit/gathered.test.ts`. A restart for a new scale doesn't count toward the watcher's
"five closes within a minute" (`instance.rescaling`), and the page's automatic restart is silent.

**Amendment (see [#234](234-the-app-has-one-login-account-in-authjson-signed.md)):** the proxy sits
behind the app's guard: the login, and a WebSocket opened by another site's page refused. It no
longer strips KasmVNC's frame headers: it sets `X-Frame-Options: SAMEORIGIN` and
`frame-ancestors 'self'`, so only the app's own page frames the client.
