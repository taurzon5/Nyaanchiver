#!/usr/bin/env bash
# Removes what install-lxc.sh installed inside a Debian LXC container, as root. Run it inside the
# container (on Proxmox: `pct enter <id>`), never on the host:
#
#   curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/uninstall-lxc.sh | bash -s -- [options]
#
# With no option it removes the app: its service, its two binaries (the CLI and the daemon) and its
# built-in updater (nyaanchiver-update.path, .service, the runner and /var/lib/nyaanchiver-update). It
# keeps the app's data (config, state.db, logs) in the service user's home, so installing again
# picks up where it left off.
#
# Options:
#   --qbittorrent  also remove the qBittorrent install-lxc.sh set up: its service, the
#                  qbittorrent-nox package and /root/qbittorrent-webui-password. Its settings and
#                  torrent list stay in the service user's home unless --purge
#   --browser      also remove the in-app browser's parts: kasmvncserver, firefox-esr,
#                  matchbox-window-manager, bubblewrap and fonts-noto-cjk
#   --purge        also delete the service user and its home: the app's config, state.db and logs,
#                  qBittorrent's settings and torrent list, the browser's profile. Implies
#                  --qbittorrent (its qBittorrent runs as that user). Refused while a download
#                  folder of the app holding files is inside that home: move the anime out first
#   --all          all three
#   --yes          don't ask before removing (asked on the terminal otherwise, even when piped)
#   --allow-proxmox-host  run on a Proxmox VE host anyway (refused otherwise): for an install made
#                  there with install-lxc.sh --allow-proxmox-host
#
# Never touched: the library and every other download folder outside the service user's home, and
# the host. Packages apt pulled in for the removed ones stay; `apt-get autoremove` lists them.
set -euo pipefail

# nyaanchiver, unless an install made before the rename to Nyaanchiver runs as autoanimedownloader:
# an upgrade keeps that account (decisions/227).
if [ -z "${SERVICE_USER:-}" ]; then
	SERVICE_USER=nyaanchiver
	if ! id -u nyaanchiver >/dev/null 2>&1 && id -u autoanimedownloader >/dev/null 2>&1; then
		SERVICE_USER=autoanimedownloader
	fi
fi
SERVICE_NAME=nyaanchiver.service
# The service and binaries of an install from before the rename, never upgraded: removed too.
OLD_SERVICE_NAME=autoanimedownloader.service
# The built-in updater the zip's Makefile installs with the system service.
UPDATE_PATH=nyaanchiver-update.path
UPDATE_SERVICE=nyaanchiver-update.service
UPDATE_RESULT_DIR=/var/lib/nyaanchiver-update
BIN_DIR=/usr/local/bin
PASS_FILE=/root/qbittorrent-webui-password
BROWSER_PACKAGES=(kasmvncserver firefox-esr matchbox-window-manager bubblewrap fonts-noto-cjk)
QBIT=0
BROWSER=0
PURGE=0
YES=0
ALLOW_PVE=0

die() {
	echo "error: $*" >&2
	exit 1
}
note() { echo "==> $*"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--qbittorrent) QBIT=1 ;;
	--browser) BROWSER=1 ;;
	--purge) PURGE=1 ;;
	--all) QBIT=1 BROWSER=1 PURGE=1 ;;
	--yes | -y) YES=1 ;;
	--allow-proxmox-host) ALLOW_PVE=1 ;;
	-h | --help)
		sed -n '2,/^set -euo pipefail$/{/^#/p;}' "$0" 2>/dev/null || echo "see the comment at the top of uninstall-lxc.sh"
		exit 0
		;;
	*) die "unknown option: $1 (the options are --qbittorrent, --browser, --purge, --all, --yes, --allow-proxmox-host)" ;;
	esac
	shift
done
# qBittorrent runs as the service user, with its settings in that user's home: it can't outlive it.
[ "$PURGE" = 1 ] && QBIT=1

