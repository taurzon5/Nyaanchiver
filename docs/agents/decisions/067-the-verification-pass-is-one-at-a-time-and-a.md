# 67. The verification pass is one at a time, and a concurrent one is dropped — not queued

`AnimeVerification` takes `verificationMu.TryLock()` and **returns immediately** if another pass is running.

The pass reads `episodes.json` **once** at the start (phase 1) and only writes at the end (phase 3, sequential). Two simultaneous passes — the loop's and `POST /check`'s, two `/check`s, or a `/check` right after an `UpdateInterval` — see the same stale list: the second sees nothing of what the first just downloaded and downloads everything **again**. That is how an anime already covered by a pack (`01 ~ 11`, episodes 6..11 recorded) gained loose torrents of episodes 10 and 11, and the second pass's write overwrote the pack records with the loose hashes — two torrents of the same episodes on disk and the screen showing the pack and the loose ones side by side.

Dropping, not queueing, is deliberate: the dropped pass would read exactly the state the in-flight pass is correcting, and the next loop tick covers what is left. Queueing would only postpone the same stale read.

**Amended 2026-11-29:** the search queue's worker
([#191](191-the-search-queue-runs-the-online-searches-on-its.md)) takes the same mutex and **waits**
for it (`TryLock` every 5 s) before each queued search. That is no queue of passes: a queued search
reads `episodes.json` inside the lock and writes only its own new records, so the stale read above
doesn't apply. The other way round still drops: a check triggered while a queued search holds the
lock (the loop's tick, `KickCheck` after a sweep, the check an add starts for its local look) is
refused like any concurrent pass, but not lost: the refusal is remembered
(`checkRefusedDuringSearch`, set only while `queueSearchHolding` is on, which the search turns on
once it holds the lock) and the search kicks the loop for a check as it lets go (`KickCheck`). A
check refused while the search only waits behind a running check, or refused by another check, is
dropped as before: a check is never queued behind another check. One refused in the instant the
search lets go may still wait for the next tick.

**Don't "fix" by:**
- Reloading `episodes.json` in the middle of the pass "to see what the other saved" — the window stays open between the read and the write, and the two writes still fight.
- Swapping for `Lock()` (queue) — becomes a queue of redundant passes that run with stale state, each holding the next.
- Taking `TryLock` out because "`POST /check` already runs in a goroutine" — the goroutine is what creates the concurrency, not what solves it.
