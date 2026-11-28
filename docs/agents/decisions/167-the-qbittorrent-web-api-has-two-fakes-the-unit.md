# 167. The qBittorrent Web API has two fakes: the unit-test fake driven step by step and a mock server on its own clock

**Location:** `internal/torrents/qbittorrent_fake_test.go` (`fakeQBit`, the backend's unit tests in
`qbittorrent_test.go`); `src/tests/mocks/qbittorrent/mock_server.go` (its own Go module, run by
`scripts/sandbox.sh`). Described in `docs/agents/testing.md`, "Docker Mock Servers".

**What it looks like:** two in-memory qBittorrents that speak the same Web API calls, written twice.
The obvious cleanup is one fake: point the unit tests at the mock server, or have the sandbox
import the test fake.

**Why it's right:** they do opposite jobs. The unit-test fake records every call in order and
moves only when a test says so (`deliverMetadata`, `finish`, `moveIn`, `setState`), so a test can
assert the exact calls between two polls; it is built on the backend's own unexported types
(`qbitTorrent`, `qbitFile`, `qbitManagedPrefs`) to compare state field by field. The mock server
has to run on its own: metadata a second after the add, a download over `MOCK_DOWNLOAD_SECONDS`,
files written to disk, its own queue, so the sandbox and a person clicking through it see a client
that moves. A shared fake would need a clock the tests stop and a JSON layer the tests decode, and
neither job would get simpler. The mock is its own module, like the other mocks, so it builds into
an image without the app's code and can't use the backend's internal types anyway.

The trade-off accepted: a change to the Web API calls the backend makes (a new endpoint, a new
answer format) is made in both. Both answer the old (Web API 2.11, `Ok.`) and the new (2.14+, 204
and JSON) formats, because a fake that only spoke one hid real bugs
([#142](142-qbittorrent-stops-each-placed-torrent-at-its.md)); the mock defaults to qBittorrent
5.3's answers.

**Don't "fix" by:**
- Pointing the backend's unit tests at the mock server: they would race its clock and lose the
  exact call log.
- Making the sandbox use the test fake: it lives in a `_test.go` file of `package torrents` and
  never moves on its own.
- Deleting one as "duplicated": each covers what the other can't.
