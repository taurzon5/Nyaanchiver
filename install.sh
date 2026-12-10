#!/usr/bin/env bash
# Installs (or updates) the latest release for the current user: binaries in ~/.local/bin and the
# systemd user service, through the `make install-user` shipped inside the release zip.
#
#   curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | bash
#
# On a headless server or LXC container (no desktop, no logged-in user), --system, as root, installs
# a system service instead (`make install-system`): binaries in /usr/local/bin and a service started
# at boot, running as SERVICE_USER (default nyaanchiver, created when missing; an install made before
# the rename to Nyaanchiver keeps its account, autoanimedownloader):
#
#   curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | sudo bash -s -- --system
#
# --with-browser (as root, Debian only) also installs the in-app browser's parts: Firefox ESR, a
# window manager, bubblewrap and CJK fonts with apt, and KasmVNC's .deb from its GitHub release,
# checked against the sha256 GitHub publishes for it; with --system it adds the service user to group
# render when a GPU is passed in. Alone it only installs or updates those parts:
#
#   curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | sudo bash -s -- --system --with-browser
#
# An update refreshes only what is installed, and installs nothing that isn't there unless asked
# (decisions/283). After the app, as root:
#   - the in-app browser's parts, once they are installed (dpkg lists kasmvncserver), as if
#     --with-browser were given; --without-browser leaves them as they are;
#   - the qBittorrent install-lxc.sh --qbittorrent set up (qbittorrent-nox installed and
#     qbittorrent-nox@<service user>.service enabled): its package only, with apt's --only-upgrade,
#     and its unit restarted only when the package changed. Its port, password and qBittorrent.conf
#     are never touched; --without-qbittorrent leaves it as it is. Any other qBittorrent is left alone.
# A failure there is a warning, since the app is in place by then. An install as a user, which can't
# run apt, prints the command that updates them instead. The run ends with one line per component:
# updated, unchanged, or not installed.
#
# Which release: the latest stable one by default. --version TAG installs that exact release
# (`--version v0.2.1-rc.1`; the leading v is optional), --pre-release the newest release with
# pre-releases counted. They choose the app's release, so they go with an app install, not with
# --with-browser alone:
#
#   curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | bash -s -- --pre-release
#
# On a Proxmox VE host it refuses to run; --allow-proxmox-host installs there anyway.
#
# Running it again updates: install-user stops the service, replaces the binaries and starts it.
# Every run picks its release afresh and remembers none: without --version or --pre-release it
# installs the latest stable release, even over a pre-release, which can be a downgrade (an
# installed v0.2.1-rc.1 becomes v0.2.0 until v0.2.1 ships). Pass the same option again to stay on
# pre-releases.
# The app downloads through the user's own qBittorrent and installs none: the script only says so,
# and warns when it finds no qBittorrent here (it may run on another machine). It only upgrades the
# one install-lxc.sh set up, as above.
# The asset is picked by its suffix, not by its full name, so the project prefix in the zip name can
# change without breaking this script. The checksum check is mandatory: this is curl into bash; the
# .sha256 is read from the same release as the zip, whichever release that is.
set -euo pipefail

REPO="taurzon5/Nyaanchiver"

die() {
	echo "error: $*" >&2
	exit 1
}

# The system service's account: nyaanchiver, unless an install made before the rename to Nyaanchiver
# runs as autoanimedownloader and there is no nyaanchiver: that one keeps its account, whose home
# holds the data (decisions/227). The same rule as SERVICE_USER in the zip's Makefile.
default_service_user() {
	if ! id -u nyaanchiver >/dev/null 2>&1 && id -u autoanimedownloader >/dev/null 2>&1; then
		echo autoanimedownloader
	else
		echo nyaanchiver
	fi
}

