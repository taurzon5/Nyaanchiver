# 23. Integration tests skip unless `DAEMON_URL` and `TEST_QBITTORRENT_URL` are set explicitly

**Location:** `src/tests/integration/integration_test.go` (`requireDaemon`, `defaultTestPath`,
`testCompletedPath`, `testQBittorrentURL`); `docker/docker-compose.test.yml` (`test` service env,
the `mock-qbittorrent` service).

**What it looks like:** `go test ./...` reports the entire integration suite as SKIP on a developer
machine, even when a daemon *is* running on `localhost:8091`. The obvious-looking "fix" is to drop
the `DAEMON_URL` check and let `probeDaemon()` decide, since a reachable daemon seems like exactly
the condition the tests want. The same goes for giving `TEST_QBITTORRENT_URL` a default.

**Why it's right:** These tests are not read-only. `TestAPIEndpoints` and `TestFullDownloadFlow`
both `PUT /api/v1/config`, overwriting `completed_anime_path`, `qbittorrent_url`/`_username`/
`_password`, `anilist_username`, `check_interval` and `excluded_lists` on whatever daemon answers.
Gating on reachability alone meant that following `CLAUDE.md`'s "run `go test ./...` after any
change" silently reconfigured the developer's own daemon: its download folder became `/tmp/test`,
and on distros where `/tmp` is a tmpfs the daemon then downloaded real torrents into RAM until the
filesystem filled. A live daemon is not consent to reconfigure it, so the opt-in is an explicit
env var. `docker-compose.test.yml` sets `DAEMON_URL=http://daemon:8091`, so Docker and CI runs are
unaffected.

The qBittorrent address has **no default** for the same reason, from the other side: a default
such as `http://127.0.0.1:8080` would point an opted-in daemon at the developer's own qBittorrent,
whose failed logins can get the address banned. Unset, the suite skips. Docker points it at the
mock qBittorrent (`TEST_QBITTORRENT_URL=http://mock-qbittorrent:8080`, password `integration`).

The library path written into the config is likewise not hardcoded: it comes from
`TEST_COMPLETED_PATH`, defaulting to `~/aad-test/library` — not under `/tmp` (tmpfs). `PUT /config`
only checks that the library is writable (`files.ProbeWritable` when the save sets it,
[#26](026-the-hardlink-probe-runs-on-every-verification-pass.md)). Docker overrides it to
`/app/data/aad-test/library`, inside the volume the daemon and the mock qBittorrent share; note the
strings are interpreted by the **daemon** container (and the mock), not the test container.

**Don't "fix" by:** removing the `DAEMON_URL` gate so the tests "work" during `go test ./...`;
giving `TEST_QBITTORRENT_URL` a default; hardcoding the config paths again; putting the default
path back under `/tmp`.

**Amendment (see [#234](234-the-app-has-one-login-account-in-authjson-signed.md)):** a third variable, `DAEMON_API_KEY`, gates the suite too:
the daemon has a login, and the suite sends this key with every request (`apiKeyTransport`). It is
the key of `src/tests/integration/testdata/auth.json`, which `docker-compose.test.yml` mounts into
the daemon read-only; the compose file's `test` service and the "Run integration tests" step of
`build.yml` both set it. Unset, the suite skips like the other two.
