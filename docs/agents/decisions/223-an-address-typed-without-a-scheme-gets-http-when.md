# 223. An address typed without a scheme gets http:// when it is local and https:// when it is a public name

**Location:** `internal/files/urls.go` — `WithScheme`, `isLocalHost`, `Config.NormalizeURLs`; called by
`files.LoadConfigs`, `handleUpdateConfig` (before `KeepSecrets`), the qBittorrent connection test
(`handleTorrentClientTest`, before `KeepSecrets` too), the notifications save and
`handleShokoLogin`. `frontend/src/lib/domain/url.ts` — `withScheme`, the same rule, on the blur of
the qBittorrent, Shoko and webhook fields. Tests: `TestWithScheme` and `tests/unit/url.test.ts`, with the
same cases.

**What it looks like:** two copies of one small rule, one in Go and one in TypeScript, that don't
just put `http://` in front of everything as the user asked (2026-12-03), but pick by host.

Amends [#90](090-there-is-no-configjson-versioning-the-migration.md) and
[#143](143-the-qbittorrent-password-and-api-key-come-back.md): a load-time rule that `PUT` repeats.

**Why it's right:** a qBittorrent or Shoko address typed as `192.168.1.5:8080` was refused, or never
reached. Those are almost always on the machine or the LAN, and served over plain HTTP. A webhook is
almost always a public service (Discord, ntfy.sh), which wants HTTPS: `http://discord.com/...`
redirects, and a POST through a redirect loses its body. So:

- `http://` goes on localhost, an IP address, a name with no dot (a Docker service name like
  `qbittorrent`), a `.local`/`.lan`/`.home`/`.internal`/`.home.arpa`/`.localhost` name, and any
  name given with a port;
- `https://` goes on a public name without a port.

A value that already has a scheme is left alone, and so is an empty one.

- **Why both copies.** The page fills the field in on blur, so you see what will be saved. The daemon
  does it again on save and on read, because the CLI's `config set` and a hand-edited `config.json`
  never pass through the page.
- **Why before `KeepSecrets`.** That function compares the address with the saved one to decide
  whether a masked secret may be kept. Normalized first, `192.168.1.5:8080` and
  `http://192.168.1.5:8080` are the same address and the password stays.

**Don't "fix" by:**

- **Always adding `http://`.** Webhooks to public services break.
- **Always adding `https://`.** Every LAN qBittorrent and Shoko breaks.
- **Changing one copy without the other.** The two test tables are the same cases on purpose.
- **Rewriting an address that has a scheme**, `http://` included.
