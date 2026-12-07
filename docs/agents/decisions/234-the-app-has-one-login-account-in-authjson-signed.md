# 234. The app has one login account in auth.json, signed session cookies, an API key for the CLI, and refuses changes sent from another site's page

**Location:**
- `internal/auth/` — `Store` (the account, the API key, the session secret, the mode, the setup
  code, the internal token) and `Limiter` (the sign-in throttle). The file is
  `<data dir>/auth.json`, mode 0600.
- `internal/api/auth.go` — `guard` (in front of the API, its WebSocket and the in-app browser's
  proxy), `authorize`, `sameOrigin`, `isLocalRequest`, `openPaths`.
- `internal/api/endpoint_auth.go` — `/api/v1/health` and `/api/v1/auth/*`.
- `internal/api/server.go` — `SetupRoutes`, where every route but the static files goes through the
  guard and no CORS header is ever sent; `internal/api/middleware.go` — `ApplyMiddlewares`.
- `internal/api/websocket.go` — `Accept` with `InsecureSkipVerify`, since the guard checked the
  origin.
- `internal/browser/manager.go` — `AddonToken`, `CheckAddonToken`; `profile.go` — `buildGatherAddon`;
  `addon/background.js`. `proxy.go` — the frame headers.
- `cmd/daemon/main.go` — `auth.Open`, the setup code in the log, the tray's internal token
  (`internal/tray`).
- `cmd/cli/auth.go` — `resolveAPIKey`, the `auth` commands; `internal/api/client.go` — `SetAPIKey`.
- Web UI: `App.svelte` (the gate), `lib/stores/auth.ts`, `lib/api/auth.ts`, `apiRequest` in
  `lib/api/client.ts` (`AUTH_REQUIRED_EVENT`), `components/auth/SignIn.svelte` and `Setup.svelte`,
  `routes/Account.svelte`.
- `internal/files/filemanager.go` — `writeAtomic` writes `config.json` as 0600 (S4), and
  `docker/entrypoint.sh` makes the one it generates 0600 too.
- `scripts/sandbox.sh` writes `{"mode": "disabled_for_local"}` unless `SANDBOX_LOGIN=1`; the Docker
  integration suite mounts `src/tests/integration/testdata/auth.json` and sends its API key
  (`DAEMON_API_KEY`).

Tests: `internal/auth/auth_test.go`; `internal/api/auth_test.go` (`TestGuard_ClosesEveryRoute`,
`TestGuard_RefusesOtherSitesPages`, `TestSameOrigin`, `TestLocalMode`, `TestSetup_*`, `TestLogin_*`,
`TestAPIKey_*`, `TestPasswordChange`, `TestAddonToken`, `TestAuthStatus`, `TestLocalBeforeSetup`); `TestResolveAPIKey`
(`cmd/cli`); `TestProxy_ServesTheClient` (`internal/browser`); the web UI's `Auth.test.ts` and
`auth.gate.test.ts`.

**What it looks like:**
- **A login in a single-user app,** with a whole file of its own next to `config.json`.
- **Sessions that aren't stored anywhere.** The cookie is the session: a name and an expiry, signed
  with a secret. Changing the password changes the secret, which signs out every browser at once.
- **A setup page anyone can reach,** asking for a code from the log only when the browser isn't on
  the daemon's machine.
- **Three more ways in besides the cookie:** the API key, an internal token the tray sends, and a
  token only the in-app browser's add-on has, good for one route.
- **A check on the Origin header for changes, with or without the login,** and no CORS at all.

**Why it's right:**

The user asked on 2026-12-07 for "a secure login portal", after the review found three holes:
- S1: the CORS check took any origin starting with `http://localhost`, so `localhost.evil.example`
  read the config.
- S2: any site could drive the in-app browser.
- S3: any site's page could send changes with no check.

The design round settled four choices:
- **Who signs in:** "add all options", read as a setting (`mode`). The options are `enabled`
  (everyone) and `disabled_for_local` (this machine skips).
- **The default is `enabled`.** Docker, the LXC and a reverse proxy all connect from an address
  that isn't the user's: through them a "this machine" exception either never applies or applies
  to everyone.
- **The first password: "create on first visit".** From another machine the setup asks for the code
  printed in the log, so a stranger on the LAN can't make the account first. The code is in memory
  only and changes at each start until the account exists.
- **The CLI: "API key".** On the daemon's machine the CLI reads it from `auth.json` itself, so a
  forgotten password is reset there with `nyaanchiver auth password`. The key is only sent to a
  loopback endpoint: another machine's daemon never gets this one's key.

Why each piece is built this way:
- **`auth.json`, not `config.json`.** `config.json` is shown by `GET /config`, set field by field
  by `config set` and PUT, and edited by hand; secrets there have to be masked one by one
  ([#143](143-the-qbittorrent-password-and-api-key-come-back.md)). A separate 0600 file keeps the
  hash, the key and the secret out of all three. An `auth.json` that can't be read stops the
  daemon: starting without it would offer the setup page to the first comer.
- **Signed, not stored, sessions.** Signing in writes nothing
  ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)), and a restart keeps everyone
  signed in. The cookie is HttpOnly and SameSite=Strict, and Secure over HTTPS (also behind a proxy
  that sends `X-Forwarded-Proto`). It lasts 30 days, renewed when used in its second half.
