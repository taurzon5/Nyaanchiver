#!/usr/bin/env bash
# Installs (or updates) the app inside a Debian LXC container, as root, from the latest stable
# GitHub release (or the one --version / --pre-release picks): the system service of
# `install.sh --system`, plus what a container usually needs next to it. Run it inside the container
# (on Proxmox: `pct enter <id>`), not on the host:
#
#   curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install-lxc.sh | bash -s -- [options]
#
# Options:
#   --qbittorrent       install qbittorrent-nox (5.0 or later, Debian 13+) as a service running as the
#                       app's user, with a generated WebUI password, and point the app at it. Once it
#                       is set up, a run without it upgrades its package only (below)
#   --qbittorrent-port N  its WebUI port (default 8080)
#   --without-qbittorrent  leave the qBittorrent this script set up as it is, package included
#   --browser           the in-app browser's parts (Firefox ESR, KasmVNC): install.sh --with-browser.
#                       About 0.8 GB more RAM while the Browser page is open. Firefox runs inside
#                       bubblewrap only where the container allows user namespaces: on Proxmox,
#                       `pct set <id> -features nesting=1` on the HOST. The script checks and tells you.
#                       Once they are installed, every run updates them, and checks the sandbox again
#   --without-browser   leave the in-app browser's parts as they are
#   --library PATH      use PATH as the library: a folder in the container, usually one the Proxmox
#                       host bind-mounts in (see "Library mount" below). Checked writable by the app's user
#   --version TAG       install that exact release instead of the latest stable (e.g. v0.2.1-rc.1)
#   --pre-release       install the newest release, pre-releases included
#   --allow-proxmox-host  run on a Proxmox VE host anyway (refused otherwise): the app, its packages
#                       and its user then go on the hypervisor itself. Passed on to install.sh
#                       (both go to install.sh as they are; with neither it installs the latest stable)
#
# Library mount. A container can't mount a host folder itself: on the Proxmox HOST run
#   pct set <id> -mp0 /host/anime,mp=/mnt/anime
# then `--library /mnt/anime` here. In an unprivileged container (the default) the container's uids
# are the host's shifted by 100000, so the host folder must belong to 100000 + the app user's uid
# inside the container: this script prints the exact `chown` to run on the host when it can't write.
# qBittorrent runs as the same user, so both can write there.
#
# Running it again updates only what is installed and keeps every setting (decisions/283): the app;
# the in-app browser's parts once they are installed; the qBittorrent this script set up, its
# package only (apt --only-upgrade, its unit restarted only when the package changed), never its
# port, password or qBittorrent.conf. Nothing that isn't there is installed without its option.
# install.sh does those updates and ends with one line per component: updated, unchanged, or not
# installed. --qbittorrent given again redoes its whole setup instead; the WebUI password is
# generated once and kept in /root/qbittorrent-webui-password. The release is picked afresh on every
# run, not remembered: run again without --version or --pre-release, it goes to the latest stable
# release, even from a newer pre-release (a downgrade, e.g. v0.2.1-rc.1 back to v0.2.0 until v0.2.1
# ships). Pass the option again to stay on pre-releases.
set -euo pipefail

REPO="taurzon5/Nyaanchiver"
# nyaanchiver, unless an install made before the rename to Nyaanchiver runs as autoanimedownloader:
# that one keeps its account, whose home holds the app's data and qBittorrent's (decisions/227).
if [ -z "${SERVICE_USER:-}" ]; then
	SERVICE_USER=nyaanchiver
	if ! id -u nyaanchiver >/dev/null 2>&1 && id -u autoanimedownloader >/dev/null 2>&1; then
		SERVICE_USER=autoanimedownloader
	fi
fi
API="http://127.0.0.1:8091"
QBIT=0
WITHOUT_QBIT=0
QBIT_PORT=8080
BROWSER=0
WITHOUT_BROWSER=0
LIBRARY=""
ALLOW_PVE=0
RELEASE_ARGS=()
PASS_FILE=/root/qbittorrent-webui-password

