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
# Once they are installed (dpkg lists kasmvncserver), an app install as root updates them too, as if
# --with-browser were given, and says so: an update never leaves the browser behind. A failure there
# is a warning, since the app is in place by then. --without-browser leaves them as they are. An
# install as a user, which can't run apt, prints the command that updates them instead.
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
# and warns when it finds no qBittorrent here (it may run on another machine).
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
APP_INSTALL=1
VERSION=""
PRE_RELEASE=0
ALLOW_PVE=0
while [ $# -gt 0 ]; do
	case "$1" in
	--system) TARGET=install-system ;;
	--with-browser) WITH_BROWSER=1 ;;
	--without-browser) WITHOUT_BROWSER=1 ;;
	--version)
		[ $# -ge 2 ] || die "--version needs a release tag (e.g. v0.2.1-rc.1)"
		VERSION="$2"
		shift
		;;
	--version=*) VERSION="${1#--version=}" ;;
	--pre-release) PRE_RELEASE=1 ;;
	--allow-proxmox-host) ALLOW_PVE=1 ;;
	*) die "unknown option: $1 (the options are --system, --with-browser, --without-browser, --version TAG, --pre-release and --allow-proxmox-host)" ;;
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

# The browser's parts already here: an app install updates them with the app. kasmvncserver is the
# telling package, as no distribution ships it: only --with-browser (or a hand install) puts it
# here. Root only, which apt needs; a user install says how instead.
browser_installed() {
	command -v dpkg-query >/dev/null 2>&1 &&
		dpkg-query -W -f='${Status}' kasmvncserver 2>/dev/null | grep -q 'install ok installed'
}
BROWSER_AUTO=0
BROWSER_HINT=0
if [ "$APP_INSTALL" = 1 ] && [ "$WITH_BROWSER" = 0 ] && [ "$WITHOUT_BROWSER" = 0 ] && browser_installed; then
	if [ "$(id -u)" = "0" ]; then
		WITH_BROWSER=1
		BROWSER_AUTO=1
		echo "The in-app browser's parts are installed here: updating them too (--without-browser skips this)"
	else
		BROWSER_HINT=1
	fi
fi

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
	apt-get update -q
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
	echo "In-app browser installed: open the web UI's Browser page."
}

for bin in curl unzip sha256sum make; do
	command -v "$bin" >/dev/null 2>&1 || die "'$bin' is required but not installed"
done

if [ "$APP_INSTALL" = 0 ]; then
	TMP=$(mktemp -d)
	trap 'rm -rf "$TMP"' EXIT
	install_browser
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
make --no-print-directory -C "$PKG_DIR" "$TARGET"

if [ "$BROWSER_AUTO" = 1 ]; then
	# The app is in place by now: a browser update that fails is said, not fatal. The subshell gets
	# its own -e: bash ignores -e inside one tested by || or if, and install_browser relies on it.
	set +e
	(
		set -e
		install_browser
	)
	browser_status=$?
	set -e
	if [ "$browser_status" != 0 ]; then
		echo "warning: the in-app browser's parts were not updated (see above), the app was: run this again with --with-browser to retry" >&2
	fi
elif [ "$WITH_BROWSER" = 1 ]; then
	install_browser
fi
if [ "$BROWSER_HINT" = 1 ]; then
	echo "The in-app browser's parts (KasmVNC, Firefox ESR) are installed here, and updating them needs root:"
	echo "  curl -fsSL https://raw.githubusercontent.com/$REPO/master/install.sh | sudo bash -s -- --with-browser"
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