TARGET=install-user
WITH_BROWSER=0
WITHOUT_BROWSER=0
WITHOUT_QBIT=0
APP_INSTALL=1
VERSION=""
PRE_RELEASE=0
ALLOW_PVE=0
while [ $# -gt 0 ]; do
	case "$1" in
	--system) TARGET=install-system ;;
	--with-browser) WITH_BROWSER=1 ;;
	--without-browser) WITHOUT_BROWSER=1 ;;
	--without-qbittorrent) WITHOUT_QBIT=1 ;;
	--version)
		[ $# -ge 2 ] || die "--version needs a release tag (e.g. v0.2.1-rc.1)"
		VERSION="$2"
		shift
		;;
	--version=*) VERSION="${1#--version=}" ;;
	--pre-release) PRE_RELEASE=1 ;;
	--allow-proxmox-host) ALLOW_PVE=1 ;;
	*) die "unknown option: $1 (the options are --system, --with-browser, --without-browser, --without-qbittorrent, --version TAG, --pre-release and --allow-proxmox-host)" ;;
	esac
	shift
done
[ "$WITH_BROWSER" = 0 ] || [ "$WITHOUT_BROWSER" = 0 ] || die "--with-browser and --without-browser can't be used together"
# --with-browser alone installs or updates the browser's parts and leaves the app as it is.
if [ "$WITH_BROWSER" = 1 ] && [ "$TARGET" = install-user ]; then
	APP_INSTALL=0
fi
if [ -n "$VERSION" ] || [ "$PRE_RELEASE" = 1 ]; then
	[ "$APP_INSTALL" = 1 ] || die "--version and --pre-release choose the app's release, and --with-browser alone installs no app"
	[ -z "$VERSION" ] || [ "$PRE_RELEASE" = 0 ] || die "--version and --pre-release can't be used together"
fi
if [ -n "$VERSION" ]; then
	case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac
	case "$VERSION" in
	v | *[!A-Za-z0-9._-]*) die "--version: '$VERSION' is not a release tag (e.g. v0.2.1-rc.1)" ;;
	esac
fi

[ "$(uname -s)" = "Linux" ] || die "only Linux is supported by this script (Windows: download the .exe from the releases page)"
# Never on a Proxmox VE host (/etc/pve, pveversion): the hypervisor's apt, users and services stay
# its own. Install in a container or a VM; install-lxc.sh does it for an LXC.
# --allow-proxmox-host is the user's explicit way past it.
if [ -d /etc/pve ] || command -v pveversion >/dev/null 2>&1; then
	[ "$ALLOW_PVE" = 1 ] || die "this is a Proxmox VE host: install in a container or VM instead (for an LXC: pct enter <id>, then install-lxc.sh), or pass --allow-proxmox-host to install on the host anyway"
	echo "warning: installing on the Proxmox VE host itself (--allow-proxmox-host)" >&2
fi
if { [ "$TARGET" = install-system ] || [ "$WITH_BROWSER" = 1 ]; } && [ "$(id -u)" != "0" ]; then
	die "--system and --with-browser need root: run it with sudo"
fi

# The components an update refreshes besides the app, only when they are installed (decisions/283).
# kasmvncserver tells the browser's parts: no distribution ships it, so only --with-browser (or a
# hand install) put it here. qBittorrent counts only when install-lxc.sh --qbittorrent set it up:
# the package and its enabled qbittorrent-nox@<service user> unit.
pkg_installed() {
	command -v dpkg-query >/dev/null 2>&1 &&
		dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q 'install ok installed'
}
pkg_version() { dpkg-query -W -f='${Version}' "$1" 2>/dev/null || true; }
BROWSER_PACKAGES=(firefox-esr matchbox-window-manager bubblewrap fonts-noto-cjk kasmvncserver)
browser_versions() {
	local p
	for p in "${BROWSER_PACKAGES[@]}"; do
		pkg_installed "$p" && printf '%s %s\n' "$p" "$(pkg_version "$p")"
	done
	return 0
}
QBIT_UNIT="qbittorrent-nox@${SERVICE_USER:-$(default_service_user)}.service"
qbit_by_installer() {
	pkg_installed qbittorrent-nox && systemctl is-enabled --quiet "$QBIT_UNIT" 2>/dev/null
}

