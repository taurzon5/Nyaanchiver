#!/bin/sh
set -e

CONFIG_DIR="/app/data/.nyaanchiver"
CONFIG_FILE="$CONFIG_DIR/config.json"

# The data folder from before the rename to Nyaanchiver moves here first, as the daemon's own start
# does (decisions/227): writing a fresh config.json into a new, empty folder would hide the old one
# and keep the daemon from ever moving it.
OLD_CONFIG_DIR="/app/data/.autoAnimeDownloader"
if [ ! -e "$CONFIG_DIR" ] && [ -d "$OLD_CONFIG_DIR" ]; then
    mv "$OLD_CONFIG_DIR" "$CONFIG_DIR"
    echo "Moved $OLD_CONFIG_DIR to $CONFIG_DIR (the rename to Nyaanchiver)"
fi

# Create the directory if it does not exist
mkdir -p "$CONFIG_DIR"

# csv_to_json_array "a, b ,c" -> ["a","b","c"]; "" -> []
# anilist_usernames, mal_usernames and excluded_lists are arrays in config.json; the env vars are CSV.
csv_to_json_array() {
    echo "$1" | awk -F, '{
        out = ""; n = 0
        for (i = 1; i <= NF; i++) {
            gsub(/^[ \t]+|[ \t]+$/, "", $i)
            if ($i == "") continue
            gsub(/\\/, "\\\\", $i); gsub(/"/, "\\\"", $i)
            if (n++) out = out ","
            out = out "\"" $i "\""
        }
        printf "[%s]", out
    }'
}

# json_string 'a"b' -> "a\"b": a JSON string, quotes and backslashes escaped.
json_string() {
    printf '"%s"' "$(printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g')"
}

# Defaults. ANILIST_USERNAME/EXCLUDED_LIST (singular) are accepted as a legacy fallback from
# older images, but the generated config.json always uses the current plural keys.
ANILIST_USERNAMES="${ANILIST_USERNAMES:-${ANILIST_USERNAME:-}}"
MAL_USERNAMES="${MAL_USERNAMES:-}"
COMPLETED_ANIME_PATH="${COMPLETED_ANIME_PATH:-/app/downloads/completed}"
CHECK_INTERVAL="${CHECK_INTERVAL:-10}"
# 0 = no per-anime episode limit, the app's own default (decisions/158).
MAX_EPISODES_PER_ANIME="${MAX_EPISODES_PER_ANIME:-0}"
EPISODE_RETRY_LIMIT="${EPISODE_RETRY_LIMIT:-5}"
DELETE_WATCHED_EPISODES="${DELETE_WATCHED_EPISODES:-true}"
EXCLUDED_LISTS="${EXCLUDED_LISTS:-${EXCLUDED_LIST:-}}"
# The user's own qBittorrent: the app ships no torrent client and starts none (decisions/021).
# QBITTORRENT_URL is its WebUI address as this container reaches it; required for a first config.
# The user name and password are optional here: they can be typed in Settings -> Torrent Client.
QBITTORRENT_URL="${QBITTORRENT_URL:-}"
QBITTORRENT_USERNAME="${QBITTORRENT_USERNAME:-}"
QBITTORRENT_PASSWORD="${QBITTORRENT_PASSWORD:-}"
NL='
'
QBITTORRENT_JSON=""
if [ -n "$QBITTORRENT_URL" ]; then
    QBITTORRENT_JSON=",${NL}  \"qbittorrent_url\": $(json_string "$QBITTORRENT_URL")"
    if [ -n "$QBITTORRENT_USERNAME" ]; then
        QBITTORRENT_JSON="${QBITTORRENT_JSON},${NL}  \"qbittorrent_username\": $(json_string "$QBITTORRENT_USERNAME")"
    fi
    if [ -n "$QBITTORRENT_PASSWORD" ]; then
        QBITTORRENT_JSON="${QBITTORRENT_JSON},${NL}  \"qbittorrent_password\": $(json_string "$QBITTORRENT_PASSWORD")"
    fi
