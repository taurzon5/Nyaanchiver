# 196. A download over the ask-first size waits for the user's OK in To review, and its episodes wait with it

**Location:** `internal/daemon/askfirst.go` — `needsAsk`, `askFirst`, `withoutUserSkipped`;
`internal/daemon/episodes.go` — `processAnimeEpisodes` (`holdForApproval`, the two `askFirst` calls,
`withoutUserSkipped` before `chooseCoveringPacks`, no `reserve` for a pack that will ask);
`internal/daemon/debug.go` — `RunAnimeDebug` mirrors the gate (`EpisodeDebugResult.AwaitingApproval`);
`internal/daemon/review.go` — `heldRow.kind`, `syncHeld` (approval_needed), `AcceptHeld` (no alias,
origin `approved`); `internal/files/reviews.go` — `HeldKindLarge`, `Sync` (returns what it newly
held), `Skipped`; `internal/notifications` — `ApprovalNeeded`; config `ask_first`,
`ask_first_above_gb`; the web UI's `ReviewList.svelte`. Tests: `TestProcessAnimeEpisodes_AsksBeforeALargeDownload`,
`TestProcessAnimeEpisodes_SkippedLargeDownloadLetsTheNextOneIn`,
`TestProcessAnimeEpisodes_AskFirstOffDownloadsTheBigPack`,
`TestAskFirst_KeepsSmallCandidatesAndNeverAddsALargeOneBelowThem`,
`TestApprovalNeeded_TitleCountsTheDownloadsWaiting`, the Review component test.

**What it looks like:**
- a release that matched outright sits in the review store, next to the unsure names of #172;
- the episodes of a held pack download nothing, not even the smaller pack ranked right after it;
- Skip is a Reject that remembers the release, and the pass then reads remembered rejections of
  sure releases too;
- a pack that will ask reserves no disk in the pass, although it "won" the window;
- `approval_needed` goes out once, not on every pass that still holds the pack.

**Why it's right:** the procurement spec, step 5 (2026-11-27): "ask first above a size (the app waits
for an OK on the anime's page and sends a notification; default on, at 50 GB: normal season packs
start on their own, big BD packs and megapacks wait)", independent of the disk check (#198). The user
chose on 2026-11-29: it waits in To review (the store, page and badge #172 already built), the
episodes wait instead of taking a smaller release, Skip lets the next candidate in, a notification
once per torrent, GiB like every other `_gb` field.

- **The episodes wait.** Taking the next release meanwhile would download the episodes twice once
  the user says yes, and replacing a download is step 7, not built. A smaller release ranked **below**
  the big one is still never added while it waits; one ranked **above** it is taken as usual: only
  the best candidate asks.
- **Skip is the release's own rejection.** The held entry is removed and its name remembered for the
  anime, so `withoutUserSkipped` drops it before the pack window is chosen (the next pack can win)
  and `askFirst` drops it from an episode's candidates. Without the first, the skipped pack would win
  the window every pass and its episodes would only get the per-episode search.
- **No reservation for a pack that waits.** `chooseCoveringPacks` reserves the pack's bytes in the
  pass's disk budget; a pack that asks adds nothing, so reserving 80 GiB for it would refuse the
  other anime's downloads in the same pass.
- **Hand picks never ask** (decisions/160's reasoning: a click is the user choosing): the picker,
  a pasted magnet and Accept itself go through the manual add, which has no gate. Download now does
  ask: it is a click on the anime, not on a release whose size the user saw.
- **Once per torrent.** `Sync` returns what it newly held; a pack held again on the next pass is
  refreshed, not added, so `syncHeld` notifies only the first time. Download now syncs its held rows
  too, or its pack would wait with nothing to approve.
- **Not stuck.** `awaiting_approval` is a problem code the report shows but `episode_stuck` leaves out,
  like `awaiting_earlier_episode`: the user already got `approval_needed`.
- **A size of 0 doesn't ask**, the size ceilings' rule: an unreadable size is no reason to hold.

**Don't "fix" by:**
- Falling back to the smaller release while the big one waits: it downloads twice on a yes.
- Asking for hand picks or Accept: the user already chose that release.
- Letting the pass reserve disk for a pack that will ask.
- Notifying on every pass that still holds the pack.
- Folding `awaiting_approval` into `episode_stuck`.
