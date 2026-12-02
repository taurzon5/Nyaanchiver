# 160. A manual episode download ignores the size and seeder limits, and only the disk guard applies

**Location:** `internal/daemon/manual_download.go` — `ManualDownloadEpisode` hands the ranked
single-episode results to `addAndPrioritize` without `filterSearchResults`; `addAndPrioritize`
reserves disk space (`diskBudget.reserve`) before the add.

**What it looks like:** the scheduled pass (`episodes.go`) and the debug run (`debug.go`) wrap the
same search in `filterSearchResults`, which drops releases over `max_episode_torrent_size_gb` and
under `min_seeders` ([#54](054-seeders-floor-unreadable-seeders-are-discarded.md)). The manual path
doesn't, so it can add a release the pass would refuse. It reads like a forgotten call.

**Why it's right:** the user decided on 2026-11-26 that a manual download is an explicit choice:
someone who clicks Download on one episode wants that episode, even when the only release is above
the size ceiling or has few seeders. The two limits exist to keep the unattended pass from picking
something the user wouldn't, and a click is the user picking. The free-space guard still applies,
because a full disk breaks everything else, not just this download. The results stay ranked, so the
best release is still tried first, and `episode_retry_limit` still caps how many are tried.

**Amendment (2026-11-26):** the single-episode picker's list (`PreviewEpisodeTorrents`) skips the two limits for the same reason: it lists what a click may choose. Unlike the whole-title picker, which still filters, because a pack list is the pass's own choice offered to confirm.

**Amendment (see [#165](165-a-torrents-files-are-chosen-with-qbittorrents-file.md)):** besides the disk guard, a manual episode download leaves out one more
candidate: a torrent the app already has with this episode's file unticked (`repicksUnticked`),
since adding it again would record the episode with no file. A pasted magnet of such a torrent
answers 409 `EPISODE_FILE_UNTICKED`; the file is ticked again from Downloads.

**Don't "fix" by:**
- Wrapping the manual search in `filterSearchResults`: a click on an episode whose only releases are
  big or poorly seeded would answer "no torrents found" while Nyaa has them.
- Removing the disk guard from `addAndPrioritize` "for consistency": it is the one limit that
  protects the rest of the library.

**Amendment (see [#196](196-a-download-over-the-ask-first-size-waits-for-the.md),
[#197](197-the-pack-ceiling-is-a-queues-own-when-it-has-one.md)):** a hand pick never asks first, and
the whole-title picker now lists the packs only the pack ceiling refuses, after the others, for
"download anyway".

**Amendment (see [#198](198-with-the-disk-check-off-only-the-wont-fit-rule.md)):** with `disk_check` off, the disk guard a manual download keeps shrinks to "bigger than all the free space"; the user turned the rest off.

**Amendment (see [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** a hand pick ignores the filters too; the pickers list every candidate, grouped by the filter that takes it, the refused ones last and selectable.

**Amendment (see [#208](208-find-again-keeps-the-old-release-until-the-new-one.md)):** Find again is not a click on a release: it asks the app to choose,
so it keeps the check's size and seeder limits.
