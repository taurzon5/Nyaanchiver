# 192. An airing episode's wait is measured from when its releases were read, and "pick, then upgrade" picks like the sweep until step 7

**Location:** `internal/files/procurement.go` — `AiringPickUpgrade`, `AiringPickSweep`,
`AiringPickWait`; `internal/files/filemanager.go` — `Config.AiringPick`, `Config.AiringWaitHours`;
`internal/daemon/sweep_match.go` — `waitsForTheFullSet`, `checkRows.waitRows`, `offlineFor` (the
latest read of the rows), `pool`, `withAiringWait`; `internal/files/sweeps.go` — `SweepStore.Recent`
and `All` (the newest sweep's read time, also when it read no new upload). Tests:
`TestAiringWaitHoldsTheEpisodeUntilALateEnoughRead`,
`TestAiringWaitPicksTheFirstWaveFromAnEarlierSweep`, `TestValidateProcurementFillsTheDefaults`.

**What it looks like:**
- the default, `upgrade`, does exactly what `sweep` does;
- "wait 6 hours after airing" doesn't look at the clock: an episode that aired at 20:00 is not picked
  from the midnight sweep, even at 9 the next morning, because that sweep read Nyaa 4 hours after it
  aired;
- once a read comes late enough (the next sweep, or the RSS feed with right-away on), the episode is
  judged against **all** its releases, the first wave that the too-early sweep stored included;
- for an airing anime with `wait`, a check matches the sweeps of the last two days plus the wait,
  not only the last day's;
- a sweep that read no new upload still moves the read time;
- the wait holds back episode releases only; a pack of an airing anime is never held back;
- the wait applies only to the check's offline searches, not to the search queue, a hand pick, or
  Get now ([#209](209-get-now-takes-a-waiting-episode-the-way-the-check.md)): the user clicked to have the episode now.

**Why it's right:** the user decided on 2026-11-27 (the download procurement spec, step 4) that
when an airing episode is picked is a setting with three choices — wait 6 h after airing (an
episode younger than that **at the sweep** waits for the next one; the hours a setting), pick at the
sweep, pick then upgrade — with the default downloading the first release and then upgrading to an
HEVC or AV1 encode. On 2026-11-29 the user chose to ship all three with the upgrade default, and to
build the upgrade with step 7; and, after a review, that at the first read at least the wait after
airing the episode is judged against every release out by then, the earlier sweeps' included.

- **Read time, not clock time.** The wait exists so the ranking chooses from the whole first-day
  set (measured: three quarters of the releases, the HEVC/AV1 encodes among them, are out within
  6 hours). A sweep read 4 hours after airing only holds the first wave, however late it is matched
  again. So an episode waits while the latest read behind the rows it is matched against (the
  newest sweep's read time, or the check's when the RSS feed is in,
  [#193](193-the-right-away-download-reads-nyaas-rss-feed-on.md)) came less than the wait after it
  aired.
- **Then everything counts.** The first wave a too-early sweep stored is part of the full set; a
  later sweep never reads it again (it reads only newer uploads). So once a late-enough read
  exists, every stored release of the episode counts, whichever sweep read it.
- **Two days plus the wait.** One sweep a day: the first read at least the wait after airing comes
  less than a day after airing plus the wait, and a check matches a day of sweeps. Sweeps read since
  `2 days + wait` ago therefore hold every upload since an episode that is due now aired. Only the
  `wait` anime pay for the longer window.
- **Upgrade picks like the sweep.** Its first half is "download the first release"; the second
  half, replacing it with an HEVC/AV1 encode of the same episode, comes with step 7's upgrades. The
  setting already holds the user's choice, so nothing changes for them when the upgrade arrives.

**Don't "fix" by:**
- measuring the wait against `time.Now()`: a stored sweep would be picked from once the hours pass,
  with only its first wave;
- judging each release by the time its own sweep read it: the first wave would be left out for
  good, and the episode would only come through the search queue a day later;
- matching the `wait` anime against the last day's sweeps only: the first wave falls out of that
  window before the late-enough read;
- treating `upgrade` as unknown or mapping it to `sweep` on save: it is the user's chosen default;
- holding packs back: a pack is the whole season, not the first wave of an episode.
