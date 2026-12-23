# Environment Variables

**The old names still work.** Every `NYAANCHIVER_<NAME>` below also reads `AAD_<NAME>`, its name
from before the rename to Nyaanchiver, when the new one is unset: the CLI's, the compose file's and
the live tests' alike (`internal/env`, nested defaults in the compose file). Kept until a later
major ([decisions/227](decisions/227-the-rename-to-nyaanchiver-moves-the-old-data.md)).

## Application

| Variable | Default | Where | Description |
|----------|---------|-------|-------------|
| `ENVIRONMENT` | `"dev"` | `cmd/daemon/main.go` | Set to `dev` for formatted console logs. Any other value = production JSON logs |
| `PORT` | `":8091"` | `cmd/daemon/main.go`, `daemon/helpers.go` | HTTP listen address. A bare port gets `:` in front (`getPort`); a host and port (`127.0.0.1:8091`) is used as is, and the URLs the daemon opens or logs (`daemon.WebUIURL`) and the Docker healthcheck (the port after the last colon) follow it |
| `DISPLAY` | — | `cmd/daemon/main.go` | Linux only. System tray icon shown only when non-empty (graphical session) |
| `LOG_CONSOLE_LEVEL` | `warn` (production), everything (`ENVIRONMENT=dev`) | `logger/settings.go` | The lowest level written to stderr, which systemd keeps in the journal and Docker in its log file: a second copy of `daemon.log` on disk. `debug`, `info`, `warn`, `error`. `daemon.log` follows `log_level` ([decisions/225](decisions/225-the-app-writes-to-disk-only-what-it-needs-to-run.md)) |
| `NYAANCHIVER_API_ENDPOINT` | `http://localhost:8091` | `cmd/cli/main.go` | CLI only: the daemon's address, the same as `--endpoint` |
| `NYAANCHIVER_API_KEY` | — | `cmd/cli/main.go`, `cmd/cli/auth.go` | CLI only: the key for the daemon's login, the same as `--api-key`. Unset, the CLI reads `auth.json` from the data folder when the endpoint is this machine ([decisions/234](decisions/234-the-app-has-one-login-account-in-authjson-signed.md)) |
| `NYAANCHIVER_DATA_DIR` | — | `cmd/cli/datadir.go` | CLI only: the data folder `logs`, `logs export` and `report` read, and where the CLI reads the API key (`auth.json`) for a daemon on this machine. Unset, root on Linux with no daemon data of its own reads the system service's user's folder (`systemctl show -p User nyaanchiver.service`), else the current user's ([decisions/222](decisions/222-the-log-level-is-a-config-field-applied-while-the.md)) |

## Service Overrides

These override values from `config.json`. Useful for Docker/CI:

| Variable | Default | Where | Description |
|----------|---------|-------|-------------|
| `NYAA_URL` | `"https://nyaa.si"` | `nyaa/nyaa.go` | Override Nyaa base URL |
| `KITSU_URL` | `"https://kitsu.io/api/edge"` | `kitsu/kitsu.go` | Override Kitsu's API base (the sandbox points it at `tests/mocks/kitsu`) |
| `ANILIST_API_URL` | `"https://graphql.anilist.co"` | `anilist/anilist.go` | Override Anilist GraphQL endpoint |
| `GITHUB_API_URL` | `"https://api.github.com"` | `updates/updates.go` | Override the GitHub API base the update check asks for the latest release, or the release list on the pre-release channel (the sandbox points it at `tests/mocks/github`). Not the updater's runner: it always fetches `install.sh` from `raw.githubusercontent.com` |

> There is no `QBITTORRENT_URL` override of the running daemon (the original one went with the first external qBittorrent dependency). The name is only an entrypoint variable for the first `config.json` (below). `AAD_DISABLE_DHT` went with the built-in client: DHT is qBittorrent's business.

> `docker/entrypoint.sh` no longer reads a `SAVE_PATH` env var to template the initial `config.json` — the download directory is derived from `COMPLETED_ANIME_PATH` (see `docs/agents/config.md` — Download Path). If `SAVE_PATH` is still set in a Docker Compose file or `.env`, the entrypoint simply ignores it; it no longer appears in the generated config.

## Docker entrypoint (initial `config.json`)

Read **only** by `docker/entrypoint.sh`, which templates the first `config.json` on container
start. They are not read by the Go code, and they do nothing after the file exists unless
`FORCE_CONFIG_UPDATE` is set (which rewrites the whole file — see the caveat below). The one
exception is `QBITTORRENT_URL`, below.

