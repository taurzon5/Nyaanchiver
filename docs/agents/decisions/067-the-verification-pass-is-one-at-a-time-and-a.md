# 67. The verification pass is one at a time; a concurrent one is refused, and one more check runs after the current one

`AnimeVerification` takes `verificationMu.TryLock()` and **returns immediately** if another pass is running.

The pass reads `episodes.json` **once** at the start (phase 1) and only writes at the end (phase 3, sequential). Two simultaneous passes — the loop's and `POST /check`'s, two `/check`s, or a `/check` right after an `UpdateInterval` — see the same stale list: the second sees nothing of what the first just downloaded and downloads everything **again**. That is how an anime already covered by a pack (`01 ~ 11`, episodes 6..11 recorded) gained loose torrents of episodes 10 and 11, and the second pass's write overwrote the pack records with the loose hashes — two torrents of the same episodes on disk and the screen showing the pack and the loose ones side by side.

Dropping, not queueing, is deliberate: the dropped pass would read exactly the state the in-flight pass is correcting, and the next loop tick covers what is left. Queueing would only postpone the same stale read.

**Amended 2026-11-29:** the search queue's worker
([#191](191-the-search-queue-runs-the-online-searches-on-its.md)) takes the same mutex and **waits**
for it (`TryLock` every second; every 5 s until 2026-12-07) before each queued search. That is no queue of passes: a queued search
reads `episodes.json` inside the lock and writes only its own new records, so the stale read above
doesn't apply. The other way round still drops: a check triggered while a queued search holds the
lock (the loop's tick, `KickCheck` after a sweep, the check an add starts for its local look) is
refused like any concurrent pass, but not lost: the refusal is remembered
(`checkRefusedDuringSearch`, set only while `queueSearchHolding` is on, which the search turns on
once it holds the lock) and the search kicks the loop for a check as it lets go (`KickCheck`). A
check refused while the search only waits behind a running check, or refused by another check, is
dropped as before: a check is never queued behind another check. *(Superseded on 2026-12-01, below:
such a check now gets one kicked check when the running check lets go.)* One refused in the instant the
search lets go may still wait for the next tick.

**Amended 2026-12-01:** a check refused by **another check** is no longer dropped outright either:
the refusal is remembered (`checkRefusedDuringCheck`) and the running check kicks the loop for
**one** more check when it lets go (`releaseVerification`), however many were refused. In the test
app on 2026-12-01 two anime were added a second apart: the second add's check was refused while the
first ran, and that first pass had read the list before the second anime existed, so its local look
in the stored sweeps ([#194](194-an-anime-the-app-hasnt-seen-gets-a-local-look.md)) waited a whole
`check_interval`. The extra check starts after the first one's write, so it reads fresh state: the
stale read above can't happen, and passes still never overlap. The flag is cleared when a check
takes the lock (the refusals before it are covered by it). With the loop stopped, `KickCheck` has
nothing to reach and the refusal is lost, as before. One refused in the instant the running check
lets go (after it swapped the flag off) may still wait for the next tick, as for the search.

**Don't "fix" by:**
- Reloading `episodes.json` in the middle of the pass "to see what the other saved" — the window stays open between the read and the write, and the two writes still fight.
- Swapping for `Lock()` (queue) — becomes a queue of redundant passes that run with stale state, each holding the next. The one kicked check after a refusal is not that: it is one, and it starts after the running pass has written.
- Taking `TryLock` out because "`POST /check` already runs in a goroutine" — the goroutine is what creates the concurrency, not what solves it.

**Amendment (see [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)):** the search queue's worker also takes `verificationMu` (`holdCheckLock`, the
same holder as a queued search) for each adoption of found files on disk, only while it writes the
records, the placement and the add; a check refused meanwhile is kicked when it lets go.

**Amendment (see [#230](230-the-book-check-runs-right-after-each-anime-check.md)):** the book check
holds the same lock. It runs right after each anime check and takes the lock with `TryLock`; busy,
it skips that round. It lets go through `releaseVerification`, so a check refused meanwhile still
runs.

**Amendment (see [#232](232-a-book-titles-missing-volumes-are-picked-by-the.md)):** two more holders take the lock through `holdCheckLock`, waiting as
the search queue's worker does: the books worker (`runBookSearchWorker`) and a title's search now
(`POST /books/{id}/get-now`, which waits on the request's context). The lock still has one holder at
a time. The refusal flags are set and cleared around the unlock. If a second holder takes the lock in
the instant between the first's unlock and its flag reset, a check refused then is not kicked at
once: it runs at the loop's next check. That is accepted rather than more locking.

**Amendment (2026-12-07, see [#243](243-a-users-download-action-waits-for-a-running-check.md)):** the user's download actions are holders too
(Download, Redownload, Replace, the batch redownload, Find again, Get now, Download now, and
since the same day the review accept and a standalone added with a magnet), each
waiting on its request's context; the poll went from 5 s to a second so a click waits little past
the check's end.
