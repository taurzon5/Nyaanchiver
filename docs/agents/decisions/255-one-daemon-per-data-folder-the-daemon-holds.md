# 255. One daemon per data folder: the daemon holds daemon.lock, and the CLI trusts daemon.pid only while that lock is held

**Location:**
- `internal/instance/` — `Lock`, `Probe`, `LockFileName` (`daemon.lock`); `lock_unix.go` (flock),
  `lock_windows.go` (`LockFileEx`);
- `cmd/daemon/main.go` — `claimDataDir`, the first thing `main` does after the `--debug-anime`
  branch;
- `internal/cli/process.go` — `isRunningWithPID`, `stopWithPID` (the PID path, used without the
  systemd user service).

Tests: `TestSecondLockOnTheDataFolderIsRefused`, `TestProbeTellsARunningDaemonFromAStaleOne`
(`instance`), `TestSecondDaemonLeavesTheRunningOnesPIDFile` (`cmd/daemon`),
`TestStopLeavesAloneTheProcessAStalePIDFileNames`, `TestIsRunningAsksTheLockThenThePIDFile`
(`internal/cli`).

**What it looks like:** two files where one seems enough. `daemon.pid` names the daemon, and an
empty `daemon.lock` beside it is never written and never removed. The CLI opens the lock before it
believes the PID file, and a daemon refuses to start when the lock is taken, before its crash file,
its log or anything else.

**Why it's right:** found in the review of 2026-12-07.
- **A second daemon did damage before it failed.** The menu entry (`Exec=nyaanchiver-daemon`)
  clicked while the service runs started a full second daemon on the same data folder: it rewrote
  `daemon.pid`, ran the boot migrations and started the job queue, and only then found the port
  taken and exited. The PID file then named a process that was gone, while the service kept
  running.
- **A PID file outlives a crash.** Without systemd, `stop` read `daemon.pid` and sent SIGTERM, then
  SIGKILL, to whatever process had that number. After a crash the number can belong to any process.

A lock the system holds for the process answers both. flock (and `LockFileEx` on Windows) is
dropped when the process ends, however it ends, so "the lock is held" is "a daemon runs here" with
no stale state. The daemon takes it before anything else and writes `daemon.pid` right after, so
while the lock is held the PID file names its holder.

- **Not the port:** two daemons can run on one data folder with different `PORT`s, and the folder
  is what they would fight over.
- **A separate file, not a lock on `daemon.pid`:** the daemon removes `daemon.pid` on exit. Removing
  a locked file lets a daemon starting at that moment lock a file nobody else sees. And on Windows
  the lock blocks reading the locked bytes, which the CLI must do. `daemon.lock` stays, empty: one
  file, created once ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)).
- **flock, not fcntl:** an fcntl lock is dropped when the process closes any descriptor of the
  file, and `Probe` opens and closes one.
- **No lock file at all is "unknown",** and the CLI falls back to the PID file as before: a daemon
  from before this version doesn't take the lock, and right after an upgrade it may still be the
  one running.
- **A folder the system can't lock** (a network file system mounted without locks) is a warning,
  not a refusal: the daemon runs as it did before the lock existed, and the CLI, finding the lock
  file it can't lock either, reads it as unknown and goes by the PID file.
- **The probe takes the lock for an instant** when it is free. A daemon starting at that instant is
  refused as if one were running; a rerun starts it.
- **Exit status 1** for the refused daemon. Under the systemd service (`Restart=on-failure`) a
  service started while a menu-entry daemon runs retries every 10 s and takes over once that one
  ends.
- **The `--debug-anime` run takes no lock:** it runs beside a daemon on purpose and writes nothing
  to the data folder ([#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md)).

**Don't "fix" by:**
- Removing `daemon.lock` on exit: see the race above.
- Locking `daemon.pid` itself: the same race, and the Windows read.
- Checking the port instead, or after the boot work: the second daemon has already written by then.
- Trusting `daemon.pid` when the lock is free "because the process is alive": that alive process is
  the one this prevents killing.
- Making the refused start exit 0 so systemd doesn't retry: a service that lost the race would stay
  down after the other daemon ends.

**Amendment (2026-12-12):** a second daemon started from the **desktop menu entry** opens the running
daemon's web UI instead of leaving with nothing to show: the entry runs `nyaanchiver-daemon
--from-menu`, and a refused start with that flag and a display (`HasDisplay`) opens
`WebUIURL(PORT, "/")` and exits 0 (`openRunningUI` in `cmd/daemon/main.go`; the refusal is
`daemonRunningError`, `instance.ErrHeld` to `errors.Is`). A start from a script, `nyaanchiver start`
or a service has no flag and still only prints "Not starting". The address follows `PORT` as the CLI
does; a service that changed its `PORT` while the menu entry didn't is opened at the default port.
Windows has no menu entry to pass the flag: a second exe still only refuses. Pinned by
`TestOpenRunningUI` (`cmd/daemon/main_test.go`).