fi

need_qbittorrent() {
    echo "Nyaanchiver downloads through your own qBittorrent (5.0 or later, with its WebUI on)." >&2
    echo "It ships none. Set QBITTORRENT_URL (NYAANCHIVER_QBITTORRENT_URL in docker/.env) to its WebUI address" >&2
    echo "as this container reaches it, e.g. http://qbittorrent:8080 for a container on the same" >&2
    echo "network, or http://host.docker.internal:8080 for one on this machine." >&2
    echo "See docs/guides/options.md, section Docker." >&2
    exit 1
}

# Convert DELETE_WATCHED_EPISODES to a JSON boolean
if [ "$DELETE_WATCHED_EPISODES" = "true" ] || [ "$DELETE_WATCHED_EPISODES" = "1" ]; then
    DELETE_WATCHED_EPISODES_JSON="true"
else
    DELETE_WATCHED_EPISODES_JSON="false"
fi

# Create or update config.json
if [ ! -f "$CONFIG_FILE" ] || [ -n "$FORCE_CONFIG_UPDATE" ]; then
    [ -n "$QBITTORRENT_URL" ] || need_qbittorrent
    cat > "$CONFIG_FILE" <<EOF
{
  "completed_anime_path": "$COMPLETED_ANIME_PATH",
  "anilist_usernames": $(csv_to_json_array "$ANILIST_USERNAMES"),
  "mal_usernames": $(csv_to_json_array "$MAL_USERNAMES"),
  "check_interval": $CHECK_INTERVAL,
  "max_episodes_per_anime": $MAX_EPISODES_PER_ANIME,
  "episode_retry_limit": $EPISODE_RETRY_LIMIT,
  "delete_watched_episodes": $DELETE_WATCHED_EPISODES_JSON,
  "excluded_lists": $(csv_to_json_array "$EXCLUDED_LISTS")$QBITTORRENT_JSON
}
EOF
    # The qBittorrent password is in it: readable by the daemon's user only, as the daemon writes it.
    chmod 600 "$CONFIG_FILE"
    echo "Config file created/updated at $CONFIG_FILE"
elif [ -n "$QBITTORRENT_URL" ] && ! grep -q '"qbittorrent_url": "[^"]' "$CONFIG_FILE"; then
    # A config from before qBittorrent was required (the built-in client) has no qbittorrent_url,
    # or an empty one: QBITTORRENT_URL fills it in. One already set is the user's and stays.
    QBIT_URL_JSON="$(json_string "$QBITTORRENT_URL")" awk '
        BEGIN { v = ENVIRON["QBIT_URL_JSON"]; key = "\"qbittorrent_url\": \"\""; done = 0 }
        !done && (i = index($0, key)) > 0 {
            $0 = substr($0, 1, i - 1) "\"qbittorrent_url\": " v substr($0, i + length(key))
            done = 1
        }
        !done && NR == 1 && $0 == "{" && !has { print; print "  \"qbittorrent_url\": " v ","; done = 1; next }
        { print }
    ' has="$(grep -c '"qbittorrent_url"' "$CONFIG_FILE" || true)" "$CONFIG_FILE" > "$CONFIG_FILE.tmp"
    cat "$CONFIG_FILE.tmp" > "$CONFIG_FILE"
    rm -f "$CONFIG_FILE.tmp"
    if grep -q '"qbittorrent_url": "[^"]' "$CONFIG_FILE"; then
        echo "Config file at $CONFIG_FILE had no qBittorrent address: set it from QBITTORRENT_URL"
    else
        echo "Could not set qbittorrent_url in $CONFIG_FILE: set it in Settings -> Torrent Client" >&2
    fi
else
    echo "Config file already exists at $CONFIG_FILE, skipping..."
fi

# Run the original command
exec "$@"