| Variable | Default | Config key written | Notes |
|----------|---------|--------------------|-------|
| `COMPLETED_ANIME_PATH` | `/app/downloads/completed` | `completed_anime_path` | The library folder. Point it at a mounted volume — the image only creates `/app/data` |
| `ANILIST_USERNAMES` | `""` | `anilist_usernames` (array) | Comma-separated; `"a, b"` → `["a","b"]`, empty → `[]` |
| `ANILIST_USERNAME` | `""` | — | **Legacy**, accepted as a fallback for `ANILIST_USERNAMES`. Still writes the plural key |
| `MAL_USERNAMES` | `""` | `mal_usernames` (array) | Comma-separated, same conversion as `ANILIST_USERNAMES` |
| `EXCLUDED_LISTS` | `""` | `excluded_lists` (array) | Comma-separated, same conversion |
| `EXCLUDED_LIST` | `""` | — | **Legacy** fallback for `EXCLUDED_LISTS`, same as above |
| `CHECK_INTERVAL` | `10` | `check_interval` | |
| `MAX_EPISODES_PER_ANIME` | `0` | `max_episodes_per_anime` | `0` = no limit, the app's own default |
| `EPISODE_RETRY_LIMIT` | `5` | `episode_retry_limit` | |
| `DELETE_WATCHED_EPISODES` | `true` | `delete_watched_episodes` | `true`/`1` → `true`, anything else → `false` |
| `QBITTORRENT_URL` | `""` | `qbittorrent_url` | The user's qBittorrent WebUI as the container reaches it (`http://host.docker.internal:8080`, or a qBittorrent container's name on a shared network). **Required** to write a config: without it a first start (or `FORCE_CONFIG_UPDATE`) exits with an error saying the app needs the user's own qBittorrent — it ships and starts none ([decisions/021](decisions/021-embedded-torrent-client-hardlink-into-library.md)). With a `config.json` already there whose `qbittorrent_url` is missing or empty (an install from the built-in client's days), it fills that key in and leaves the rest alone; a set one is kept. `qbittorrent_manage_settings` is never written: it stays off, the qBittorrent is the user's |
| `QBITTORRENT_USERNAME`, `QBITTORRENT_PASSWORD` | `""` | `qbittorrent_username`, `qbittorrent_password` | Optional, written only with `QBITTORRENT_URL` and only when set. Otherwise the defaults (`admin`, no password) until the user types them, or an API key, in Settings → Torrent Client |
| `FORCE_CONFIG_UPDATE` | — (unset) | — | When non-empty, overwrites an existing `config.json` |

> The generated file carries **9 of `Config`'s fields** (11 with the qBittorrent user and
> password); every other key comes from the defaults. No `torrent_client` or `library_mode` is
> written: they are gone. That is safe on creation —
> `LoadConfigs` unmarshals over `DefaultConfig()`, so the absent fields keep their defaults —
> but `FORCE_CONFIG_UPDATE` rewrites the *whole* file, discarding everything the user set
> through the UI or CLI.

## Docker Compose (`docker/docker-compose.yml`)

Read by Compose, never by the image or the Go code. Set them in `docker/.env` (git-ignored) or the
shell. This is the file for running the app in Docker; `docker-compose.test.yml` is the
integration-test stack with the mocks.

| Variable | Default | Description |
|----------|---------|-------------|
| `NYAANCHIVER_DOCKER_DIR` | `../runtime/docker` (relative to `docker/`) | Host folder holding `data/` (mounted at `/app/data`) and `library/` (mounted at `/library`, the `completed_anime_path`). Both must already exist: the mounts use `create_host_path: false`, so a missing folder fails the start instead of being created owned by root, or on the system disk when a drive is not mounted |
| `NYAANCHIVER_WEB_PORT` | `8091` | Host port of the web UI, bound to `127.0.0.1` only |
| `NYAANCHIVER_IMAGE_TARGET` | `runtime` | The image the compose file builds: `runtime` (Alpine) or `runtime-browser` (Debian, with Firefox ESR and KasmVNC for the in-app browser). The Alpine stage stays last in `docker/Dockerfile`: CI and a plain `docker build` build the last stage |
| `NYAANCHIVER_RENDER_GID` | — | The host's `render` group id, for the commented-out `group_add` that lets the in-app browser draw on `/dev/dri` |
| `NYAANCHIVER_UID`, `NYAANCHIVER_GID` | `1000` | User the daemon runs as. It must own both folders |
| `TZ` | `UTC` | Timezone of the log timestamps |
| `NYAANCHIVER_QBITTORRENT_URL` | `""` | Passed to the entrypoint's `QBITTORRENT_URL`: required on the first start, and fills in an existing config that has no address. `host.docker.internal` reaches a qBittorrent on the host (the service maps it to `host-gateway`, which Linux needs) |
| `NYAANCHIVER_QBITTORRENT_USERNAME`, `NYAANCHIVER_QBITTORRENT_PASSWORD` | `""` | Passed to `QBITTORRENT_USERNAME` / `QBITTORRENT_PASSWORD` |

