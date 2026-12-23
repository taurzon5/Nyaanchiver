#!/usr/bin/env bash
# Runs a throwaway daemon for poking at the real web UI (by hand, or with a Playwright script on
# Firefox as the sandbox skill does) without touching the real installation:
#   - HOME points at .sandbox/home, so ~/.nyaanchiver is a scratch copy, wiped on
#     every start (config, state, torrents, daemon.log all live there). .sandbox/reports/ is the
#     one thing kept: the screenshots and videos a browser check leaves for the developer
#   - its own port (SANDBOX_PORT, default 8092), so it runs next to a real daemon on 8091
#   - AniList and Nyaa are the mocks in src/tests/mocks — no real network for the watch list or
#     the search; .sandbox/nyaa-torrents/<id>.torrent is what Nyaa's /download/<id>.torrent serves
#     (matching found files, decisions/215)
#   - the torrent client is the mock qBittorrent (src/tests/mocks/qbittorrent), never the user's:
#     a magnet added to it "downloads" in MOCK_DOWNLOAD_SECONDS (default 30) and its files land in
#     .sandbox/library as sparse files, so nothing real is ever downloaded
#   - DISPLAY/WAYLAND_DISPLAY unset: no tray icon, and no browser tab opened on the desktop
#   - a config.json is written before boot, so the first-boot onboarding is skipped
#   - the login (decisions/234) is in its "everyone but this machine" mode, with no account, so a
#     browser at http://localhost:$PORT opens the app as before; SANDBOX_LOGIN=1 leaves auth.json
#     out, and the app asks to create the account and then to sign in
#   - GitHub is a mock too (src/tests/mocks/github, latest = v99.0.0), and the daemon is built as
#     SANDBOX_VERSION (default 0.0.1) instead of "dev", which never checks: the update badge shows
#     up about two minutes after boot, when the first update check runs
# Runs in the foreground; Ctrl+C — or `kill "$(cat .sandbox/sandbox.pid)"` from another shell —
# stops the daemon and the mocks. From another shell it has to be TERM, not INT: a script started
# in the background with `&` inherits SIGINT as ignored, and a non-interactive bash can't trap it.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SANDBOX="$ROOT/.sandbox"
PORT="${SANDBOX_PORT:-8092}"
ANILIST_PORT="${SANDBOX_ANILIST_PORT:-18080}"
NYAA_PORT="${SANDBOX_NYAA_PORT:-18081}"
GITHUB_PORT="${SANDBOX_GITHUB_PORT:-18082}"
QBIT_PORT="${SANDBOX_QBIT_PORT:-18083}"
KITSU_PORT="${SANDBOX_KITSU_PORT:-18084}"
VERSION="${SANDBOX_VERSION:-0.0.1}"

for p in "$PORT" "$ANILIST_PORT" "$NYAA_PORT" "$GITHUB_PORT" "$QBIT_PORT" "$KITSU_PORT"; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$p") 2>/dev/null; then
    echo "port $p is already in use — stop whatever holds it or set SANDBOX_PORT/SANDBOX_ANILIST_PORT/SANDBOX_NYAA_PORT/SANDBOX_GITHUB_PORT/SANDBOX_QBIT_PORT/SANDBOX_KITSU_PORT" >&2
    exit 1
  fi
done

mkdir -p "$SANDBOX"
find "$SANDBOX" -mindepth 1 -maxdepth 1 ! -name reports -exec rm -rf {} +
mkdir -p "$SANDBOX/bin" "$SANDBOX/home/.nyaanchiver" "$SANDBOX/library"

if [[ "${SANDBOX_SKIP_FRONTEND:-}" != "1" ]]; then
  echo "==> Building frontend..."
  (cd "$ROOT/src/internal/frontend" && bun install --frozen-lockfile >/dev/null && bun run build >/dev/null)
fi

