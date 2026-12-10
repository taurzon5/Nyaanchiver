# 282. The update channel follows the running version unless set, the pre-release channel reads the release list, and auto-update asks for a release once

**Location:** `internal/updates/updates.go` — `EffectiveChannel`, `fetchLatest` (`releasesPath`),
`Newer` (`rcNumber`), `Recheck`, `CheckSettings`; `internal/updates/install.go` — `AutoRequest`;
`internal/files/filemanager.go` — `UpdateChannel`, `AutoUpdate`; `internal/api/endpoint_config.go`
— `keepUpdateSettings`, `recheckUpdatesIfChanged`; `cmd/daemon/main.go` — the `onNewer` passed to
`updates.Start`. Tests: `TestEffectiveChannel`, `TestFetchLatestFollowsTheChannel`,
`TestStart_ChannelAndRecheck`, `TestNewer` (the rc cases),
`TestAutoRequestWaitsForTheCheckAndSkipsAFailedTag`.

**Amends [#221](221-a-tag-with-a-hyphen-is-a-github-pre-release-that.md):** there, the update check
only read `releases/latest`, and "someone on an rc is not told about a later rc".

**What it looks like:** `update_channel` empty is not "stable": on `0.2.2-rc.1` it means
pre-release. The pre-release channel reads the release list, which #221 says never to do for the
check. Its pick is the highest version in the list, not its first entry. `Newer` now orders rcs
(`rc.2` after `rc.1`), which #221's version didn't need. And auto-update, once on, doesn't retry a
release whose install failed, and waits while a check runs instead of updating at once.

**Why it's right:** the user asked on 2026-12-09 for the built-in updater
([#280](280-the-daemon-never-replaces-its-own-binary-it-writes.md)) to work on their LXC, which runs
release candidates (`v0.2.2-rc.N`). With `releases/latest` alone, an install on an rc is never
offered the next rc, so the updater would be useless exactly where it is used.

- **Automatic follows the running version.** Someone who installed an rc (with `--version` or
  `--pre-release`) wants the next rc; someone on a stable release must never be offered one. The
  version they run already says which, so the default needs no setting, and stable users are kept
  as #221 keeps them. `stable` and `pre-release` override it.
- **The list, highest version first.** GitHub sorts releases by creation date, which a re-published
  or back-ported release breaks; a draft or an unparsable tag never counts. A stable release in the
  list is taken when it is the highest: `0.2.2` after `0.2.2-rc.3`. `install.sh --pre-release`
  still takes the list's first zip for the machine (#221): it installs, it doesn't compare.
- **Downgrades are never offered.** On stable, an install on `0.2.2-rc.1` sees `0.2.1` from
  `releases/latest`, which `Newer` rates older: nothing until `0.2.2` ships.
- **A changed channel checks at once** (`Recheck`), from the full save, `PUT /config/updates` and
  `check_for_updates` turned back on, so the badge doesn't show a release of the old channel for a
  day.
- **A saved setting survives an older tab.** A `PUT /config` body without `update_channel` or
  `auto_update` keeps them, as for the books settings.
- **Auto-update asks once, between checks.** It requests the newest release on the channel when the
  check finds it (`onNewer`), never while anything holds the check lock: a check, a queued search
  (the found files' too), a book search or a download action (`daemon.CheckLockBusy`, beside the
  "checking" status). The restart would cut one short. The window between that look and the
  restart (the runner downloads first) is accepted: holding the lock until the daemon stops would
  leave it held for good if the install failed before stopping it. Only where the updater is installed, never an older version, and not again for a tag
  whose last install failed: a failure that repeats every day would restart the app every day.
  The user retries by hand. Off by default: an update restarts the app.

**Don't "fix" by:**
- waiting only for the "checking" status: queued searches, book searches and download actions hold
  the check lock without it, and they write the records too;
- Making the empty channel mean stable: an install on an rc would never hear of the next rc.
- Pointing the stable channel at the list too: #221's reason stands, every stable user would be
  offered release candidates.
- Taking the list's first entry: a draft or an out-of-order release would be offered.
- Letting auto-update retry a failed tag on each check, or request during a check.