The compose file starts **no** qBittorrent: there is no `qbittorrent` profile or service. The
user's qBittorrent must see the library: either its container mounts the same host folder at the
same `/library`, or Settings → Torrent Client → Folder Mapping (`qbittorrent_path_map`) maps the
app's `/library` to qBittorrent's path for it (the host path, for a qBittorrent installed on the
host). How to run one next to the app, its temporary first password included:
[options.md](../guides/options.md#qbittorrent-next-to-it). Don't turn on qBittorrent's "bypass
authentication for whitelisted subnets" for the Docker network: the host reaches a published port
through the bridge network too, so anything on the machine would get in.

## OS / Path

| Variable | Where | Description |
|----------|-------|-------------|
| `HOME` | `datadir/datadir.go` | Linux/macOS: base for `~/.nyaanchiver/`. `docker/Dockerfile` sets it to `/app/data`, so the state lives in the `/app/data` volume, next to the `config.json` the entrypoint writes there. Before that a root container kept it in `/root` (lost with the container) and any other user got `HOME=/` (not writable) |
| `APPDATA` | `datadir/datadir.go` | Windows: base for `%APPDATA%\.nyaanchiver\` |
| `INVOCATION_ID`, `XDG_CURRENT_DESKTOP`, `XDG_SESSION_TYPE` | `diagnostics/environment.go` | Read only to describe the machine in a bug report (running under systemd, desktop, session). They change no behavior |

## Test-Only

| Variable | Default | Where | Description |
|----------|---------|-------|-------------|
| `DAEMON_URL` | — (unset = skip) | `tests/integration/integration_test.go` | Daemon base URL for integration tests. **Must be set explicitly or every integration test skips** — the suite overwrites the config of whatever daemon answers, so it must never find a developer's daemon by accident. Set to `http://daemon:8091` by `docker-compose.test.yml`. When set but empty/unreachable, tests also skip. The `http://localhost:8091` fallback is only used to build the URL once the gate has passed |
| `TEST_COMPLETED_PATH` | `~/aad-test/library` | `tests/integration/integration_test.go` | `completed_anime_path` the integration tests write. Docker overrides it to `/app/data/aad-test/library` |
| `TEST_QBITTORRENT_URL`, `TEST_QBITTORRENT_PASSWORD` | — (unset = skip) | `tests/integration/integration_test.go` | The qBittorrent the integration suite points the daemon at (`PUT /config`). No default on purpose: unset, every integration test skips, so the suite never drives a real qBittorrent. `docker-compose.test.yml` sets `http://mock-qbittorrent:8080` and the mock's password |
| `SCENARIO` | — | `tests/mocks/anilist/`, `tests/mocks/nyaa/` | `"empty"` = mock returns empty data |
| `PORT` | `8080`/`8081`/`8082`/`8080` | `tests/mocks/*/mock_server.go` | Listen port for each mock server (Anilist, Nyaa, GitHub, qBittorrent) |
| `QBIT_USERNAME`, `QBIT_PASSWORD`, `QBIT_API_KEY` | `admin`, `adminadmin`, — | `tests/mocks/qbittorrent/` | The mock qBittorrent's WebUI login, and an API key it also accepts when set |
| `MOCK_DOWNLOAD_SECONDS`, `MOCK_FILE_MB` | `30`, `350` | `tests/mocks/qbittorrent/` | How long a torrent takes to "download" in the mock qBittorrent, and the size of each file it makes up (written sparse) |
| `MOCK_WEBAPI` | `2.16.2` | `tests/mocks/qbittorrent/` | The Web API version the mock qBittorrent reports and answers like: `2.16.2` is qBittorrent 5.3 (204, 401, JSON add result, the strict `setShareLimits`), `2.11.3` is 5.0 (`Ok.`/`Fails.`) |
| `LATEST_TAG` | `v99.0.0` | `tests/mocks/github/` | The release tag the GitHub mock answers, as the latest release and as the one-entry release list |
| `SANDBOX_PORT`, `SANDBOX_ANILIST_PORT`, `SANDBOX_NYAA_PORT`, `SANDBOX_GITHUB_PORT`, `SANDBOX_QBIT_PORT`, `SANDBOX_KITSU_PORT` | `8092`, `18080`, `18081`, `18082`, `18083`, `18084` | `scripts/sandbox.sh` | Ports for the `make sandbox` daemon and its five mocks. The default `8092` lets it run next to a real daemon on `8091` |
| `SANDBOX_VERSION` | `0.0.1` | `scripts/sandbox.sh` | Version the sandbox daemon is built as. Not `dev`: a dev build never runs the update check, and the sandbox wants the badge |
| `SANDBOX_SKIP_FRONTEND` | — | `scripts/sandbox.sh` | `1` = don't rebuild the frontend, embed the last `dist/` |
| `TEST_LOGGER_INIT` | — | `logger/logger_test.go` | When empty, auto-inits logger for tests |
