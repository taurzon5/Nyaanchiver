# 280. The daemon never replaces its own binary: it writes the tag it wants, and a systemd path unit runs that release's own install.sh

**Location:** `internal/updates/install.go` — `Installer` (`Support`, `watchesRequest`, `Request`,
`Status`, `readResult`, `AutoRequest`); `internal/api/endpoint_update.go` — `GET/POST /update`,
`PUT /config/updates`; `cmd/daemon/main.go` — `updates.NewInstaller`, `--version`;
`infra/linux/nyaanchiver-update.sh` (the runner), `nyaanchiver-update.path`,
`nyaanchiver-update.service`, `nyaanchiver-update-system.service`; `infra/linux/Makefile` —
`do-install-update-system`, `do-install-update-user`, `do-uninstall-update-user`,
`uninstall-system`; the root `Makefile`'s `package-linux*` (the files go into the zip);
`uninstall-lxc.sh`. Tests: `internal/updates/install_test.go`, `api/endpoint_update_test.go`,
`tests/unit/updater_test.go` (the zip's Makefile and the runner, against stubs).

**What it looks like:** "Update now" in the web UI doesn't update anything itself. The daemon writes
one line, a tag, into `<data folder>/update-request` and answers 202. A systemd path unit notices
the file and starts a oneshot service, which downloads `install.sh` **of that tag** from GitHub and
runs it, which downloads the release zip, which runs `make`, which stops the daemon, replaces it and
starts it again. Four moving parts for what a Go program could do in one: download the zip,
check it, swap the binary, exec itself.

**Why it's right:** the user asked on 2026-12-09 for an in-app updater, for the Debian LXC they run
it in (`install-lxc.sh`, a system service as user `nyaanchiver`).

- **The daemon can't replace itself there.** It runs as `nyaanchiver`; the binaries are root's, in
  `/usr/local/bin`, and the unit is root's. Giving the service user write access to its own binary
  would let anything that takes the daemon over keep itself there for good.
- **One install path.** An update is exactly what the user would run by hand: `install.sh
  --version <tag>`, `--system` for a system install. The checksum check, the unit files, the
  rename leftovers ([#227](227-the-rename-to-nyaanchiver-moves-the-old-data.md)) and the browser's and
  qBittorrent's packages ([#283](283-an-app-install-updates-the-in-app-browsers-parts.md)) stay in one
  script. A second updater in Go would drift from it.
- **That tag's install.sh, not master's.** The release and its installer were tested together;
  master's may expect files a later release ships.
- **Restarting the app doesn't stop downloads.** qBittorrent is its own process. The daemon picks
  its torrents up again when it comes back, and the first start of the new version backs up first
  ([#261](261-backups-are-one-zip-of-configjson-authjson-and.md)). qBittorrent itself restarts only
  when the update upgraded its package, for the one `install-lxc.sh --qbittorrent` set up (#283);
  it resumes its torrents on its own.
- **Where it works is what is installed, not a guess.** `Support` offers it only when a
  `nyaanchiver-update.path` (system, or the user's) has `PathExists=` this daemon's own request: a
  unit watching another data folder would never see it. Otherwise `why_not` says what to do:
  Docker (`docker compose pull`, then `up -d`), Windows (the new `.exe`), a `dev` build, and an
  install without the unit (the `install.sh` command that adds it, system or user by which app
  unit exists). `install-global` gets no updater and removes one `install-user` left: its runner
  would run `install.sh` as a user install and move the app to `~/.local/bin`, leaving the old
  binaries in `/usr/local/bin`. For the same reason its `why_not` (found by its user unit's
  `ExecStart=/usr/local/bin/…`) says to `make uninstall-global` before installing with `install.sh`.
- **States come from files, not memory.** The daemon is restarted mid-update, so `GET /update` reads
  the request (`requested`) and the runner's result (`running`, `done`, `failed`; a result still
  `running` 35 minutes after it started reads as failed, past the unit's 30-minute timeout). The
  result is a few `key=value` lines and the tail of the output: the runner is bash with no JSON
  encoder, and escaping a log in bash is where bugs hide. The new daemon can come up while the
  runner still updates the browser's parts: the state stays `running` until it ends.
- **`why_not` is shown as the daemon sends it**, in the web UI and the CLI, not mapped from
  `why_not_code` to the frontend's messages ([#66](066-a-banner-is-degraded-state-a-toast-is-an-action.md)'s rule for
  `pass_error`): it carries facts about this install the code can't, the install command for the
  units that exist (system, user, or `install-global`'s uninstall first). The code is there to
  branch on, not to rebuild the text.
- **The runner is one bash function called at the end, with the exit on the same line**
  (`main "$@"; exit $?`): `make` replaces the script file while it runs, and bash reads a script as
  it goes. `install` writes a new file, so the old one's text stays readable, but a line read after
  `main` returned would come from wherever the old offset points if it were ever overwritten in
  place. One line leaves nothing to read.

**Don't "fix" by:**
- Splitting `main "$@"; exit $?` back into two lines, or adding code after it: see the runner rule.
- Downloading and swapping the binary from the daemon, or giving the service user sudo or write
  access to `/usr/local/bin`: the service user would own the code root runs at boot.
- Fetching master's `install.sh` in the runner: an old release would install with a newer installer.
- Offering "Update now" whenever the OS is Linux: a dev build, a Docker container, an install by
  hand or `install-global` has no runner, and the request would sit there forever.
- Restarting `nyaanchiver-update.service` from the Makefile: it is the unit running `make`, and the
  update would kill itself. Only the path unit is enabled.
- Keeping the state in the daemon's memory: the restart in the middle of an update loses it.
