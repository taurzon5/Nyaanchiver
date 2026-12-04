# 222. The log level is a config field applied while the daemon runs, and trace ids tie one bug's lines together

**Location:** `internal/logger/settings.go` — `Configure`, `ParseLevel`, `Rotation`, `swapWriter`;
`internal/logger/trace.go` — `BeginCheck`, `traceHook`, `NewID`; `internal/files/filemanager.go` —
`applyPushed`, `ApplyLogSettings`; `internal/api/middleware.go` — `loggingMiddleware`;
`internal/daemon/verification.go` (the check's id), `internal/daemon/search.go` —
`searchNyaaWithVariants` (the search's id); `internal/diagnostics/export.go` — `ExportLogs`; `internal/diagnostics/redact.go` — `scrubFreeText`;
`cmd/cli/datadir.go` — `localDataDir`. Tests: `TestConfigure_LevelAndRotation`,
`TestConfigure_DebugRunStaysAtDebug`, `TestBeginCheck_TagsLinesUntilEnd`,
`TestLoggingMiddleware_RequestID`, `TestExportLogs_EverythingRedacted`, `TestScrubFreeText_Addresses`,
`TestLocalDataDir_Env`.

**What it looks like:**

- The logger is built at `TraceLevel` and the level that counts is zerolog's **global** level, so
  `Logger.GetLevel()` says nothing.
- `files.LoadConfigs` pushes `log_level` and the `log_*` rotation into the logger on every read,
  like the nyaa settings.
- `check_id` comes from a process-wide atomic, not from the goroutine that logs.
- A successful GET's "HTTP request" line is debug, not info.
- The CLI's `logs` and `report`, run as root, read **another user's** data folder.

**Why it's right:** the user deploys to an LXC to find bugs as they come and hands over logs to read
(2026-12-03). Production was locked at info, with no way to turn on debug short of a dev build.

- **Global level.** It is an atomic; replacing `logger.Logger` while other goroutines read it
  would be a data race. `Configure` moves only the global level, so `config set log_level debug`
  applies at the next config read (every check reads it) with no restart.
- **Rotation.** daemon.log is written through `swapWriter`, so a new rotation replaces the
  lumberjack logger safely. The defaults went from 10 MB × 5 files / 30 days to 20 MB × 10 files /
  90 days, so a debug-level week still fits.
- **A debug run is pinned.** `InitDebug` pins debug, and `Configure` leaves its level alone:
  `--debug-anime` reads `config.json` too and must not drop to info.
- **`check_id`.** Go has no goroutine-local storage, and threading a context logger through every
  call of a check is a rewrite of the daemon. Checks run one at a time (`verificationMu`), so "a
  check is running" is a single atomic. The cost, accepted: the daily sweep, the search queue and
  API requests running during a check carry its id too. Their own ids tell them apart.
- **`search_id` and `request_id`.**
  - `search_id` is a sub-logger inside `searchNyaaWithVariants`, so it is on that search's lines,
    not inside `nyaa.ScrapNyaa`, whose lines sit between its start and end lines.
  - `request_id` is sent back in `X-Request-Id`, and the web UI's report link carries it in its
    context, so a failed request is found in the log by its id.
  - Successful GET lines are debug because the web UI polls, and at info those lines pushed
    everything else out of the rotated files.
- **The export.** It keeps the request lines (the report drops them; amendment to
  [#103](103-log-redaction-is-by-key-and-a-test-forces-every.md)) and reads files only, like the
  report ([#102](102-the-bug-report-has-no-backend-consent-is-the-act.md)). The free-text logs
  (qBittorrent, Firefox, KasmVNC, the journal) have no keys to redact by, so they go through
  `scrubFreeText`: IP addresses become `<ip>` and the hostname `<host>`. The report also carries
  their newest lines, and it is meant for a public issue: qBittorrent writes the external IP and the
  address of every failed WebAPI login, and every journal line names the machine. With titles
  hidden both leave these logs out: they name anime in words no redaction can find. The journal is read only where `journalctl` allows; the system
  service's user can't, root can, so the CLI's `logs export` and `report` add it and the web UI's
  export says why it is missing.
- **The CLI's data folder.** `install.sh --system` (and so the LXC) runs the daemon as its own user,
  so root's `~/.autoAnimeDownloader` holds nothing and `autoanimedownloader logs` found no log.
  `localDataDir` takes `AAD_DATA_DIR`, else the system service's user's folder when root has no
  daemon data of its own, else the current user's.

**Don't "fix" by:**

- **Checking `logger.Logger.GetLevel()`** for the level, or setting it with `Logger.Level(...)`.
  The first says nothing; the second races with every goroutine that logs.
- **Applying `log_level` only at start.** The point is turning debug on while a bug is happening.
- **Dropping `check_id` from lines that aren't the check's.** Telling them apart needs
  goroutine-local storage Go doesn't have; their own ids do it.
- **Moving successful GET lines back to info.** They filled the rotated files.
- **Putting the side logs in an export or report with titles hidden,** or scrubbing them with
  `scrub` alone (it leaves addresses and the hostname).
- **Making the CLI's `logs` read `/root`'s folder** when the service runs as another user.
