# 293. Every live test and live debug tool refuses to run unless its traffic to Nyaa, AniList or MyAnimeList leaves through a VPN tunnel

**Location:** `internal/vpncheck/vpncheck.go` — `Guard` (what every live entry point calls:
`Require`, then `Transport` as the default transport), `Require`, `Transport`, `sourceInterface`,
`interfaceOf`, `TunnelEnv` (read through `env.Get`, [#227](227-the-rename-to-nyaanchiver-moves-the-old-data.md));
`internal/nyaa/nyaa.go` — `BaseHost` (the Nyaa host `NYAA_URL` points to). Called first, right
after each live test's env gate: `nyaa/live_extras_measure_test.go`, `live_match_measure_test.go`,
`live_pack_measure_test.go`, `anilist/live_smoke_test.go`, `anilist/mal_test.go`
(`TestLive_MALList`), `daemon/golden_test.go` (`TestGoldenRecord`),
`daemon/books_scan_live_test.go`; and by `cmd/daemon/main.go` — `runDebugAnime` (`make
debug-anime`, and so `make debug-batch`). Tests: `TestRequire`, `TestTransport`, `TestGuard`.

**What it looks like:** a test helper that asks the kernel how a packet would leave, in a project
whose app never cares how its traffic leaves.

**Why it's right:** the user asked on 2026-12-19 that testing always run behind their VPN. The live
tests and the debug tools reach Nyaa, AniList and MyAnimeList from the developer's machine, often
hundreds of requests in a row (a dry run of the book scans, a golden-set recording, a measuring
run). A VPN that dropped, or a machine without one, would send them from the home address with
nothing to say so. So each live entry point checks first and stops with what it found: the host,
the address and the interface its traffic would leave through.

- **Asked of the kernel, not read from the route table.** WireGuard (ProtonVPN's `proton0` here)
  routes through its own table by fwmark while the main table's default route still names the LAN
  card. A UDP "connection" to the host's address sends nothing and gives back the source address
  the kernel picked with policy routing applied; the interface holding it is where the traffic
  goes. Checked on this machine: Nyaa, AniList and MyAnimeList through `proton0`, `localhost`
  through `lo` (refused).
- **A tunnel is a point-to-point interface** (WireGuard, OpenVPN's `tun`, `proton0`); a VPN whose
  interface isn't one is named in `NYAANCHIVER_VPN_INTERFACES`. Every address of a host is checked;
  one with no route (IPv6 on an IPv4-only network) carries nothing and is passed over.
- **Only the entry points that go live on purpose.** `go test ./...` and CI skip every live test
  before the check, so they never need a VPN. The qBittorrent and Shoko live tests talk to local
  containers and aren't checked. The app itself never checks: how a user's install reaches Nyaa is
  their business.

**Don't "fix" by:**
- Reading the main table's default route: with WireGuard's policy routing it names the LAN card
  even while every packet goes through the tunnel.
- Skipping a live test instead of failing it when the VPN is down: the test was asked for, and a
  skip reads as nothing to run.
- Adding a way around it for convenience: the point is that a live run never goes out bare.
- Calling it from the daemon or the CLI.

**Amendment (2026-12-19, later that day):** a check at the start isn't enough. During the first
book-scan dry run a USB network connection was being re-activated every few seconds, and one
AniList request went out from the LAN address. So `Guard` now does `Require` and then installs
`Transport` as `http.DefaultTransport` for the run: each connection's route is checked before
anything is sent and its socket's address after it connects, and keep-alives are off so every
request is a new, checked connection. Nyaa's and AniList's clients use the default transport, so
they are covered. Kitsu's host (`kitsu.Host()`) is checked by the book-scan dry run.