IS_ROOT=0
[ "$(id -u)" = "0" ] && IS_ROOT=1
# What happens to each, and the line the run ends with.
BROWSER_AUTO=0
BROWSER_LINE="not installed (skipped)"
QBIT_UPGRADE=0
QBIT_LINE="not installed by install-lxc.sh (left alone)"
BROWSER_HINT=0
QBIT_HINT=0
if [ "$WITH_BROWSER" = 1 ]; then
	BROWSER_LINE="installed"
elif pkg_installed kasmvncserver; then
	if [ "$APP_INSTALL" = 0 ]; then
		BROWSER_LINE="left as it is"
	elif [ "$WITHOUT_BROWSER" = 1 ]; then
		BROWSER_LINE="installed, not updated (--without-browser)"
	elif [ "$IS_ROOT" = 1 ]; then
		WITH_BROWSER=1
		BROWSER_AUTO=1
	else
		BROWSER_LINE="installed, not updated: that needs root (see above)"
		BROWSER_HINT=1
	fi
fi
if [ "$APP_INSTALL" = 0 ]; then
	QBIT_LINE="left as it is"
elif qbit_by_installer; then
	if [ "$WITHOUT_QBIT" = 1 ]; then
		QBIT_LINE="installed, not touched here (--without-qbittorrent)"
	elif [ "$IS_ROOT" = 1 ]; then
		QBIT_UPGRADE=1
	else
		QBIT_LINE="installed, not updated: that needs root (see above)"
		QBIT_HINT=1
	fi
elif pkg_installed qbittorrent-nox; then
	QBIT_LINE="installed but not set up by install-lxc.sh (left alone)"
fi

# apt-get update once for the whole run, before any subshell: a flag set inside one is lost.
APT_UPDATED=0
apt_update_once() {
	if [ "$APT_UPDATED" = 0 ]; then
		apt-get update -q
		APT_UPDATED=1
	fi
}

# The changed packages of two `browser_versions` lists, "pkg old -> new, ...", or nothing.
changed_packages() {
	local before=$1 after=$2 p old new out=""
	while read -r p new; do
		[ -n "$p" ] || continue
		old=$(printf '%s\n' "$before" | awk -v p="$p" '$1 == p {print $2}')
		[ "$old" = "$new" ] || out="${out:+$out, }$p ${old:-none} -> $new"
	done <<<"$after"
	printf '%s' "$out"
}

# run_component NAME FUNCTION: runs FUNCTION after the app is in place, where a failure is said and
# not fatal; COMPONENT_OK says how it went. The subshell gets its own -e, and run_component must be
# called as a plain command: bash ignores -e inside anything tested by || or if, even after a
# `set -e` there, and the functions rely on it (apt-get).
COMPONENT_OK=1
run_component() {
	local name=$1 status
	set +e
	(
		set -e
		"$2"
	)
	status=$?
	set -e
	COMPONENT_OK=1
	if [ "$status" != 0 ]; then
		COMPONENT_OK=0
		echo "warning: $name was not updated (see above), the app was: run this again to retry" >&2
	fi
}

# upgrade_qbittorrent upgrades qbittorrent-nox and nothing else: no config, no port, no password.
upgrade_qbittorrent() {
	apt_update_once
	DEBIAN_FRONTEND=noninteractive apt-get install -y -q --only-upgrade -o Dpkg::Options::=--force-confold qbittorrent-nox
}

