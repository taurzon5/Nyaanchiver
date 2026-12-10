# Nyaanchiver

> [!WARNING]
> **This repository is vibe-coded.** Its code is written largely by AI coding assistants, and
> changes may not have been reviewed line by line by a human. It can have bugs that
> delete or re-download files, fill a disk, or misbehave with your torrents. Read the code before
> pointing it at a library you care about, keep backups, and use it at your own risk.
>
> This is a fork of [icarosuper/AutoAnimeDownloader](https://github.com/icarosuper/AutoAnimeDownloader).

<!-- Kept on purpose: the only reference to the original repo left. The license is GPLv3, which asks
a modified version to say it was modified, and this line does. Every other link points at this
repo (taurzon5/Nyaanchiver). -->

**Automatically downloads your anime from your Anilist or MyAnimeList watching list.**

Syncs with [Anilist](https://anilist.co) and [MyAnimeList](https://myanimelist.net) (one or more accounts — or none at all), scrapes [Nyaa](https://nyaa.si) for matching torrents, and downloads them through your own [qBittorrent](https://www.qbittorrent.org) — all unattended, from a single self-contained binary. Includes an embedded Svelte web UI for monitoring, torrent management and configuration.

[![CI](https://github.com/taurzon5/Nyaanchiver/actions/workflows/build.yml/badge.svg)](https://github.com/taurzon5/Nyaanchiver/actions/workflows/build.yml)

<p align="center">
  <img src="docs/images/readme/main-flow.gif" alt="Dashboard synced with an AniList list, opening an anime and the live downloads">
</p>

---

## Table of Contents

- [Features](#features)
- [Screenshots](#screenshots)
- [Requirements](#requirements)
- [Installation](#installation)
- [Usage](#usage)
- [Building from Source](#building-from-source)
- [Configuration](#configuration)
- [Troubleshooting](#troubleshooting)
- [Contributing](#contributing)
- [License](#license)

---

## Features

- **Automatic Downloads** — monitors your Anilist watching list and downloads new episodes as they air
- **Multi-account Anilist** — sync several usernames at once; an episode is only deleted once every account has watched it
- **MyAnimeList lists** — sync public MyAnimeList lists alongside (or instead of) Anilist; titles and episodes are still resolved through Anilist, so both count as accounts for the download and delete rules
- **Standalone animes** — track anime that is in no Anilist list (search + add from the UI), with manual watch progress. An Anilist account is optional; the app runs fine with none
- **Batch / season packs** — when the Nyaa search returns a pack that covers what's missing, it downloads the pack instead of episode by episode (capped by a configurable torrent size ceiling)
- **Drives your qBittorrent** — the app adds, places and tracks its torrents in your own qBittorrent 5.0+ through its WebUI, in a category of its own, so the rest of your qBittorrent is left alone
- **Download control** — concurrent-download limit (qBittorrent's queue), manual prioritization, pause/resume/announce/delete per torrent or in bulk, and choosing which files of a torrent download
- **Disk-space guard** — stops adding torrents below a configurable free-space percentage; free/total space shown on the dashboard
- **Smart torrent picking** — configurable ranking (fansub, resolution, source, codec, audio, health), ignore list, minimum seeders, size ceilings and adaptive Nyaa pagination
- **Jellyfin-ready library** — every torrent is written straight into your library, one folder per series with season folders (optionally with Jellyfin naming), and seeds from there: no second copy
- **Webhook notifications** — fire templated webhooks on new episode / download completed / download failed, optionally batched into one message per time window
- **Manual magnet paste** — bypass the search and hand a magnet link straight to the client, per episode or per anime
- **Web UI** — monitoring, live torrent management, configuration and logs in the browser
- **CLI** — command-line interface for scripting and advanced users
- **Real-time Updates** — WebSocket support for live status in the UI
- **Self-contained** — the frontend is embedded in the binary, no separate web server needed
- **Cross-platform** — Linux (amd64/arm64) and Windows

## Screenshots

The UI has a light and a dark theme (or follows the system); the screenshots below show both.

<table>
  <tr>
    <td width="72%"><img src="docs/images/readme/dashboard-dark.png" alt="Dashboard"><br><b>Dashboard</b> — your AniList/MAL list, what is watched, downloaded and still airing</td>
    <td width="28%"><img src="docs/images/readme/mobile-light.png" alt="Dashboard on a phone"><br><b>Mobile</b> — the UI adapts to a phone</td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%"><img src="docs/images/readme/detail-light.png" alt="Anime detail"><br><b>Anime detail</b> — every episode's state, with download, redownload and replace-torrent actions</td>
    <td width="50%"><img src="docs/images/readme/downloads-dark.png" alt="Downloads"><br><b>Downloads</b> — the app's torrents in qBittorrent: progress, queue, pause, prioritize</td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/images/readme/picker-dark.png" alt="Torrent picker"><br><b>Torrent picker</b> — the ranked Nyaa results; the first is what the daemon picks</td>
    <td width="50%"><img src="docs/images/readme/priorities-light.png" alt="Torrent priorities"><br><b>Priorities</b> — the ranking criteria, fansubs, resolutions and ignore list</td>
  </tr>
  <tr>
    <td colspan="2"><img src="docs/images/readme/add-light.png" alt="Add anime"><br><b>Add anime</b> — track an anime that is in none of your lists</td>
  </tr>
</table>

**Live downloads** — the page refreshes itself every couple of seconds:

<img src="docs/images/readme/downloads-live.gif" alt="Downloads page updating live">

## Requirements

- **qBittorrent 5.0 or later, with its WebUI on** — see below. The app ships no torrent client
- A **completed anime path** — the library folder, the only required setting. qBittorrent writes
  every torrent straight into it, so it must see that folder too (at the same path, or through
  Folder Mapping)
- **Anilist and/or MyAnimeList account(s)** (usernames only, no password needed; a MyAnimeList list must be public) — *optional*: without one you can still add animes manually as standalone

### You need qBittorrent

Nyaanchiver downloads through your own qBittorrent: it neither ships nor starts one,
Docker included. Run one on the same machine or anywhere the app can reach:

- **Linux:** the `qbittorrent-nox` package (headless, WebUI on by default on port 8080), e.g.
  `sudo apt install qbittorrent-nox`, then `qbittorrent-nox` (it prints a temporary WebUI password
  on its first start) or its systemd unit `qbittorrent-nox@<user>`
- **Windows:** the qBittorrent desktop app, with Tools → Options → WebUI → "Web User Interface
  (Remote control)" on
- **Docker:** the official image `qbittorrentofficial/qbittorrent-nox`, with the library mounted
  at the same path as in the app's container — see [Docker](docs/guides/options.md#docker)

Then, in the app, **Settings → Torrent Client**: the WebUI address (default
`http://127.0.0.1:8080`), the user (default `admin`) and its password, or an API key, and **Test
connection**. The app only touches torrents in its own category (`autoanimedownloader`).

> **Upgrading from a version with the built-in client?** At the first start the built-in client's
> torrents are forgotten and stop seeding; nothing is added to qBittorrent. Finished episodes stay
> in the library and are never downloaded again; unfinished downloads are fetched again with
> qBittorrent. An install that used hardlink mode keeps its deletion rules
> (Delete Downloads Automatically comes on) and may still have `<library>/.torrents`: the copies
> already in the library are removed, and the rest of that folder (other seasons of a pack,
> extras, unfinished downloads) can be deleted by hand once you don't want those copies — it frees
> the space of files that were never linked into the library.

> **Upgrading from a very old version that had `save_path`?** Its automatic migration was
> **removed**: those torrents download again from scratch.

> **Upgrading from a version that kept its state in JSON files?** At the first start the app moves
> its state (the downloaded episodes, the torrents' records and file placements, the queues, lists
> and filters, the anime settings…) into one database, `state.db`, in the data folder, and keeps
> each old file beside it renamed `<name>.migrated`. Nothing to run by hand, and `config.json`
> stays a file. **Going back to an older version** on the same data folder: it finds no JSON files
> and starts empty. To go back, stop the app and rename the `.migrated` files to their old names;
> what changed since the upgrade is lost.

## Installation

### Linux

One-liner — downloads the latest release for your architecture, verifies its checksum and runs
`make install-user` (`~/.local/bin`, no sudo). Run it again to update:

```bash
curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | bash
```

Or by hand: grab the zip for your architecture from the [latest release](https://github.com/taurzon5/Nyaanchiver/releases/latest) — `Nyaanchiver_Linux_x86_v*.zip` (x86_64) or `Nyaanchiver_Linux_Arm64_v*.zip` (ARM64).

```bash
unzip Nyaanchiver_Linux_x86_v*.zip
cd Nyaanchiver_Linux_x86_v*
make install-user          # ~/.local/bin, no sudo
# or:
sudo make install-global   # /usr/local/bin, system-wide
```

This installs:
- `nyaanchiver-daemon` — main daemon with embedded web UI
- `nyaanchiver` — command-line interface
- systemd user service (starts automatically)

Access the web UI at **http://localhost:8091**.

**Uninstall:** use the counterpart of how you installed.
```bash
make uninstall-user
# or:
sudo make uninstall-global
```

### Headless server or LXC container

A machine with no desktop and no logged-in user (a Proxmox LXC container, a home server) can't run
the user service: install a system service instead, as root. It runs as its own system user
(`nyaanchiver`, home `/var/lib/nyaanchiver`, created if missing; set
`SERVICE_USER=<name>` to use an existing account), starts at boot, and opens no browser: the first
start logs the address, and you open `http://<the machine's address>:8091` from another computer.

```bash
curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | sudo bash -s -- --system
# or, from the extracted zip:
sudo make install-system
sudo make uninstall-system   # keeps the user and its data folder
```

In a Debian LXC container, `install-lxc.sh` does that install and can set up the rest the container
needs. Run it as root **inside** the container (on Proxmox: `pct enter <id>`); on the Proxmox host
itself it refuses to run, and so do `install.sh` and `uninstall-lxc.sh`, unless you pass
`--allow-proxmox-host` (which puts the app, its packages and its user on the hypervisor). Every
option is optional, and running it again updates the app and keeps the settings:

```bash
curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install-lxc.sh | bash -s -- --qbittorrent --browser --library /mnt/anime
```

- `--qbittorrent` installs `qbittorrent-nox` (5.0 or later, so Debian 13 or newer) as a service
  running as the app's user, on port 8080 (`--qbittorrent-port N` for another), with WebUI user
  `admin` and a generated password kept in `/root/qbittorrent-webui-password`, and points the app at
  it. A qBittorrent config this script didn't make is left alone.
- `--browser` adds the in-app browser's parts, as `--with-browser` below, and checks whether Firefox can
  run inside its sandbox there: if not, the summary says to run `pct set <id> -features nesting=1`
  on the Proxmox host.
- `--library PATH` makes PATH the library, after checking the app's user can write to it.
- `--version TAG` installs that release instead of the latest stable (a pre-release such as
  `v0.2.1-rc.1`, or an older version); `--pre-release` installs the newest release, pre-releases
  included. Both work with `install.sh` too. Each run picks its release again: run without them and
  it goes back to the latest stable.

**Updating.** A run without options updates only what is installed, and installs nothing that
isn't there: the app; the in-app browser's parts, once they are installed; and the qBittorrent
`--qbittorrent` set up, its package only (`apt-get install --only-upgrade`, restarted only when it
changed): never its port, password or settings. It ends with one line per component: updated,
unchanged, or not installed. `--without-browser` and `--without-qbittorrent` leave those as they
are; `--qbittorrent` given again redoes its whole setup. `install.sh --system` does the same, and so
does the app's own **Update now** ([Updating](#updating), below).

**Library mount.** A container can't mount a host folder by itself: on the Proxmox **host**, bind
it in first, then pass the path inside the container to `--library`:

```bash
pct set <id> -mp0 /tank/anime,mp=/mnt/anime    # on the host
```

In an unprivileged container (Proxmox's default) the container's user and group ids are the host's
shifted by 100000, so the host folder must belong to the shifted ids of the app's user. When it
can't write there, the script prints the exact `chown` to run on the host (for example
`chown -R 100999:100999 /tank/anime`). qBittorrent runs as the same user, so both write there.

**Uninstall.** `uninstall-lxc.sh`, inside the container like the install, removes the app's service
and binaries and keeps its data, so installing again picks up where it left off. It lists what it
will remove and asks first (`--yes` skips the question):

```bash
curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/uninstall-lxc.sh | bash -s -- --all
```

- `--qbittorrent` also removes the qBittorrent it set up (service, package, password file).
- `--browser` also removes the browser's packages.
- `--purge` also deletes the service user and its home: the app's config, `state.db` and logs, and
  qBittorrent's settings and torrent list (so it implies `--qbittorrent`). It refuses while a
  download folder holding files is inside that home. Export the logs first if you want them
  (`nyaanchiver logs export`).
- `--all` is all three. The library and every download folder outside that home are never touched.

The data folder is `.nyaanchiver` in that user's home. A library on a folder bind-mounted
from the host must be writable by the service user's uid inside the container; with an
unprivileged LXC container the uid is shifted (the idmap), so give the host folder to the shifted
uid or map it, and qBittorrent must be able to write there too. Torrents are written into the
library in place, with no hardlinks, so a network or FUSE mount works as the library.

### Updating

A Linux install made by `install.sh` (user or `--system`, so `install-lxc.sh` too) updates from the
web UI: when a newer release is out, the badge next to the version opens the update dialog, and
**Configuration → General** has the same **Update now**. It asks first, with the version and a link
to its release notes, then shows the progress; the page reloads once the app is back on the new
version. The first start of the new version backs up the settings, the login and the records first.
qBittorrent's downloads go on while the app restarts (qBittorrent restarts too only when the update
upgraded the package of the one `install-lxc.sh --qbittorrent` set up). From the CLI:

```bash
nyaanchiver update                         # installed, newest on the channel, whether it can update
nyaanchiver update install --yes           # the newest on the channel
nyaanchiver update install --version v0.3.0 --yes
```

The app never replaces itself: it hands the release's tag to a small updater the install put next
to it (`nyaanchiver-update.path` and `nyaanchiver-update.service`, systemd units), which runs that
release's own `install.sh`, in the same mode, as root for a system install. That is the same as
running the install command again: only what is installed is refreshed
([what that covers](#headless-server-or-lxc-container)). It never installs an older version.

- **Channel** (`update_channel`): automatic by default, which follows what you run: release
  candidates when you run one (`v0.2.2-rc.1`), stable releases otherwise. Or `stable`, or
  `pre-release`.
- **Update automatically** (`auto_update`, off by default): install the newest release on the
  channel as soon as the daily check finds it, never during a check. A release whose install failed
  is not tried again on its own.

An install made before the updater existed has no updater yet: run the install command once more
(the app says which). Docker updates through its image (`docker compose pull`, then
`docker compose up -d`), and Windows by downloading the new `.exe`; the app says so instead of
offering **Update now**.

### In-app browser

The web UI's **Browser** page shows a real Firefox (ESR, with uBlock Origin) running where the app
runs, to browse Nyaa and other sites without leaving the app. Every title and link of the pages you
open there is gathered (the **Gathered** page, kept 30 days), and a release can be sent to an anime
through the torrent picker. Clicking a magnet link in it offers the same. Linux only.

It needs Firefox ESR and [KasmVNC](https://github.com/kasmtech/KasmVNC), which shows Firefox in the
page; the app starts them when you open the Browser page and stops them 15 minutes after you leave
(Configuration → Browser). It takes about 0.8 GB of RAM while it runs.

- **Server or LXC container (Debian):** add `--with-browser` to the system install (or run it alone
  later to install or update the browser's parts):

  ```bash
  curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | sudo bash -s -- --system --with-browser
  ```

  It installs `firefox-esr`, `matchbox-window-manager`, `bubblewrap` and `fonts-noto-cjk` with apt,
  and KasmVNC's `.deb` for your Debian release from its GitHub release (checked against its
  published sha256). For Firefox to draw on the GPU (an Intel iGPU, say), pass the render node into
  the container — on Proxmox, `dev0: /dev/dri/renderD128,gid=<the container's render gid>` in
  `/etc/pve/lxc/<id>.conf` — and run `--with-browser` again so the service user joins group
  `render`. Firefox runs inside bubblewrap when the container allows user namespaces (Proxmox:
  `nesting=1`); otherwise it runs without it, and the Browser page says so.

  Once they are installed, updating the app as root updates them too: `install.sh` acts as if
  `--with-browser` were given, and says so (a failure there is a warning: the app is already
  updated). `--without-browser` leaves them as they are. An install as a user can't run apt: it
  prints the command that updates them (`sudo … --with-browser`).
- **Docker:** build the image's Debian variant, which carries both: `NYAANCHIVER_IMAGE_TARGET=runtime-browser`
  in `docker/.env` (see the top of `docker/docker-compose.yml`, which also has the lines for a GPU).
- **Desktop:** install `firefox-esr`, `matchbox-window-manager` and KasmVNC's package for your
  distribution; the Browser page says what is missing.

The browser is reached through the app's own port: KasmVNC listens on 127.0.0.1 with a password
only the app knows. Whoever can open the web UI can use this browser and the sites it is signed in
to, as they can already use the rest of the app (it has no login). Configuration → Browser can set
your own password and also open the browser on the LAN, over HTTPS, to use it full screen from
another device.

### Windows

Download `Nyaanchiver_Windows_v*.exe` from the [latest release](https://github.com/taurzon5/Nyaanchiver/releases/latest) and run it — no installation needed.

Access the web UI at **http://localhost:8091**. It runs in the foreground — there is no
Windows installer or background service yet.

See [all releases](https://github.com/taurzon5/Nyaanchiver/releases) for older versions.

### Upgrading from AutoAnimeDownloader

The app was called AutoAnimeDownloader before v1.0.0. Upgrading keeps everything:

- **The data folder moves by itself.** On its first start the daemon renames
  `~/.autoAnimeDownloader` (on Windows, `%APPDATA%\.autoAnimeDownloader`) to `~/.nyaanchiver`.
  Stop the old daemon first: a move that fails stops the start rather than beginning on an empty
  folder.
- **`install.sh` and `install-lxc.sh` replace the old service.** They stop and remove
  `autoanimedownloader.service` and the `autoanimedownloader` binaries, and install
  `nyaanchiver.service` with `nyaanchiver` and `nyaanchiver-daemon`. A system install keeps running
  as its existing `autoanimedownloader` account, whose home holds the data. On Windows, run
  `Nyaanchiver_Windows_v*.exe` in place of the old exe.
- **Docker:** stop the old container once (`docker compose -p autoanimedownloader -f
  docker/docker-compose.yml down`), then `up` as usual. `docker/.env` keeps working.
- **The `AAD_` env variables still work** (`AAD_API_ENDPOINT` and the rest); their new names start
  with `NYAANCHIVER_`.
- **Your torrents stay in qBittorrent's `autoanimedownloader` category**, which the app keeps using.

## Usage

### Web UI

Open **http://localhost:8091** in your browser. The first visit asks you to create the login
account; from another machine or with Docker it also asks for the setup code printed in the
daemon's log ([Signing in](docs/guides/webui.md#signing-in)).

- **Status** (`#/`) — daemon status, start/stop, force check, download speed, disk space, and the anime list; click an anime for its episodes and per-episode actions
- **Add anime** (`#/add`) — search Anilist and track an anime that is in no list
- **Downloads** (`#/downloads`) — live torrents grouped by anime: pause, resume, re-announce, prioritize, delete (single or bulk)
- **Config** (`#/config`) — library path, Anilist and MyAnimeList usernames, download rules, torrent search tuning
- **Priorities** (`#/priorities`) — fansub/resolution/source/codec/audio ranking and ignore list
- **Notifications** (`#/notifications`) — webhook presets and test firing
- **Logs** (`#/logs`) — tail the daemon log with level filter and search

### CLI

```bash
nyaanchiver status          # check daemon status
nyaanchiver loop start      # start the download loop
nyaanchiver loop stop       # stop the download loop
nyaanchiver check           # force a check for new episodes
nyaanchiver config get      # view current configuration
nyaanchiver animes          # list monitored anime
nyaanchiver logs --lines 50 # view recent logs
```

On the daemon's machine the CLI signs in by itself; from elsewhere pass `--api-key` (the web UI's
Account page shows it). See the [CLI Guide](docs/guides/cli.md) for the full reference.

## Building from Source

**Prerequisites:** Go 1.27+, Bun (not npm), make (Linux/macOS/WSL), Docker (only for the cross-platform `make build`)

The frontend must be built before the Go binaries, as it's embedded into the daemon.

```bash
git clone https://github.com/taurzon5/Nyaanchiver.git
cd Nyaanchiver

# Linux/macOS/WSL (cross-builds all platforms via Docker)
make build

# Any platform, no Docker — builds for the host only
cd src/internal/frontend && bun install && bun run build && cd ../../..
go build -o build/nyaanchiver-daemon ./src/cmd/daemon
go build -o build/nyaanchiver ./src/cmd/cli
```

See the [Build Guide](docs/guides/build.md) for full details including cross-compilation and Docker builds.

## Configuration

Configure through the web UI or CLI. Settings are stored in:
- Linux: `~/.nyaanchiver/config.json`
- Windows: `%APPDATA%\.nyaanchiver\config.json`

Key settings:

| Setting | Description |
|---|---|
| Library Folder | Jellyfin library — **the only required setting**. Each torrent is written straight into it and seeds from there |
| Torrent Client | Your qBittorrent's WebUI address, sign-in, category and optional folder mapping |
| Anilist Usernames | One or more Anilist usernames to sync (optional) |
| MyAnimeList Usernames | One or more MyAnimeList usernames to sync (optional; the list must be public) |
| Check Interval | How often to check for new episodes (minutes) |
| List Statuses to Download / to Delete | Which list statuses (`CURRENT`, `COMPLETED`, …) and media statuses (`RELEASING`, `FINISHED`, …) are eligible for download or auto-deletion |
| Max Episodes per Anime | Ceiling of kept episodes per anime, and the width of the pack-selection window |
| Max Concurrent Downloads | How many torrents download at once; the rest wait in qBittorrent's queue (when the app manages qBittorrent's settings) |
| Min Free Disk Space | Below this (GiB), no new torrent is added |
| Max Batch / Episode Torrent Size | Size ceilings (GiB) dropping oversized results from the search |
| Min Seeders / Max Search Pages | Nyaa result floor and how deep the paginated search may go |
| Rename Files to a Standard Format | Name each downloaded episode `Series - S02E05.mkv` (useful for Plex/Jellyfin) |
| Notifications | Webhook presets and the batching window |

Full field-by-field reference: [Config Reference](docs/agents/config.md).

## Troubleshooting

**Daemon won't start**
- Check if port 8091 is in use: `ss -tlnp | grep 8091`
- Make sure the completed anime path is set
- Check service logs: `systemctl --user status nyaanchiver`

**Nothing downloads / "could not connect to qBittorrent"**
- qBittorrent must be running with its WebUI on; check the address and sign-in in Settings → Torrent Client with **Test connection**
- It must see the library folder: the test writes a probe file there. If qBittorrent runs in Docker or on another machine, set the Folder Mapping

**Downloaded but nothing shows up in the library**
- The library folder must be writable by the app and by qBittorrent
- Check the logs for `Organize:` messages: `nyaanchiver logs --search Organize`

**Anime not found on Nyaa**
- The anime title from Anilist may not match Nyaa's naming — paste a magnet directly on the anime's detail page (per anime or per episode)
- Relax or adjust the subtitle group / resolution filters

**No torrents matching filters**
- Check your priority lists (resolution, fansub) and the ignore list on `#/priorities`
- Lower `min_seeders` or raise the size ceilings — results below/above them are dropped before ranking

**Downloads stuck as "queued"**
- That's qBittorrent's download queue (`max_concurrent_downloads` when the app manages qBittorrent's settings, qBittorrent's own otherwise); raise it, or prioritize a torrent from the Downloads screen

**Nothing is being added anymore**
- Free space minus the queue's remaining write may be below `min_free_disk_gb` — the dashboard shows a low-disk warning while that's the case

**Frontend not loading**
- The frontend is embedded — if the daemon is running, the UI should work
- Verify API is reachable: http://localhost:8091/api/v1/status
- Check browser console for errors

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for details.

## License

Licensed under the [GNU General Public License v3.0](https://www.gnu.org/licenses/gpl-3.0.html) — see [LICENSE](LICENSE) for details.

## Credits

- Backend: [Go](https://golang.org/)
- Frontend: [Svelte](https://svelte.dev/)
- Watch list: [Anilist](https://anilist.co/), [MyAnimeList](https://myanimelist.net/)
- Torrents: [Nyaa](https://nyaa.si/)