# Never on the Proxmox host itself (see install-lxc.sh): /etc/pve and pveversion exist only there.
if [ -d /etc/pve ] || command -v pveversion >/dev/null 2>&1; then
	[ "$ALLOW_PVE" = 1 ] || die "this is a Proxmox VE host, not a container: run the script inside the LXC container (pct enter <id>), or pass --allow-proxmox-host to uninstall from the host"
	echo "warning: uninstalling from the Proxmox VE host itself (--allow-proxmox-host)" >&2
fi
[ "$(id -u)" = 0 ] || die "run it as root inside the container"

SERVICE_HOME=""
if id -u "$SERVICE_USER" >/dev/null 2>&1; then
	SERVICE_HOME=$(getent passwd "$SERVICE_USER" | cut -d: -f6)
fi
# The data folder, or the one from before the rename when the daemon never started after the upgrade.
DATA_DIR=""
if [ -n "$SERVICE_HOME" ]; then
	DATA_DIR="$SERVICE_HOME/.nyaanchiver"
	[ ! -d "$DATA_DIR" ] && [ -d "$SERVICE_HOME/.autoAnimeDownloader" ] && DATA_DIR="$SERVICE_HOME/.autoAnimeDownloader"
fi
QBIT_UNIT="qbittorrent-nox@$SERVICE_USER.service"

# The app's download folders, read from its config.json: --purge must not delete the anime.
download_folders() {
	[ -n "$DATA_DIR" ] && [ -f "$DATA_DIR/config.json" ] || return 0
	command -v python3 >/dev/null 2>&1 || {
		sed -n 's/.*"\(completed_anime_path\|incomplete_path\|path\)": *"\([^"]*\)".*/\2/p' "$DATA_DIR/config.json"
		return 0
	}
	python3 - "$DATA_DIR/config.json" <<'PY'
import json, sys
try:
    cfg = json.load(open(sys.argv[1]))
except Exception:
    sys.exit(0)
for p in [cfg.get("completed_anime_path"), cfg.get("incomplete_path")] + [r.get("path") for r in cfg.get("download_roots") or [] if isinstance(r, dict)]:
    if p:
        print(p)
PY
}

