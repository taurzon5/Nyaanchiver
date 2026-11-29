# 192. An airing episode's wait is measured from when its releases were read, and "pick, then upgrade" picks like the sweep until step 7

**Location:** `internal/files/procurement.go` — `AiringPickUpgrade`, `AiringPickSweep`,
`AiringPickWait`; `internal/files/filemanager.go` — `Config.AiringPick`, `Config.AiringWaitHours`;
`internal/daemon/sweep_match.go` — `offlineSearcher`, `withAiringWait`; `internal/nyaa` —
`Row.ReadAt`, `TorrentResult.ReadAt`; `internal/files/sweeps.go` — `SweepStore.read` (stamps each
row with its sweep's time). Tests: `TestAiringWaitDropsRowsReadTooSoon`,
`TestValidateProcurementFillsTheDefaults`.

**What it looks like:**
- the default, `upgrade`, does exactly what `sweep` does;
- "wait 6 hours after airing" doesn't look at the clock: a release read by the midnight sweep 4
  hours after the episode aired is never picked from that sweep, even at 9 the next morning;
- the wait drops episode releases only; a pack of an airing anime is never held back;
- the wait applies only to the check's offline searches, not to the search queue or a hand pick.

**Why it's right:** the user decided on 2026-11-27 (the download procurement spec, step 4) that
when an airing episode is picked is a setting with three choices — wait 6 h after airing (an
episode younger than that **at the sweep** waits for the next one; the hours a setting), pick at the
sweep, pick then upgrade — with the default downloading the first release and then upgrading to an
HEVC or AV1 encode. On 2026-11-29 the user chose to ship all three with the upgrade default, and to
build the upgrade with step 7.

- **Read time, not clock time.** The wait exists so the ranking chooses from the whole first-day
  set (measured: three quarters of the releases, the HEVC/AV1 encodes among them, are out within
  6 hours). A sweep read 4 hours after airing only holds the first wave, however late it is matched
  again. A row's `ReadAt` is its sweep's time, or the check's for the RSS feed
  ([#193](193-the-right-away-download-reads-nyaas-rss-feed-on.md)), so the same rule serves both.
  An episode that misses the wait at the sweep joins the search queue a day after airing
  ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)), whose search sees everything.
- **Upgrade picks like the sweep.** Its first half is "download the first release"; the second
  half, replacing it with an HEVC/AV1 encode of the same episode, comes with step 7's upgrades. The
  setting already holds the user's choice, so nothing changes for them when the upgrade arrives.

**Don't "fix" by:**
- measuring the wait against `time.Now()`: a stored sweep would be picked from once the hours pass,
  with only its first wave;
- treating `upgrade` as unknown or mapping it to `sweep` on save: it is the user's chosen default;
- holding packs back: a pack is the whole season, not the first wave of an episode.
