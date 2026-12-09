# 283. An app install updates the in-app browser's parts once they are installed, and a failure there is only a warning

**Location:** `install.sh` — `browser_installed`, `BROWSER_AUTO`, `BROWSER_HINT`, the `set +e` /
`( set -e; install_browser )` block after `make`; `install-lxc.sh` — the `dpkg-query` check that
sets `BROWSER=1` without passing `--with-browser`, and `--without-browser`.

**What it looks like:** `install.sh --system`, with no browser option, runs apt, downloads
KasmVNC's latest `.deb` and installs it. The user never asked for the browser on that run. And
when that part fails, the script carries on with exit 0, while `--with-browser` given by hand
stops the script on the same failure. `install-lxc.sh` finds the same thing but doesn't pass
`--with-browser` down, as if it forgot.

**Why it's right:** the user asked on 2026-12-09, "when updating, auto check browser and update
it". An update that leaves the browser's parts behind leaves Firefox ESR without its security
fixes and KasmVNC on an old release, and the built-in updater, which runs `install.sh` of the new
tag, would never touch them.
`kasmvncserver` is the sign: no distribution ships it, so it is only there if `--with-browser` (or
the user, by hand) put it there. `firefox-esr` alone is no sign, a desktop may have it for itself.

- **Root only.** apt needs root. A user install that finds the parts prints the command that
  updates them (`sudo … --with-browser`) instead of failing.
- **A warning, not a failure.** By then `make` has installed and restarted the app. Exiting 1
  would report a failed update for an app that updated fine, and the built-in updater would show
  "failed" for it. The warning is in the output, which the updater keeps the tail of. Given by
  hand, `--with-browser` is still fatal: the user asked for exactly that.
- **The subshell gets `set -e` of its own.** `install_browser` leans on `-e` for `apt-get`, and
  bash ignores `-e` inside a subshell tested by `||` or `if`. So: `set +e`, a plain `( set -e; … )`,
  read `$?`, `set -e` again.
- **`install-lxc.sh` leaves it to `install.sh`** so the failure stays a warning there too; it only
  sets `BROWSER=1` for its sandbox check and summary, as `--browser` does.
- **`--without-browser`** in both scripts skips it, for someone who keeps the browser parts at a
  version of their own.

**Don't "fix" by:**
- Auto-detecting qBittorrent the same way in `install-lxc.sh`: `--qbittorrent` rewrites its WebUI
  port (and, the first time, its sign-in). Only the user may ask for that.
- Detecting the browser by `firefox-esr` or by the binaries on `PATH`: a desktop's own Firefox
  would make every install run apt.
- Passing `--with-browser` from `install-lxc.sh` when it found the parts: a KasmVNC download that
  fails would stop the script before qBittorrent and the library are set.
- Wrapping the call as `install_browser || warn`: inside it `-e` is off, and a failed `apt-get`
  would go on to install KasmVNC anyway.
