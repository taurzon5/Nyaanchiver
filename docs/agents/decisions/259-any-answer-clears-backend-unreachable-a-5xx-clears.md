# 259. Any answer clears "backend unreachable", a 5xx clears only on its own endpoint, and an aborted request is not a failure

**Location:** `src/internal/frontend/src/lib/stores/backendHealth.ts` — `forgetUnreachable`,
called by `recordSuccess` and by `recordFailure` for any response with a status, and
`recordFailure`'s early return on an `AbortError`; `lib/api/client.ts` `apiRequest` passes the
error along. Tests: `systemBanner.test.ts` ("an answer on any endpoint clears the unreachable left
on another", "a 5xx answer clears the unreachable left on another endpoint and shows as a 5xx",
"an aborted request is not a failure") and `api.client.test.ts` ("an aborted request does not
count against the backend's health").

**What it looks like:** the failures are counted per endpoint
([#66](066-a-banner-is-degraded-state-a-toast-is-an-action.md)), yet a success on `/status` wipes
the `unreachable` count of `/animes/42/torrent-candidates?q=x` — and an aborted fetch, which
rejects like a dead network, is skipped.

**Why it's right:** the 2026-12-07 review found a "Backend unreachable" banner that stayed for the
whole tab session with the daemon fine.

- **Aborts.** The add screen and the picker abort their previous request on every new search
  (`AbortController`). The rejection carries no status, so it was counted as `unreachable`: two
  quick searches with the same text were two consecutive failures and lit the banner. An abort
  is the screen's own doing; the request never reached the backend, so it says nothing about it.
- **Unreachable is about the daemon, not an endpoint.** The key is the exact URL, ids and query
  included. A failure counted on a URL the app never calls again (a closed anime page, a search
  not repeated) only cleared when that exact URL succeeded, so never. Any response, whatever its
  status, proves the daemon answers, so it clears every `unreachable` entry. A 5xx counts too:
  the banner then names the 5xx, which is what is wrong (a reverse proxy's 502 in front of a
  stopped daemon is a 5xx on every request, so it never read as `unreachable` anyway).
- **A 5xx stays per endpoint**, as #66 wants: one broken endpoint among working ones is our bug,
  and a healthy `/status` must not hide it.

**Don't "fix" by:**
- Counting aborts again "because the request did fail": the banner then follows how fast the
  user types, not the daemon.
- Making a success clear the 5xx entries too: a broken `/last-check` behind a working `/status`
  goes invisible again, the blind spot #66 closed.
- Keying the counters by path without the query to "fix" the stickiness: a URL left behind by a
  closed page sticks the same way.