# install_browser installs the in-app browser's parts (docs/superpowers/specs/2026-11-27-in-app-
# browser-design.md, step 2): Debian's firefox-esr (only ESR loads the app's unsigned gathering
# add-on), matchbox-window-manager (keeps Firefox the size of the page), bubblewrap (Firefox's
# sandbox where the container allows it), fonts-noto-cjk (Japanese release names), and KasmVNC, which
# no distribution packages: its .deb for this Debian release from GitHub, sha256-checked.
install_browser() {
	command -v apt-get >/dev/null 2>&1 || die "--with-browser needs apt (Debian): install KasmVNC and firefox-esr by hand"
	# shellcheck disable=SC1091
	. /etc/os-release
	[ "${ID:-}" = debian ] || die "--with-browser supports Debian only (this is ${ID:-unknown}): install KasmVNC and firefox-esr by hand"
	local codename="${VERSION_CODENAME:-}" deb_arch
	deb_arch=$(dpkg --print-architecture)
	[ -n "$codename" ] || die "can't tell this Debian release's codename"

	echo "Installing Firefox ESR, matchbox-window-manager, bubblewrap and CJK fonts..."
	apt_update_once
	DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
		firefox-esr matchbox-window-manager bubblewrap fonts-noto-cjk ca-certificates

	local kasm_json kasm_url kasm_sum kasm_deb
	kasm_json=$(curl -fsSL "https://api.github.com/repos/kasmtech/KasmVNC/releases/latest") ||
		die "failed to query KasmVNC's latest release from GitHub"
	kasm_url=$(printf '%s\n' "$kasm_json" |
		sed -n 's/.*"browser_download_url": *"\([^"]*kasmvncserver_debian_'"$codename"'_[^"]*_'"$deb_arch"'\.deb\)".*/\1/p' | head -n 1)
	[ -n "$kasm_url" ] || die "KasmVNC's latest release has no .deb for Debian $codename ($deb_arch)"
	kasm_deb="$TMP/$(basename "$kasm_url")"
	# The asset's sha256, from the "digest" field next to its name in the release JSON.
	# One field per line; the asset's "name" comes first, its "digest" a few fields later (after the
	# uploader object).
	kasm_sum=$(printf '%s\n' "$kasm_json" | tr ',' '\n' |
		awk -v n="\"$(basename "$kasm_url")\"" 'index($0, "\"name\"") && index($0, n) {f=1} f && /"digest"/ {print; exit}' |
		sed -n 's/.*"digest": *"sha256:\([0-9a-f]\{64\}\)".*/\1/p')
	[ -n "$kasm_sum" ] || die "GitHub gave no sha256 for $(basename "$kasm_url"), aborting"
	echo "Downloading $(basename "$kasm_url")..."
	curl -fsSL -o "$kasm_deb" "$kasm_url" || die "failed to download $kasm_url"
	echo "$kasm_sum  $kasm_deb" | sha256sum -c --quiet - || die "checksum mismatch for $(basename "$kasm_url"), aborting"
	DEBIAN_FRONTEND=noninteractive apt-get install -y -q "$kasm_deb"

	# A GPU passed into the container: the service user may draw on it.
	local user="${SERVICE_USER:-$(default_service_user)}"
	if id -u "$user" >/dev/null 2>&1 && getent group render >/dev/null 2>&1 && ls /dev/dri/renderD* >/dev/null 2>&1; then
		usermod -aG render "$user"
		echo "Added $user to group render (GPU drawing for the browser)"
		# The unit from before the rename too: --with-browser alone may run on an install not upgraded yet.
		systemctl try-restart nyaanchiver.service autoanimedownloader.service 2>/dev/null || true
	fi
	echo "In-app browser ready: open the web UI's Browser page."
}

# browser_line describes what the browser's run changed, from the package versions before it.
browser_line() {
	local before=$1 changed
	changed=$(changed_packages "$before" "$(browser_versions)")
	if [[ $'\n'$before != *$'\n'"kasmvncserver "* ]]; then
		echo "installed"
	elif [ -n "$changed" ]; then
		echo "updated ($changed)"
	else
		echo "unchanged"
	fi
}

# The run's last lines, one per component (decisions/283): what the built-in updater keeps the tail
# of, and what a human reads last.
print_components() {
	echo
	echo "Components:"
	echo "  app:             $APP_LINE"
	echo "  in-app browser:  $BROWSER_LINE"
	echo "  qBittorrent:     $QBIT_LINE"
}

for bin in curl unzip sha256sum make; do
	command -v "$bin" >/dev/null 2>&1 || die "'$bin' is required but not installed"
