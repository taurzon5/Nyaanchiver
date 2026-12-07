# In-app browser: Firefox with uBlock Origin in a page of the app, decided step by step

**Date:** 2026-11-27
**Status:** all six steps decided with the user on 2026-11-27 and built and merged into master on 2026-11-28: the browser manager and proxy, the gathering add-on and list, the Browser and Gathered pages with "Send to anime", `install.sh --with-browser` and the Docker image's `runtime-browser` variant
**Origin:** the backlog note `in-app-browser.md` (deleted when this was built) — "a browser reached
from the app's web UI, to browse sites such as nyaa.si without leaving the app. Preferably Firefox
with uBlock Origin", and the app "gathers every title and link on the pages the user opens in that
browser". Decided on 2026-11-26: **it has to work in LXC**, where the app runs as a system service
(`install.sh --system`, no Docker); Docker too.
**Related:** [manga-and-novel-downloads](../../backlog/manga-and-novel-downloads.md) (gathered
links could feed the books section),
[pick-a-reference-release-from-all-results](../../backlog/pick-a-reference-release-from-all-results.md).

The steps, in order: 1 how Firefox reaches the page, 2 who installs and starts it, 3 uBlock
Origin, 4 the gathering extension, 5 security, 6 CLI parity. Each step records what exists, the
options weighed and the user's choice.

## Step 1. How Firefox reaches the page — decided 2026-11-27

**Today:** nothing. A web page can't host a real Firefox: a Firefox runs on the server on a
virtual display, and the display is streamed to a page of the app.

**Packaged (checked 2026-11-27):**

