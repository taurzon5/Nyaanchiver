# 283. An update refreshes only the components that are installed: the in-app browser's parts, and the package of the qBittorrent install-lxc.sh set up, never its settings

**Location:** `install.sh` — `pkg_installed`, `qbit_by_installer`, the block that sets
`BROWSER_AUTO`, `QBIT_UPGRADE` and the `*_LINE`s, `run_component`, `upgrade_qbittorrent`, the
single `apt-get update` after `make`, `print_components`; `--without-browser`,
`--without-qbittorrent`. `install-lxc.sh` — `INSTALL_ARGS` (`--without-qbittorrent` with
`--qbittorrent`), the `kasmvncserver` check that only sets `BROWSER=1`, the summary's qBittorrent
line. Tests: `src/tests/unit/installer_test.go` (stubbed `dpkg-query`, `apt-get`, `systemctl`).

**What it looks like:** `install.sh --system` with no option runs apt: it upgrades
`qbittorrent-nox`, restarts its unit, and downloads and installs KasmVNC's latest `.deb`. The user
never asked for either on that run. A failure there ends with exit 0, while `--with-browser` given
by hand stops the script on the same failure. `install-lxc.sh` finds the browser's parts but
doesn't pass `--with-browser`, and with `--qbittorrent` it tells `install.sh`
`--without-qbittorrent`, as if both were mistakes.

**Why it's right:** the user asked on 2026-12-09, "when updating, auto check browser and update it",
then set the rule: an update refreshes only the components that are installed, and installs nothing
that isn't there unless its option is given. The built-in updater runs `install.sh` of the new tag
([#280](280-the-daemon-never-replaces-its-own-binary-it-writes.md)), so an update that skipped them
would leave Firefox ESR without its security fixes and KasmVNC and qBittorrent on old releases for
good.

- **What counts as installed.** The browser: `kasmvncserver`. No distribution ships it, so only
  `--with-browser` (or the user by hand) put it there; `firefox-esr` alone is no sign, a desktop
  may have it for itself. qBittorrent: the `qbittorrent-nox` package **and** an enabled
  `qbittorrent-nox@<service user>.service`, which is what `install-lxc.sh --qbittorrent` leaves. A
  qBittorrent the user runs another way, or on another machine, is left alone.
- **qBittorrent gets its package and nothing else.** `apt-get install --only-upgrade` with
  `--force-confold`, and `systemctl try-restart` only when the version changed (a stopped one stays
  stopped). Never the port, the WebUI password, `qBittorrent.conf` or the app's `config set`:
  that is `--qbittorrent`'s setup, which only the user may ask for again.
- **Each update once.** `install.sh` does them all; `install-lxc.sh` decides nothing but its own
  sandbox check and summary. With `--qbittorrent` it does the whole setup itself (its own
  `apt-get install` and restart), so it passes `--without-qbittorrent` down. One `apt-get update`
  serves both components, run in the main shell: a flag set in a subshell is lost.
- **Root only.** apt needs root. A user install that finds them prints the command that would
  update them.
- **A warning, not a failure.** By then `make` has installed and restarted the app. Exiting 1 would
  report a failed update for an app that updated fine, and the built-in updater would show it as
  failed. Given by hand, `--with-browser` is still fatal: the user asked for exactly that.
- **`run_component` gives its subshell `set -e` of its own and is called as a plain command.** bash
  ignores `-e` inside anything tested by `||` or `if`, even after a `set -e` there, and
  `install_browser` relies on it for `apt-get`.
- **One line per component at the end** (app, in-app browser, qBittorrent: updated, unchanged, or
  not installed): the last lines a human reads, and what the updater keeps of the output.

**Don't "fix" by:**
- Installing a component an update finds missing ("bring everyone to the full set"): the user's
  rule is the opposite.
- Re-running the `--qbittorrent` setup on an update, or reading the generated password back into
  the app: an update must not change a port or a password the user may have changed in
  qBittorrent since.
- Detecting the browser by `firefox-esr` or a binary on `PATH`, or qBittorrent by the package
  alone: a desktop's own Firefox or qBittorrent would make every install run apt on them.
- Passing `--with-browser` from `install-lxc.sh` when it found the parts: a KasmVNC download that
  fails would stop the script before qBittorrent and the library are set.
- Dropping `--without-qbittorrent` from `install-lxc.sh --qbittorrent`: qBittorrent would be
  upgraded and restarted twice in one run.
- Wrapping a component as `run_component … || true` or `install_browser || warn`: `-e` is then off
  inside, and a failed `apt-get` would go on to install KasmVNC anyway.