if [ "$PURGE" = 1 ] && [ -n "$SERVICE_HOME" ]; then
	home_real=$(realpath -m "$SERVICE_HOME")
	while IFS= read -r folder; do
		[ -n "$folder" ] || continue
		case "$(realpath -m "$folder")/" in
		"$home_real"/*)
			[ -d "$folder" ] && [ -n "$(ls -A "$folder" 2>/dev/null)" ] &&
				die "the download folder $folder is inside $SERVICE_HOME, which --purge deletes: move the anime out first (or empty it), then run this again"
			;;
		esac
	done < <(download_folders)
fi

# What will go, said before anything goes.
echo "This removes, in this container:"
echo "  - the app's service ($SERVICE_NAME) and $BIN_DIR/nyaanchiver{,-daemon}, and those from before the rename ($OLD_SERVICE_NAME, $BIN_DIR/autoanimedownloader{,-daemon}) if there"
echo "  - the updater: $UPDATE_PATH, $UPDATE_SERVICE, $BIN_DIR/nyaanchiver-update and $UPDATE_RESULT_DIR, if there"
[ "$QBIT" = 1 ] && echo "  - qBittorrent: $QBIT_UNIT, the qbittorrent-nox package, $PASS_FILE"
[ "$BROWSER" = 1 ] && echo "  - the browser's packages: ${BROWSER_PACKAGES[*]}"
if [ "$PURGE" = 1 ] && [ -n "$SERVICE_HOME" ]; then
	echo "  - the user $SERVICE_USER and its home $SERVICE_HOME (the app's config, state.db and logs$([ "$QBIT" = 1 ] && echo ", qBittorrent's settings and torrent list"))"
	echo "    To keep the logs, first run: nyaanchiver logs export"
else
	echo "It keeps the app's data${DATA_DIR:+ in $DATA_DIR}: installing again picks it up."
fi
echo "The library and download folders outside ${SERVICE_HOME:-the service user home} are not touched."
if [ "$YES" = 0 ]; then
	# Read from the terminal: with `curl ... | bash` the script itself is on stdin.
	{ : >/dev/tty; } 2>/dev/null || die "no terminal to ask on: run again with --yes"
	printf 'Type yes to continue: ' >/dev/tty
	read -r answer </dev/tty || answer=""
	[ "$answer" = yes ] || die "nothing removed"
fi

note "Removing the app's service and binaries..."
# The built-in updater first (decisions/280), so no request starts it while the app goes.
for unit in "$UPDATE_PATH" "$UPDATE_SERVICE"; do
	systemctl disable --now "$unit" >/dev/null 2>&1 || true
	rm -f "/etc/systemd/system/$unit"
done
rm -f "$BIN_DIR/nyaanchiver-update"
rm -rf "$UPDATE_RESULT_DIR"
for unit in "$SERVICE_NAME" "$OLD_SERVICE_NAME"; do
	systemctl disable --now "$unit" >/dev/null 2>&1 || true
	rm -f "/etc/systemd/system/$unit"
done
rm -f "$BIN_DIR/nyaanchiver" "$BIN_DIR/nyaanchiver-daemon" "$BIN_DIR/autoanimedownloader" "$BIN_DIR/autoanimedownloader-daemon"

if [ "$QBIT" = 1 ]; then
	note "Removing qBittorrent..."
	systemctl disable --now "$QBIT_UNIT" >/dev/null 2>&1 || true
	# The unit file install-lxc.sh wrote when Debian's package had none; the package's own goes with it.
	if grep -q '^Description=qBittorrent-nox for %i$' /etc/systemd/system/qbittorrent-nox@.service 2>/dev/null; then
		rm -f /etc/systemd/system/qbittorrent-nox@.service
	fi
	if dpkg -s qbittorrent-nox >/dev/null 2>&1; then
		DEBIAN_FRONTEND=noninteractive apt-get purge -y -q qbittorrent-nox
	fi
	rm -f "$PASS_FILE"
fi

if [ "$BROWSER" = 1 ]; then
	installed=()
	for pkg in "${BROWSER_PACKAGES[@]}"; do
		dpkg -s "$pkg" >/dev/null 2>&1 && installed+=("$pkg")
	done
	if [ "${#installed[@]}" -gt 0 ]; then
		note "Removing the browser's packages: ${installed[*]}..."
		DEBIAN_FRONTEND=noninteractive apt-get purge -y -q "${installed[@]}"
	fi
fi

systemctl daemon-reload 2>/dev/null || true

if [ "$PURGE" = 1 ] && [ -n "$SERVICE_HOME" ]; then
	note "Deleting the user $SERVICE_USER and $SERVICE_HOME..."
	pkill -u "$SERVICE_USER" 2>/dev/null || true
	sleep 1
	userdel "$SERVICE_USER" 2>/dev/null || true
	case "$SERVICE_HOME" in
	/ | /root | /home | /var | /var/lib | /usr | /etc) die "refusing to delete $SERVICE_HOME" ;;
	esac
	rm -rf -- "$SERVICE_HOME"
fi

echo
echo "Done."
if [ "$PURGE" = 0 ] && [ -n "$DATA_DIR" ]; then
	echo "  Kept: $DATA_DIR (and the user $SERVICE_USER). --purge deletes them."
fi
if [ "$QBIT" = 0 ] && systemctl list-unit-files "$QBIT_UNIT" >/dev/null 2>&1 && systemctl is-enabled "$QBIT_UNIT" >/dev/null 2>&1; then
	echo "  qBittorrent still runs ($QBIT_UNIT): --qbittorrent removes it."
fi