| | Debian 13 (the LXC) | Alpine 3.24 (the Docker image) |
|---|---|---|
| Xvfb + x11vnc | yes | yes |
| TigerVNC `Xvnc` 1.15/1.16 | yes | yes |
| noVNC 1.6 | yes | yes |
| websockify | yes | no |
| Xpra | no (xpra.org's own apt repo) | 6.4 |
| KasmVNC 1.5.2 | no — Kasm's GitHub `.deb` for trixie | no — Kasm's GitHub `.apk` stops at 3.23 |
| Firefox ESR | 153 | 153 |

**GPU.** The user's LXC host has a Core Ultra Series 2 iGPU (Intel Xe). Passing it in is the same
as for Jellyfin: bind `/dev/dri/renderD128` (and `card0`) into the container, the service user in
group `render`. Both TigerVNC 1.15's `Xvnc` and KasmVNC have DRI3, so Firefox's WebRender and the
X server draw on the GPU in either; Xvfb has no DRI3 (software only), Xpra needs VirtualGL for it.

**Measured (2026-11-27)** in two throwaway `debian:trixie-slim` containers on the dev machine, an
Intel Arc B580 (Xe2, same `xe`/`iris` stack as the user's iGPU) passed in, Firefox ESR 153 at
1600×900 with nyaa.si and an AniList page open, 19 s of scripted scrolling, a headless Firefox on
the same machine as the viewer:

| | Xvnc + noVNC | KasmVNC 1.5.2 |
|---|---|---|
| Display server RAM | 50–61 MB (+30–37 MB websockify) | 59–71 MB, WebSocket built in |
| Firefox RAM (PSS, 2 tabs) | 714–803 MB | 652–842 MB |
| Server CPU over 19 s of scrolling | 2.7 s | 10.6–10.9 s |
| Data sent over 19 s | 81–115 MB | 28–34 MB |
| Viewer CPU | 2.9–6.4 s | 1.2–4.6 s |
| Firefox draws on the GPU | yes (DRI3; `drm-cycles-rcs` rising in Firefox and Xvnc) | yes |

TigerVNC chose lossless frames on a localhost link (it moves to JPEG on a slow one); KasmVNC
encodes WebP, trading about 4× the CPU for 3–4× less data. Firefox dominates the RAM either way.

**Weighed:** Xvnc plus noVNC bundled in the web UI with the app relaying the WebSocket (packaged
everywhere, least CPU); Xvfb plus x11vnc plus noVNC (more processes, no GPU); Xpra's HTML5 client
(not in Debian 13, heavier); KasmVNC (best web client, least bandwidth, not packaged); Selkies over
WebRTC (smoothest, GPU-encoded, packaged nowhere and heavy — not offered).

**Decided:** **KasmVNC**, after the user tried both side by side. Its web client is served behind
the app (proxied under the app's port, KasmVNC itself on 127.0.0.1), Firefox drawing on the iGPU
through DRI3 when `/dev/dri` is passed in. The cost: KasmVNC comes from Kasm's GitHub releases, not
from the distribution, and has no Alpine 3.24 build — step 2 settles the Docker side.

## Step 2. Who installs and starts it — decided 2026-11-27

**Today:** three kinds of install. The **LXC / system** one (`install.sh --system`) runs as root
once, creates the `nyaanchiver` user and a systemd unit; the app then runs as that user,
no root, listening on every interface (`:8091`) to be reached from another machine. **Docker** is an
Alpine 3.24 image (no KasmVNC build for it). The **desktop** one is a user service with the tray, on
a machine that already has a browser and a display.

**Measured (2026-11-27):** KasmVNC's display is up in about 0.12 s and Firefox's window shows
0.6–0.8 s after the start, with a fresh or a used profile.

**Decided:**

- **LXC: an opt-in `install.sh --with-browser`** next to `--system`. As root it installs
  `firefox-esr` with apt and Kasm's trixie `.deb` (checked against the sha256 GitHub publishes for
  the asset), and adds the service user to group `render` when `/dev/dri` exists. Running it again
  updates KasmVNC.
- **On demand, stopped when idle.** The app starts KasmVNC and Firefox as its own child processes
  when the browser page opens, and stops them some minutes after the last viewer leaves (a setting,
  15 minutes by default) or on a Stop button; about 0.8 GB comes back when it isn't used. The
  Firefox profile is kept in the app's data folder, so cookies and tabs survive a stop.
- **Docker: a Debian variant of the image**, a second build target in `docker/Dockerfile`
  (`debian:trixie-slim` with Firefox ESR and KasmVNC), chosen in compose. The app inside starts the
  browser on demand exactly as in the LXC — one code path. The default Alpine image stays small and
  has no browser. `/dev/dri` can be passed in.
- **Desktop: the same stack when it is installed.** If KasmVNC's `Xvnc` and Firefox are on `PATH`,
  the page works; if not, it says what to install. The desktop installers don't change.

## Step 3. uBlock Origin — decided 2026-11-27

**Today:** Debian's `firefox-esr` reads enterprise policies from `/etc/firefox/policies/` or
`/usr/lib/firefox-esr/distribution/`, both system-wide: fine where this Firefox is the only one (the
LXC, the image), but on a desktop a `policies.json` would push uBlock — and the gathering
extension of step 4 — into the user's own Firefox.

**Measured (2026-11-27)** in the test container, Firefox ESR 153 and a fresh profile: uBlock Origin
1.77.4 dropped as `extensions/uBlock0@raymondhill.net.xpi` (checked against the sha256 that AMO's
API, `api/v5/addons/addon/ublock-origin/`, gives for the file), with `extensions.autoDisableScopes`
0 in `user.js`, comes up active (`location: app-profile`, signed). A new or replaced `.xpi` in an
existing profile is noticed only with `extensions.startupScanScopes` 1. An **unsigned** extension
loads the same way with `xpinstall.signatures.required` false — ESR honours that pref; regular
Firefox doesn't, so there the gathering extension would need AMO signing.

**Weighed:** a system `policies.json` written by the installer and the image (`force_installed`;
desktop left without uBlock); the app installing it per profile; both.

**Decided:** **per profile, by the app.** On the browser's first start the app asks AMO's API for
uBlock's current file, downloads it, checks its sha256 and puts it in the app's own Firefox profile,
with the prefs above in `user.js`; from then on Firefox updates it from AMO itself. One mechanism
for LXC, Docker and desktop, nothing written outside the app's data folder, and the user's own
Firefox is never touched.

## Step 4. The gathering extension — decided 2026-11-27

**Today:** the app can't see what the browser shows: pages travel over HTTPS between the site and
Firefox, and only pixels reach the user through KasmVNC. What a release becomes once picked exists
already: a new anime with a magnet (`POST /standalone-animes`, with the Nyaa id, size and files to
skip), a tracked anime's or one episode's downloads replaced with a magnet
(`POST /animes/{id}/replace`, `…/episodes/{n}/replace`), and a Nyaa id opens the picker's detail
(file list, megapack mapping, files to untick).

**The extension:** a small WebExtension of the app's own (a content script, about a hundred lines),
embedded in the binary and put in the app's Firefox profile on every start next to uBlock Origin
(unsigned, step 3). It reads each page and sends it to the app over 127.0.0.1, and notices a magnet
link being clicked. It exists only in the app's Firefox.

**Decided:**

- **Every page, every link.** On every page, its title and every link with its text. The app marks
  the release links (`magnet:`, `.torrent`, `nyaa.si/view/<id>`) and lists them first, the rest one
  click away; on a Nyaa listing each row's name, size and seeders come along.
- **Shown in a side panel and on a page of its own.** A collapsible panel next to the browser,
  updating live while browsing, and a "Gathered" page in the sidebar to search, filter and act on
  everything (later the books section too).
- **Kept 30 days**, a setting; what was starred or sent stays until removed, and a Clear button
  empties the list.
- **Sent from the list and on a magnet click.** Each gathered release has "Send to anime…": pick the
  anime (tracked, or a new one through Add anime's search), then the picker's existing detail (files,
  unticking) adds or replaces. A magnet clicked in the browser lands at the top of the list and the
  page offers "Send to anime?" right away.

## Step 5. Security — decided 2026-11-27

**Today:** the app has no login, and in the LXC it listens on every interface (`:8091`): whoever
reaches the app can already start downloads and change settings. Firefox runs next to the app, so
any site it opens can send requests to `127.0.0.1:8091` and to qBittorrent's WebUI.

**Measured (2026-11-27)** in the test container (Docker's default settings): Firefox's content
processes stay in the container's user and network namespaces — Docker refuses unprivileged user
namespaces, so Firefox's own sandbox is down to its seccomp filter — and `bwrap` fails there for the
same reason ("No permissions to create a new namespace"). In an LXC it depends on the container
(Proxmox allows it with `nesting=1`).

**Decided:**

- **Sites and the app's API: nothing extra for now** (the user may revisit it). The add-on posts to
  the app's own API; banning the app's and qBittorrent's ports in Firefox, and a per-start token on
  a separate gather port, were offered and not taken. **Revisited on 2026-12-07:** the app now
  refuses changes and WebSockets sent from another site's page, and has a login; the add-on posts
  with a token of its own
  ([decisions/234](../../agents/decisions/234-the-app-has-one-login-account-in-authjson-signed.md)).
- **Firefox runs inside bubblewrap where it works**: it sees its profile, `/usr` and the display
  socket, not the data folder (config with the qBittorrent password) or the library. Where user
  namespaces are refused (default Docker, an LXC without nesting) it runs without it, and the
  browser page says so; in Docker the container stays the outer wall.
- **KasmVNC's access is a setting with three modes**: a **random password** made at each start,
  known only to the app's proxy (the default); **the user's own password**; **no password**. In
  every mode it listens on 127.0.0.1 and is reached through the app's page. A separate switch, off
  by default, also opens it **directly on the LAN** on a port of its own, to open the browser
  full-screen from another device without the app; that switch requires the user's own password
  (a random one can't be typed, and no password would be open to the whole LAN).
- **Clipboard both ways**, KasmVNC's default.
- **Whoever reaches the app reaches the browser**, as with the rest of the app: the login of
  [decisions/234](../../agents/decisions/234-the-app-has-one-login-account-in-authjson-signed.md)
  covers both.

## Step 6. CLI parity — decided 2026-11-27

**Decided:** **no CLI commands for the browser for now** (the user: "drop cli for browser for now,
may revisit it later"). The browser's endpoints — status, start and stop, the gathered list — are
an exception to the CLI-parity rule, recorded as a decision; its settings stay reachable through
`config set` like every `config.json` field. Sending a pick goes through endpoints that already have
their CLI commands.

## Build order

1. The browser manager: settings, finding KasmVNC and Firefox, the profile (`user.js`, uBlock
   Origin from AMO, the add-on), starting and stopping on demand with the idle stop, bubblewrap
   where it works, the access modes; the status, start and stop endpoints and the proxy to
   KasmVNC's web client.
2. The add-on and the gathered list: the endpoint it posts pages to, the store with its 30-day
   retention, stars and sent marks, the list endpoints and live updates over the WebSocket.
3. The web UI: the Browser page (KasmVNC's client, start/stop, what's missing), the live side
   panel, the Gathered page, "Send to anime…" into the picker, the settings.
4. Installs: `install.sh --with-browser`, the Debian variant of the Docker image, the docs.

## Built (2026-11-28)

Measured in the build, Debian 13 containers on the dev machine (Intel Arc B580 passed in):

- `POST /browser/start` answers in about 1.6 s on the first start (uBlock Origin downloaded from
  AMO and checked) and 0.2 s after; Firefox restores the last session.
- One Nyaa search page gave 75 releases (name, size, seeders, magnet, category) and its 277 links.
- The idle stop, set to 1 minute, stopped it 60 s after the viewer left.
- `install.sh --with-browser` on a fresh `debian:trixie-slim` installed every part; the
  `runtime-browser` image is 911 MB, and in it Firefox runs without bubblewrap (Docker refuses user
  namespaces), as step 5 expects.
- Not measured: an LXC itself (none on the dev machine), so bubblewrap and `/dev/dri` passthrough in
  the user's container are untested.

## Picture quality — decided 2026-11-28

**Asked:** "a little blurry". KasmVNC's client defaults to its medium preset: quality 4–9, and after 5 s with more than 65% of the screen changing it sends at most
960×540 and stretches it; and with HiDPI off a scaled screen stretches the picture again.

**Decided:** **High by default, with a setting** (`browser_quality`: medium, high, extreme,
lossless), and **HiDPI on automatically** on a scaled screen. Firefox then draws at the screen's
pixel ratio (`devPixelsPerPx`), else it would be half size; measured at 2×: the display matches the
frame pixel for pixel (1764×1356 for 882×678) and the page reads at normal size, after a fresh start
and after a change of screen.