die() {
	echo "error: $*" >&2
	exit 1
}
note() { echo "==> $*"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--qbittorrent) QBIT=1 ;;
	--without-qbittorrent) WITHOUT_QBIT=1 ;;
	--qbittorrent-port)
		[ $# -ge 2 ] || die "--qbittorrent-port needs a port"
		QBIT_PORT="$2"
		shift
		;;
	--browser) BROWSER=1 ;;
	--without-browser) WITHOUT_BROWSER=1 ;;
	--library)
		[ $# -ge 2 ] || die "--library needs a path"
		LIBRARY="$2"
		shift
		;;
	--version)
		[ $# -ge 2 ] || die "--version needs a release tag (e.g. v0.2.1-rc.1)"
		RELEASE_ARGS+=(--version "$2")
		shift
		;;
	--version=*) RELEASE_ARGS+=("$1") ;;
	--pre-release) RELEASE_ARGS+=(--pre-release) ;;
	--allow-proxmox-host) ALLOW_PVE=1 ;;
	-h | --help)
		# The comment block at the top, without the shebang.
		sed -n '2,/^set -euo pipefail$/{/^#/p;}' "$0" 2>/dev/null || echo "see the comment at the top of install-lxc.sh"
		exit 0
		;;
	*) die "unknown option: $1 (the options are --qbittorrent, --qbittorrent-port N, --without-qbittorrent, --browser, --without-browser, --library PATH, --version TAG, --pre-release, --allow-proxmox-host)" ;;
	esac
	shift
done
[ "$BROWSER" = 0 ] || [ "$WITHOUT_BROWSER" = 0 ] || die "--browser and --without-browser can't be used together"
[ "$QBIT" = 0 ] || [ "$WITHOUT_QBIT" = 0 ] || die "--qbittorrent and --without-qbittorrent can't be used together"

# Never on the Proxmox host itself: the app, qBittorrent and the browser belong inside a container,
# and the host's own apt, users and services must stay the hypervisor's. /etc/pve is the cluster
# file system every Proxmox VE host mounts; pveversion is its tool. Neither exists in a container.
if [ -d /etc/pve ] || command -v pveversion >/dev/null 2>&1; then
	[ "$ALLOW_PVE" = 1 ] || die "this is a Proxmox VE host, not a container: run the script inside the LXC container (pct enter <id>), or pass --allow-proxmox-host to install on the host anyway"
	echo "warning: installing on the Proxmox VE host itself (--allow-proxmox-host)" >&2
fi

[ "$(id -u)" = 0 ] || die "run it as root inside the container"
command -v apt-get >/dev/null 2>&1 || die "this script supports Debian containers only (no apt-get here)"
# shellcheck disable=SC1091
. /etc/os-release
[ "${ID:-}" = debian ] || die "this script supports Debian containers only (this is ${ID:-unknown})"
case "$QBIT_PORT" in '' | *[!0-9]*) die "--qbittorrent-port must be a number" ;; esac
if [ -n "$LIBRARY" ]; then
	case "$LIBRARY" in /*) ;; *) die "--library must be an absolute path" ;; esac
	[ -d "$LIBRARY" ] || die "$LIBRARY does not exist in the container: bind-mount it from the host first (pct set <id> -mp0 /host/folder,mp=$LIBRARY)"
fi

note "Installing the tools the installer needs..."
apt-get update -q
DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends curl ca-certificates unzip make

# The app itself: install.sh --system (next to this script when run from a checkout, else master's
# from GitHub, which can install any release: --version and --pre-release are passed through to it).
SELF_DIR=""
if [ -f "${BASH_SOURCE[0]:-}" ]; then
	SELF_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
fi
INSTALL_ARGS=(--system "${RELEASE_ARGS[@]}")
[ "$BROWSER" = 1 ] && INSTALL_ARGS+=(--with-browser)
[ "$WITHOUT_BROWSER" = 1 ] && INSTALL_ARGS+=(--without-browser)
# install.sh updates what is installed (decisions/283), so each update happens there, once. With
# --qbittorrent this script sets qBittorrent up itself below, apt install and restart included, so
# install.sh must leave it alone.
{ [ "$QBIT" = 1 ] || [ "$WITHOUT_QBIT" = 1 ]; } && INSTALL_ARGS+=(--without-qbittorrent)
[ "$ALLOW_PVE" = 1 ] && INSTALL_ARGS+=(--allow-proxmox-host)
# The browser's parts already here: install.sh updates them by itself (a failure there is a warning,
# the app being in place); here only the sandbox check and the summary run, as with --browser. Not
# by passing --with-browser, which would make that failure fatal.
installed_pkg() { dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q 'install ok installed'; }
if [ "$BROWSER" = 0 ] && [ "$WITHOUT_BROWSER" = 0 ] && installed_pkg kasmvncserver; then
	BROWSER=1
fi
if [ -n "$SELF_DIR" ] && [ -f "$SELF_DIR/install.sh" ]; then
	SERVICE_USER="$SERVICE_USER" bash "$SELF_DIR/install.sh" "${INSTALL_ARGS[@]}"
else
	curl -fsSL "https://raw.githubusercontent.com/$REPO/master/install.sh" | SERVICE_USER="$SERVICE_USER" bash -s -- "${INSTALL_ARGS[@]}"
fi
SERVICE_HOME=$(getent passwd "$SERVICE_USER" | cut -d: -f6)
[ -n "$SERVICE_HOME" ] || die "the service user $SERVICE_USER was not created"

# qBittorrent, as the app's user, so the files it writes are files the app may rename and delete.
QBIT_PASS=""
if [ "$QBIT" = 1 ]; then
	candidate=$(apt-cache policy qbittorrent-nox | sed -n 's/^ *Candidate: *//p')
	case "$candidate" in
	'' | '(none)') die "no qbittorrent-nox package in this Debian release: use Debian 13 (trixie) or later" ;;
	[0-4].* | 1:[0-4].*) die "Debian ${VERSION_CODENAME:-} has qBittorrent $candidate; the app needs 5.0 or later: use a Debian 13 (trixie) container" ;;
	esac
	note "Installing qBittorrent $candidate..."
	DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends qbittorrent-nox python3

	unit="qbittorrent-nox@$SERVICE_USER.service"
	if [ ! -f /lib/systemd/system/qbittorrent-nox@.service ] && [ ! -f /usr/lib/systemd/system/qbittorrent-nox@.service ]; then
		cat >/etc/systemd/system/qbittorrent-nox@.service <<'EOF'