done

if [ "$APP_INSTALL" = 0 ]; then
	TMP=$(mktemp -d)
	trap 'rm -rf "$TMP"' EXIT
	browser_before=$(browser_versions)
	install_browser
	APP_LINE="left as it is (--with-browser alone)"
	BROWSER_LINE=$(browser_line "$browser_before")
	print_components
	exit 0
fi

case "$(uname -m)" in
x86_64 | amd64) ARCH=Linux_x86 ;;
aarch64 | arm64) ARCH=Linux_Arm64 ;;
*) die "unsupported architecture: $(uname -m)" ;;
esac

# releases/latest is the latest stable release: GitHub leaves pre-releases and drafts out of it. The
# release list is newest first and keeps pre-releases, so its first zip for this architecture is the
# newest release that has one (decisions/221).
if [ -n "$VERSION" ]; then
	RELEASE_API="releases/tags/$VERSION"
	WHICH="release $VERSION"
elif [ "$PRE_RELEASE" = 1 ]; then
	RELEASE_API="releases?per_page=20"
	WHICH="newest release (pre-releases included)"
else
	RELEASE_API="releases/latest"
	WHICH="latest stable release"
fi
RELEASE_JSON=$(curl -fsSL "https://api.github.com/repos/$REPO/$RELEASE_API") ||
	die "failed to query the $WHICH from GitHub (the releases: https://github.com/$REPO/releases)"

# One field per line, whether GitHub's JSON comes indented or on one line, so the first match is the
# first in the document.
ZIP_URL=$(printf '%s\n' "$RELEASE_JSON" | tr ',' '\n' |
	sed -n 's/.*"browser_download_url": *"\([^"]*_'"$ARCH"'_v[^"]*\.zip\)".*/\1/p' | head -n 1)
[ -n "$ZIP_URL" ] || die "no $ARCH zip found in the $WHICH"
TAG=$(printf '%s\n' "$ZIP_URL" | sed -n 's|.*/releases/download/\([^/]*\)/.*|\1|p')
case "$TAG" in
*-*) echo "Installing $TAG, a pre-release" ;;
*) echo "Installing ${TAG:-the $WHICH}" ;;
esac

ZIP=$(basename "$ZIP_URL")
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

echo "Downloading $ZIP..."
curl -fsSL -o "$TMP/$ZIP" "$ZIP_URL" || die "failed to download $ZIP_URL"
curl -fsSL -o "$TMP/$ZIP.sha256" "$ZIP_URL.sha256" || die "failed to download $ZIP_URL.sha256"

(cd "$TMP" && sha256sum -c --quiet "$ZIP.sha256") || die "checksum mismatch for $ZIP, aborting"
unzip -q "$TMP/$ZIP" -d "$TMP"

PKG_DIR="$TMP/${ZIP%.zip}"
[ -f "$PKG_DIR/Makefile" ] || die "unexpected zip layout: $PKG_DIR/Makefile not found"

# A release from before the rename names it autoanimedownloader-system.service: --version can pick one.
if [ "$TARGET" = install-system ] && [ ! -f "$PKG_DIR/nyaanchiver-system.service" ] &&
	[ ! -f "$PKG_DIR/autoanimedownloader-system.service" ]; then
	die "release ${TAG:-$ZIP} has no system service yet; install without --system, or pick a newer release"
fi

# The version installed now, from the CLI (urfave's --version, in every release): the daemon's own
# --version is newer than most installs.
BIN_DIR="$HOME/.local/bin"
[ "$TARGET" = install-system ] && BIN_DIR=/usr/local/bin
APP_BEFORE=""
for cli in "$BIN_DIR/nyaanchiver" "$BIN_DIR/autoanimedownloader"; do
	if [ -x "$cli" ]; then
		APP_BEFORE=$(timeout 10 "$cli" --version 2>/dev/null | awk 'NR == 1 {print $NF}') || APP_BEFORE=""
		break
	fi
