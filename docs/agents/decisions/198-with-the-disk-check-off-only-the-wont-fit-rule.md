# 198. With the disk check off only the won't-fit rule stays

**Location:** `internal/daemon/helpers.go` — `checkRootBudgetSpace` (its `DiskCheckOn` branch);
`internal/daemon/health.go` — `trackVolumeDiskLow`;
`internal/files/filemanager.go` — `Config.DiskCheck` (`*bool`), `DiskCheckOn`; the web UI's Config
page (`disk_check` switch and its warning). Tests: `TestCheckDiskSpace_CheckOffKeepsOnlyTheWontFitRule`, `TestTrackDiskLow`.

**What it looks like:** a switch called "disk check" that, turned off, still refuses some torrents;
and a `*bool` in a config where every other switch is a `bool`.

**Why it's right:** the procurement spec, step 5: two independent switches for very large
downloads, "ask first above a size" (#196) and "the disk check (the free-space guard; default on)",
both, either or neither. Asked on 2026-11-29 what off turns off, the user chose to keep "won't fit":
off drops the free-space floor (`min_free_disk_gb`, a root's `min_free_gb`, the incomplete folder's
floor) and what the queued torrents still have to write (#101), and keeps refusing a torrent bigger
than all the free space, which would stall half-way and fill the drive whatever the user wants. That
is #093's arithmetic trigger, kept for the same reason. The switch is separate from
`min_free_disk_gb = 0`, which already turns the floor alone off.

**The disk alert follows it.** With the check off, `GET /status` `disk_low` (the banner) never
turns on, since nothing is refused for the floor, and the `disk_low` notification reads as with
`min_free_disk_gb = 0` (`trackVolumeDiskLow`): it warns when a small share of the drive is left and
says downloads stop once a torrent no longer fits, still worth knowing with the guard off.

**A pointer** so a `Config` built in code (tests, a caller that sets three fields) keeps the guard
on: only a saved `false` turns it off. `DefaultConfig` writes `true`, so `config get` shows it.

**Don't "fix" by:**
- Making off turn everything off: the user chose to keep the won't-fit refusal.
- Turning it into a plain `bool`: every `Config{}` in the tests would lose the disk guard.
- Folding it into `min_free_disk_gb = 0`: that one keeps counting the queue's reservations.