- **PBKDF2-SHA256, 600,000 rounds, from the standard library.** There is no bcrypt or argon2
  without a new module. At most two hashes run at once.
- **The throttle:** five misses from one address, then 30 s, doubling up to 15 min, in memory. It
  counts the connection's address, never a forwarded header, so behind a reverse proxy everyone
  shares one count. An attacker can then make the owner wait up to 15 minutes; the API key still
  works. That beats trusting a header an attacker sets.
- **The origin check (S3) runs with or without the login.** A change or a WebSocket must come from
  the app's own origin: the Origin's host against the Host, or a reverse proxy's
  `X-Forwarded-Host`. A port missing on one side doesn't count, for a proxy on 443. With no Origin,
  `Sec-Fetch-Site` decides. With neither the client isn't a browser page (the CLI, curl) and passes.
  SameSite=Strict already keeps the cookie off other sites' requests. The check also covers DNS
  rebinding and the setups where the login isn't in front.
- **This machine is also let in while there is no account yet** (any mode). It could make the
  account without a code anyway, and `install-lxc.sh` sets the app up through the CLI before
  anyone visits it. The web UI still shows the setup page there (`screenFor`); only
  `disabled_for_local` opens the app without an account (the sandbox).
- **"This machine" is narrow on purpose.**
  - The connection is from a loopback address.
  - The Host is `localhost` or a loopback address: a page that rebinds its own domain to 127.0.0.1
    still sends its domain.
  - No `X-Forwarded-*`, `X-Real-Ip` or `Forwarded` header: a reverse proxy on the same machine
    connects from 127.0.0.1 for everyone.
- **No CORS (S1).** The dev server proxies `/api` and `/browser/vnc` to the daemon (`vite.config.js`,
  `VITE_DAEMON_URL`, default `http://localhost:8091`), without `changeOrigin`, so the Host stays the
  dev server's and matches the page's Origin. No other origin needs to read the API. The smoke tests
  run their dev server on 5174 with a dead target (`playwright.config.ts`), so a request a spec
  doesn't mock can't reach a real daemon on 8091, and they start signed in (`tests/smoke/fixtures.ts`). The add-on's background script has a host permission and needs no CORS either.
- **The in-app browser (S2)** sits behind the guard: its WebSocket is refused from another site,
  and its frame may only be framed by the app's own page (`X-Frame-Options: SAMEORIGIN`,
  `frame-ancestors 'self'`). The proxy used to strip both headers.
- **The add-on's token** lets it POST to `/api/v1/browser/pages` from its `moz-extension://` origin
  without the user's session, and nothing else. It is kept in `<data>/browser/addon-token`, so the
  add-on's bytes don't change between starts ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)).
- **`config.json` is 0600 too (S4):** it holds the qBittorrent password and API keys, and was
  written 0644. A file from before stays as it was until its next save. The data folder keeps its
  mode: on a Docker bind mount, 0700 would lock the host's user out of the logs.
- **The setup code is logged at Warn** (`cmd/daemon/main.go`): in production only warnings and
  errors reach `journalctl` and `docker logs` ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)),
  which is where the setup page sends the user. At Info it would be in `daemon.log` only.
- **What stays open:**
  - `/api/v1/health`, for Docker's and the installers' health checks, which can't sign in;
  - the `/api/v1/auth/*` routes the sign-in page needs;
  - the web UI's files, so the sign-in page loads.
- **Changing the password needs the current one from a browser session,** so a borrowed open tab
  can't lock the owner out. The API key, the internal token and a local request in
  `disabled_for_local` don't need it: that is how a forgotten password is reset.
- **A lapsed session in the web UI isn't an error.** `apiRequest` fires `AUTH_REQUIRED_EVENT`
  instead of a toast and doesn't count it against the backend's health; the gate asks
  `/auth/status` and shows the sign-in page.
- **CLI parity:** the CLI has `auth status|setup|password|mode|api-key`. Sign-in and sign-out are
  the browser's alone: the CLI is always signed in by its key.

**Don't "fix" by:**
- **Moving the account, the key or the secret into `config.json`:** `GET /config` and `config set`
  would reach them.
- **Starting without the account when `auth.json` is broken:** whoever opens the page first makes
  the account.
- **Storing sessions server-side:** a write per sign-in, and a restart signs everyone out.
- **Trusting `X-Forwarded-For` for the throttle or for "this machine":** anyone can send it.
- **Making `disabled_for_local` the default:** behind Docker or a proxy it either does nothing or
  opens the app to everyone.
- **Sending CORS headers again,** even for "just localhost": any page on another local port is
  another origin, and S1 was a prefix check that let `localhost.evil.example` through.
- **Dropping the origin check because the login exists:** it also guards installs and tests
  without the store, the local mode and the WebSocket.
- **Letting `coder/websocket` check the origin itself:** it knows only the Host, so the app behind
  a proxy that rewrites the Host would lose its WebSocket.
- **Sending this machine's API key to whatever `--endpoint` says:** another daemon would get it.
- **Asking for the current password with the API key:** a forgotten password could never be reset.
- **Logging the setup code at Info:** it would never reach `docker logs` or the journal.
- **Making the add-on's token at each start:** the add-on would be rewritten every time
  ([#186](186-the-apps-firefox-gets-its-extensions-through-its-own.md)).
- **Adding `changeOrigin` to the dev server's proxy:** the Host would become the daemon's, and
  every change from the dev page would be refused as cross-origin.