done
APP_BEFORE=${APP_BEFORE#v}

make --no-print-directory -C "$PKG_DIR" "$TARGET"

APP_AFTER=${TAG#v}
if [ -z "$APP_BEFORE" ]; then
	APP_LINE="installed ${TAG:-$ZIP}"
elif [ "$APP_BEFORE" = "$APP_AFTER" ]; then
	APP_LINE="unchanged ($TAG, installed again)"
else
	APP_LINE="updated v$APP_BEFORE -> $TAG"
fi

# One apt-get update for both, in this shell: the components below run in subshells.
if [ "$BROWSER_AUTO" = 1 ] || [ "$QBIT_UPGRADE" = 1 ]; then
	apt-get update -q || echo "warning: apt-get update failed: the packages below may stay as they are" >&2
	APT_UPDATED=1
fi

browser_before=$(browser_versions)
if [ "$BROWSER_AUTO" = 1 ]; then
	echo "The in-app browser's parts are installed here: updating them too (--without-browser skips this)"
	run_component "the in-app browser" install_browser
	if [ "$COMPONENT_OK" = 1 ]; then
		BROWSER_LINE=$(browser_line "$browser_before")
	else
		BROWSER_LINE="update failed (see the warning above)"
	fi
elif [ "$WITH_BROWSER" = 1 ]; then
	install_browser
	BROWSER_LINE=$(browser_line "$browser_before")
fi

if [ "$QBIT_UPGRADE" = 1 ]; then
	echo "qBittorrent was set up by install-lxc.sh: upgrading its package only (--without-qbittorrent skips this)"
	qbit_before=$(pkg_version qbittorrent-nox)
	run_component "qBittorrent" upgrade_qbittorrent
	qbit_after=$(pkg_version qbittorrent-nox)
	if [ "$COMPONENT_OK" = 0 ]; then
		QBIT_LINE="update failed (see the warning above), still $qbit_before"
	elif [ "$qbit_before" = "$qbit_after" ]; then
		QBIT_LINE="unchanged ($qbit_after)"
	else
		# Restarted only when the package changed, and only if it runs: a stopped one stays stopped.
		systemctl try-restart "$QBIT_UNIT" || echo "warning: $QBIT_UNIT did not restart: systemctl status $QBIT_UNIT" >&2
		QBIT_LINE="updated $qbit_before -> $qbit_after, $QBIT_UNIT restarted"
	fi
fi

if [ "$BROWSER_HINT" = 1 ]; then
	echo "The in-app browser's parts (KasmVNC, Firefox ESR) are installed here, and updating them needs root:"
	echo "  curl -fsSL https://raw.githubusercontent.com/$REPO/master/install.sh | sudo bash -s -- --with-browser"
fi
if [ "$QBIT_HINT" = 1 ]; then
	echo "The qBittorrent install-lxc.sh set up is installed here, and updating it needs root:"
	echo "  sudo apt-get update && sudo apt-get install --only-upgrade qbittorrent-nox && sudo systemctl try-restart $QBIT_UNIT"
fi

if [ "$TARGET" = install-user ]; then
	case ":$PATH:" in
	*":$HOME/.local/bin:"*) ;;
	*) echo "note: $HOME/.local/bin is not in your PATH; add it to use the CLI" ;;
	esac
fi

# The app ships no torrent client (decisions/021): it drives the user's own qBittorrent.
echo
echo "Nyaanchiver downloads through your own qBittorrent (5.0 or later), which it does not install."
if ! command -v qbittorrent-nox >/dev/null 2>&1 && ! command -v qbittorrent >/dev/null 2>&1; then
	echo "No qBittorrent was found on this machine: install one (on Debian/Ubuntu, 'sudo apt install"
	echo "qbittorrent-nox'), or use one on another machine that sees the same library folder."
fi
echo "Turn on its WebUI, then give the app its address and sign-in in Settings -> Torrent Client"
echo "(default http://127.0.0.1:8080, user admin). How to run one: https://github.com/$REPO#requirements"

print_components
