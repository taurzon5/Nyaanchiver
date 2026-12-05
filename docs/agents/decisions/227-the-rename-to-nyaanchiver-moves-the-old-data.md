# 227. The rename to Nyaanchiver moves the old data folder once, keeps the AAD_ env names as aliases and keeps names stored outside the app

**Location:**
- `internal/datadir/datadir.go` — `Path` (moves the folder, daemon only), `Find` and `In` (look
  without moving, for the CLI), `SetReadOnly` (the `--debug-anime` run: `Path` answers as `Find`).
- `internal/env/env.go` — `Get`, `Names`.
- `cmd/cli/datadir.go` and `internal/cli/process.go` — `datadir.Find`.
- The kept names: `QBittorrentCategory` in `files.DefaultConfig` and the fallback in
  `torrents/qbittorrent.go`; `browser.GatherAddonID`; `.aad_root`
  ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)).
- The install side: `infra/linux/Makefile` (`do-remove-old-user`, `do-remove-old-system`,
  `SERVICE_USER`), `install.sh` (`default_service_user`), `install-lxc.sh`, `uninstall-lxc.sh`,
  `docker/entrypoint.sh`.

Tests: `TestPath_MovesTheFolderFromBeforeTheRename`, `TestPath_KeepsAnExistingNewFolder`,
`TestPath_ReadOnlyMovesNothing`, `TestGet_NewNameFirstThenOld`.

**What it looks like:**
- Two folder names in `datadir`.
- Every `NYAANCHIVER_`/`AAD_` variable read through a helper instead of `os.Getenv`. The unprefixed
  ones (`PORT`, `ENVIRONMENT`, `LOG_CONSOLE_LEVEL`, the entrypoint's) never had an old name and stay
  on `os.Getenv`.
- "autoanimedownloader" still in the qBittorrent category, the gathering add-on's id and the
  service account of an install made before the rename, and `aad` in the download-folder marker and
  the scratch probes.

**Why it's right:** the user renamed the app to Nyaanchiver on 2026-12-05 ("change auto anime
downloader to nyaanchiver everywhere"). They chose:
- the names `nyaanchiver` and `nyaanchiver-daemon`, with the module path
  `github.com/taurzon5/Nyaanchiver`;
- moving the data folder rather than copying it;
- the `NYAANCHIVER_` env names with the `AAD_` ones still working.

An install made before the rename has to come through the upgrade with its data, its torrents and
its library.

- **The folder moves once, in the daemon only.** On its first start without `.nyaanchiver`,
  `datadir.Path` renames `.autoAnimeDownloader` to it. Both share a parent, so nothing is copied
  ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)). Every path the app uses is
  built from the folder at run time, and none is stored, so nothing inside needs rewriting.
  - **A move that fails stops the start.** An empty new folder would hide the user's data, and
    since the new folder would then exist, it would also stop the move from ever happening.
  - **The CLI only looks** (`datadir.Find`): an older daemon may still be running on the old folder.
    Moving the folder out from under it would split the data in two.
  - **So does the debug run.** `make debug-anime` and `debug-batch` start the daemon binary with
    `--debug-anime`, often beside an installed daemon of another version. `datadir.SetReadOnly`
    makes its `Path` answer as `Find`: it reads the folder where it is and creates nothing, as
    `state.SetReadOnly` keeps it from writing ([#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)).
  - **Docker's entrypoint moves it itself** before it writes `config.json`. Otherwise it would create
    the new folder with a fresh config, and the daemon would never move the old one.
- **`NYAANCHIVER_<NAME>` first, then `AAD_<NAME>`** (`env.Get`; `env.Names` for urfave/cli), so
  scripts, `docker/.env` files and shells set up before the rename keep working. The compose file
  nests the defaults the same way.
- **Names kept, because something outside the app stores them:**
  - **qBittorrent category `autoanimedownloader`:** the app finds its torrents by category. A
    config saved before the field existed takes the default, so a new default would orphan every
    torrent already there.
  - **Gathering add-on id `gather@autoanimedownloader.local`:** Firefox keeps add-ons by id in each
    profile. A new id would leave the old add-on installed beside the new one, both gathering.
  - **`.aad_root`:** renaming it reads as a download-folder swap and clears the library paths
    ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md); v1.0.0.md D11, still open). The
    scratch probes `.aad_write_probe` and `aad-qbittorrent-probe-*.tmp` live a moment and nothing
    keeps them; they are left to D11 with the marker.
  - **The service account of an existing system install (`autoanimedownloader`):** its home holds
    the data and, with `install-lxc.sh --qbittorrent`, qBittorrent's settings and resume data.
    Those hold absolute paths into the home, and qBittorrent runs as the unit
    `qbittorrent-nox@<account>`. Renaming the account or moving its home would break both. The
    install renames the unit and the binaries, removes the old ones, and keeps running as the
    existing account. A new install gets the account `nyaanchiver`.
- **The copyright lines keep "AutoAnimeDownloader Contributors".** The GPL requires keeping the
  original authors' copyright notices. Only the program name above them changed.
- **Going back to a version from before the rename** finds no `.autoAnimeDownloader` and starts on
  an empty one. Move the folder back by hand first (`mv ~/.nyaanchiver ~/.autoAnimeDownloader`), on
  top of what [#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md) asks for a version
  from before `state.db`.

**Don't "fix" by:**

- **Copying the old folder** "to be safe". It doubles the disk use once and leaves two folders that
  drift apart. The user chose the move.
- **Moving the folder from the CLI**, from the debug run, or from any process but the daemon.
- **Starting on an empty `.nyaanchiver`** when the move fails.
- **Reading `NYAANCHIVER_` names with `os.Getenv`** and dropping the `AAD_` fallback before a major
  release says so.
- **Renaming the qBittorrent category, the add-on id or the folder markers** in a pass for leftover
  old names.
- **Renaming an existing service account** (`usermod -l`, `-d -m`) during the upgrade.
- **Changing the copyright lines.**
