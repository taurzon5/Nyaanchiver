# 274. Start and Stop decide on whether the loop is started, never on the status

**Location:** `internal/api/endpoint_daemon_start.go` — `handleDaemonStart`;
`internal/api/endpoint_daemon_stop.go` — `handleDaemonStop`; both read `loopStarted`
(`internal/api/endpoint_check.go`). Tests: `TestManualCheck_StartDuringTheCheckStartsTheStoppedLoop`,
`TestManualCheck_StopDuringTheCheckWithTheLoopStoppedSaysSo`,
`TestManualCheck_StopDuringTheCheckLeavesTheDaemonStartable`, `TestHandleDaemonStart`,
`TestHandleDaemonStop`.

**What it looks like:** the Status screen reads "checking" and offers Stop; pressing it answers
400 `ALREADY_STOPPED` and the web UI shows an error toast. Start, during the same kind of check,
starts the loop instead of answering "already running". Both handlers decide on the loop, not on
the status the screen shows. Stop reads the status only to word its answer: with a check running,
it says the check finishes on its own. The outcome, 400 `ALREADY_STOPPED`, is the loop's alone.

**Why it's right:** the status mixes two facts: whether the verification loop is started, and
whether a check is running. A manual check (`POST /check`, `startCheck`) runs with or without the
loop and reads "checking" either way; Start and Stop act on the loop alone. Deciding on the status,
Start answered "already running" during a manual check with the loop stopped, and nothing ran the
checks after it until a restart (fixed 2026-12-07). Stop answered 200 "Daemon stopped" while it
stopped nothing: there was no loop, and the check ran to its end (fixed 2026-12-09). Stop now
answers that the loop is already stopped and that the running check finishes on its own. Stop
never cancels a manual check: `startCheck` runs it on its own context, and its end writes the status
from the loop as it is then (`idleStatus`).

The answer keeps the code both callers already treat as "nothing to stop", 400 `ALREADY_STOPPED`.
The web UI shows its message as the action's error toast, as it does for every action error, and
`loop stop` in the CLI prints it and exits 1. A 200 would reach neither: the web UI shows nothing
after a Stop that worked, and the CLI prints its own fixed "Loop stopped successfully".

**Don't "fix" by:**
- deciding on the status again "because that is what the screen shows": Start then refuses with no
  loop running, and Stop reports a stop that did not happen;
- answering 200 for Stop during such a check: neither caller shows the server's success message,
  so the user reads that something stopped;
- giving this case its own error code: a script reading `loop stop --json` for `ALREADY_STOPPED`
  would miss it, though the loop is just as stopped.