echo "==> Building daemon and mocks..."
(cd "$ROOT" && go build -ldflags "-X github.com/taurzon5/Nyaanchiver/src/internal/version.Version=$VERSION" -o "$SANDBOX/bin/daemon" ./src/cmd/daemon)
(cd "$ROOT/src/tests/mocks/anilist" && go build -o "$SANDBOX/bin/mock-anilist" .)
(cd "$ROOT/src/tests/mocks/nyaa" && go build -o "$SANDBOX/bin/mock-nyaa" .)
(cd "$ROOT/src/tests/mocks/github" && go build -o "$SANDBOX/bin/mock-github" .)
(cd "$ROOT/src/tests/mocks/qbittorrent" && go build -o "$SANDBOX/bin/mock-qbittorrent" .)
(cd "$ROOT/src/tests/mocks/kitsu" && go build -o "$SANDBOX/bin/mock-kitsu" .)

cat > "$SANDBOX/home/.nyaanchiver/config.json" <<EOF
{
  "anilist_usernames": ["sandbox"],
  "completed_anime_path": "$SANDBOX/library",
  "min_free_disk_gb": 0,
  "min_seeders": 0,
  "qbittorrent_url": "http://127.0.0.1:$QBIT_PORT",
  "qbittorrent_username": "sandbox",
  "qbittorrent_password": "sandbox",
  "qbittorrent_manage_settings": true
}
EOF

if [ "${SANDBOX_LOGIN:-0}" != "1" ]; then
  printf '{\n  "mode": "disabled_for_local"\n}\n' > "$SANDBOX/home/.nyaanchiver/auth.json"
  chmod 600 "$SANDBOX/home/.nyaanchiver/auth.json"
fi

pids=()
cleanup() {
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
  wait 2>/dev/null || true
  rm -f "$SANDBOX/sandbox.pid"
}
trap cleanup EXIT INT TERM
echo $$ > "$SANDBOX/sandbox.pid"

PORT="$ANILIST_PORT" "$SANDBOX/bin/mock-anilist" >"$SANDBOX/mock-anilist.log" 2>&1 &
pids+=($!)
mkdir -p "$SANDBOX/nyaa-torrents"
MOCK_NYAA_TORRENTS="$SANDBOX/nyaa-torrents" PORT="$NYAA_PORT" "$SANDBOX/bin/mock-nyaa" >"$SANDBOX/mock-nyaa.log" 2>&1 &
pids+=($!)
PORT="$GITHUB_PORT" "$SANDBOX/bin/mock-github" >"$SANDBOX/mock-github.log" 2>&1 &
pids+=($!)
PORT="$QBIT_PORT" QBIT_USERNAME=sandbox QBIT_PASSWORD=sandbox "$SANDBOX/bin/mock-qbittorrent" >"$SANDBOX/mock-qbittorrent.log" 2>&1 &
pids+=($!)
PORT="$KITSU_PORT" "$SANDBOX/bin/mock-kitsu" >"$SANDBOX/mock-kitsu.log" 2>&1 &
pids+=($!)

env -u DISPLAY -u WAYLAND_DISPLAY \
  HOME="$SANDBOX/home" \
  PORT=":$PORT" \
  ENVIRONMENT=dev \
  ANILIST_API_URL="http://127.0.0.1:$ANILIST_PORT" \
  NYAA_URL="http://127.0.0.1:$NYAA_PORT" \
  GITHUB_API_URL="http://127.0.0.1:$GITHUB_PORT" \
  KITSU_URL="http://127.0.0.1:$KITSU_PORT" \
  "$SANDBOX/bin/daemon" >"$SANDBOX/daemon.out" 2>&1 &
daemon_pid=$!
pids+=("$daemon_pid")

for _ in $(seq 1 50); do
  if (exec 3<>"/dev/tcp/127.0.0.1/$PORT") 2>/dev/null; then break; fi
  if ! kill -0 "$daemon_pid" 2>/dev/null; then
    echo "daemon exited during startup — see $SANDBOX/daemon.out" >&2
    exit 1
  fi
  sleep 0.2
done

cat <<EOF

Sandbox up: http://localhost:$PORT
  data dir   $SANDBOX/home/.nyaanchiver
  logs       $SANDBOX/daemon.out, mock-anilist.log, mock-nyaa.log, mock-github.log, mock-qbittorrent.log, mock-kitsu.log
  qBittorrent http://127.0.0.1:$QBIT_PORT (the mock; user and password: sandbox)
  CLI        NYAANCHIVER_API_ENDPOINT=http://localhost:$PORT go run ./src/cmd/cli <command>
Ctrl+C to stop.
EOF

wait "$daemon_pid"