[Unit]
Description=qBittorrent-nox for %i
Wants=network-online.target
After=network-online.target

[Service]
Type=exec
User=%i
ExecStart=/usr/bin/qbittorrent-nox
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF
	fi

	conf_dir="$SERVICE_HOME/.config/qBittorrent"
	conf="$conf_dir/qBittorrent.conf"
	if [ -f "$PASS_FILE" ]; then
		QBIT_PASS=$(cat "$PASS_FILE")
	fi
	if [ -f "$conf" ] && [ -z "$QBIT_PASS" ]; then
		# A qBittorrent this script didn't set up: its settings are left alone.
		note "$conf exists and was not made by this script: leaving its WebUI sign-in alone"
	elif [ ! -f "$conf" ]; then
		# First install: the WebUI's sign-in is set before qBittorrent ever starts, so it never runs
		# with its temporary password. qBittorrent stores PBKDF2-HMAC-SHA512, 100000 rounds.
		# Not `tr </dev/urandom | head`: head's exit kills tr with SIGPIPE, which pipefail turns into
		# a silent exit of the whole script.
		QBIT_PASS=$(python3 -c 'import secrets, string; print("".join(secrets.choice(string.ascii_letters + string.digits) for _ in range(20)))')
		umask 077
		printf '%s\n' "$QBIT_PASS" >"$PASS_FILE"
		umask 022
		hash=$(printf '%s' "$QBIT_PASS" | python3 -c '
import base64, hashlib, os, sys
salt = os.urandom(16)
key = hashlib.pbkdf2_hmac("sha512", sys.stdin.read().encode(), salt, 100000)
print("@ByteArray(%s:%s)" % (base64.b64encode(salt).decode(), base64.b64encode(key).decode()))')
		systemctl stop "$unit" 2>/dev/null || true
		install -d -o "$SERVICE_USER" -g "$(id -gn "$SERVICE_USER")" -m 0700 "$SERVICE_HOME/.config" "$conf_dir"
		cat >"$conf" <<EOF
[LegalNotice]
Accepted=true

[Preferences]
WebUI\\Port=$QBIT_PORT
WebUI\\Username=admin
WebUI\\Password_PBKDF2="$hash"
EOF
		chown "$SERVICE_USER:$(id -gn "$SERVICE_USER")" "$conf"
		chmod 0600 "$conf"
	fi
	systemctl daemon-reload
	systemctl enable "$unit" >/dev/null 2>&1
	systemctl restart "$unit"
	for _ in $(seq 1 30); do
		curl -fsS -o /dev/null "http://127.0.0.1:$QBIT_PORT" 2>/dev/null && break
		sleep 1
	done
	curl -fsS -o /dev/null "http://127.0.0.1:$QBIT_PORT" 2>/dev/null ||
		die "qBittorrent did not start: journalctl -u $unit"
fi

# The library: it must be writable by the app's user (and so by qBittorrent, the same user).
if [ -n "$LIBRARY" ]; then
	if ! runuser -u "$SERVICE_USER" -- test -w "$LIBRARY"; then
		uid=$(id -u "$SERVICE_USER")
		gid=$(id -g "$SERVICE_USER")
		echo
		echo "The app's user ($SERVICE_USER, uid $uid) can't write to $LIBRARY."
		# /proc/self/uid_map: "0 <host base> <count>"; a base other than 0 is an unprivileged container,
		# whose ids are the host's shifted by that base (100000 on Proxmox).
		ushift=$(awk 'NR == 1 {print $2}' /proc/self/uid_map 2>/dev/null || echo 0)
		gshift=$(awk 'NR == 1 {print $2}' /proc/self/gid_map 2>/dev/null || echo 0)
		if [ "${ushift:-0}" != 0 ]; then
			echo "This is an unprivileged container: on the Proxmox host, give the host folder to the"
			echo "shifted ids, then run this script again:"
			echo "  chown -R $((uid + ushift)):$((gid + gshift)) /path/on/the/host"
		else
			echo "Give it to that user, then run this script again:"
			echo "  chown -R $uid:$gid $LIBRARY"
		fi
		die "the library is not writable"
	fi
fi

# Point the app at what was just installed, through its own API (the CLI).
if [ "$QBIT" = 1 ] || [ -n "$LIBRARY" ]; then
	# /health answers without the login (decisions/234); a release from before it has only /status.
	for _ in $(seq 1 30); do
		{ curl -fsS -o /dev/null "$API/api/v1/health" 2>/dev/null || curl -fsS -o /dev/null "$API/api/v1/status" 2>/dev/null; } && break
		sleep 1
	done
	# A release from before the rename (--version) names the CLI autoanimedownloader and reads AAD_.
	CLI_BIN=/usr/local/bin/nyaanchiver
	[ -x "$CLI_BIN" ] || CLI_BIN=/usr/local/bin/autoanimedownloader
	cli() { NYAANCHIVER_API_ENDPOINT="$API" AAD_API_ENDPOINT="$API" "$CLI_BIN" "$@" >/dev/null; }
	if [ "$QBIT" = 1 ] && [ -n "$QBIT_PASS" ]; then
		note "Pointing the app at qBittorrent..."
		cli config set qbittorrent_url "http://127.0.0.1:$QBIT_PORT"
		cli config set qbittorrent_username admin
		cli config set qbittorrent_password "$QBIT_PASS"
	fi
	if [ -n "$LIBRARY" ]; then
		note "Using $LIBRARY as the library..."
		cli config set completed_anime_path "$LIBRARY"
	fi
fi

# The browser's sandbox: the same check the app makes before starting Firefox (sandboxProblem in
# src/internal/browser/process_linux.go), run as the app's user.
BROWSER_SANDBOX=""
if [ "$BROWSER" = 1 ]; then
	if runuser -u "$SERVICE_USER" -- bwrap --ro-bind / / --unshare-user --unshare-pid true >/dev/null 2>&1; then
		BROWSER_SANDBOX=1
	else
		BROWSER_SANDBOX=0
	fi
fi

ADDR=$(hostname -I 2>/dev/null | awk '{print $1}')
ADDR=${ADDR:-"<the container's address>"}
echo
echo "Done."
echo "  Web UI:       http://$ADDR:8091"
if [ "$BROWSER_SANDBOX" = 1 ]; then
	echo "  Browser:      http://$ADDR:8091/#/browser  (Firefox inside bubblewrap; ~0.8 GB RAM while open)"
elif [ "$BROWSER_SANDBOX" = 0 ]; then
	echo "  Browser:      http://$ADDR:8091/#/browser  (~0.8 GB RAM while open)"
	echo "                This container refuses user namespaces, so Firefox runs WITHOUT its sandbox."
	echo "                On the Proxmox host: pct set <id> -features nesting=1, then restart the container."
fi
if [ "$QBIT" = 1 ] && [ -n "$QBIT_PASS" ]; then
	echo "  qBittorrent:  http://$ADDR:$QBIT_PORT  (user admin, password in $PASS_FILE)"
elif [ "$QBIT" = 1 ]; then
	echo "  qBittorrent:  http://$ADDR:$QBIT_PORT  (your own sign-in: give it to the app in Configuration -> Torrent Client)"
fi
if [ -n "$LIBRARY" ]; then
	echo "  Library:      $LIBRARY"
else
	echo "  Library:      not set: bind-mount a host folder (pct set <id> -mp0 /host/anime,mp=/mnt/anime on the"
	echo "                host), then run this script again with --library /mnt/anime, or set it in the web UI"
fi
if [ "$QBIT" = 0 ] && installed_pkg qbittorrent-nox &&
	systemctl is-enabled --quiet "qbittorrent-nox@$SERVICE_USER.service" 2>/dev/null; then
	port=$(sed -n 's/^WebUI\\Port=\([0-9]*\)$/\1/p' "$SERVICE_HOME/.config/qBittorrent/qBittorrent.conf" 2>/dev/null | head -n 1) || port=""
	echo "  qBittorrent:  http://$ADDR:${port:-8080}  (set up by an earlier --qbittorrent: its package is kept"
	echo "                current, its settings untouched)"
elif [ "$QBIT" = 0 ]; then
	echo "  qBittorrent:  not installed here: give the app yours in Configuration -> Torrent Client"
fi
