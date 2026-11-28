# 185. The in-app browser's endpoints have no CLI commands, for now

**Location:** `internal/api/endpoint_browser.go` — `handleBrowser`, `handleBrowserStart`,
`handleBrowserStop`, `handleBrowserPages`, `handleBrowserGathered`, `handleBrowserGatheredPage`,
`handleBrowserGatheredRelease` (`/api/v1/browser…`); none has a method on `api.Client` or a command
under `src/cmd/cli/`.

**What it looks like:** a break of the CLI-parity rule ([conventions.md](../conventions.md), "CLI
stays at parity with the API"): seven endpoints that the web UI calls and an agent can't, from the
CLI.

**Why it's right:** the user decided it during the in-app browser design on 2026-11-27 (step 6 of
[the spec](../../superpowers/specs/2026-11-27-in-app-browser-design.md)): "drop cli for browser for
now, may revisit it later". The browser is something one looks at — a Firefox shown in a page — so
starting it from a terminal shows nothing; and the gathered list exists to be sent on from the web
UI. The browser's settings are `config.json` fields and stay reachable through `config set`; sending
a gathered release to an anime goes through `POST /standalone-animes` and `POST /animes/{id}/replace`,
which have their commands (`animes add`, `animes replace`).

**Don't "fix" by:**
- Adding `browser start|stop|status` or `browser gathered …` on the strength of the parity rule
  alone: the user asked to leave them out. When they want them, this entry is reversed in the same
  change that adds them.
- Using this entry as a precedent for another feature's endpoints: it covers the browser's only.
