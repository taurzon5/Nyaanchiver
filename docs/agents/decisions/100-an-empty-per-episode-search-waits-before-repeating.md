# 100. An empty per-episode search waits before repeating, and stops the later episodes

**Location:** `daemon/search.go` (`searchMisses`, `episodeMisses`, `nyaaSearcher.misses`);
`daemon/episodes.go` (`stuck` and the miss checks in `processAnimeEpisodes`'s download loop);
`daemon/standalone.go` (the manual download clears `misses`).

Two dead-swarm entries (Sound! Euphonium Shorts and its sequel) cost ~60 Nyaa requests per pass:
every pending episode fell into the per-episode search, and each one tried all four title variants
— every `check_interval` (10 min), forever. After the pack fixes (#96–#99) that was most of the
pass's traffic.

Two rules, both only for the per-episode fallback:

1. **Backoff per episode.** An episode whose search comes back with no candidate is not searched
   again for 1h, then 2h, 4h, 8h, 16h, capped at 24h. Finding a candidate clears it.
2. **Stop at the first miss.** Once an episode ends the pass without a torrent, the episodes after
   it skip the per-episode search in that pass. Episodes are released in order; if 3 isn't there,
   4 almost never is.

**Amended 2026-11-29 (the daily sweep):** a check no longer searches Nyaa at all
([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)): it matches the stored sweep with
`misses` nil, since nothing goes online. The online search, anime search and per-episode fallback
together, now runs only in the search queue's worker
([#191](191-the-search-queue-runs-the-online-searches-on-its.md)), and these two rules apply inside
it. The same backoff numbers now also apply **per anime**: an anime whose queued search leaves an
episode missing waits 1h, 2h … 24h before its next one (`queueMissWait`). So "the anime search
still runs every pass" below is no longer true: it runs when the queue gives the anime its turn,
and a pack or a live episode that shows up between turns is caught by the next day's sweep. A
newly aired episode the sweep doesn't bring is searched online only once it joins the queue,
`search_queue_after_hours` (24) after it aired. The per-anime backoff is **persisted** on purpose
(`Misses`/`RetryAt` in `search_queue.json`): a restart re-searching every queued anime at once would
spend the day's budget on the anime least likely to have changed. The per-episode backoff below
stays in memory, as before.

**Why this doesn't lose episodes:** the anime search (`ScrapNyaaForAnime`, one query, packs AND
loose episodes) still runs every pass (before 2026-11-29; see the amendment above). A pack or a live episode that shows up is caught there;
the skipped episodes still get whatever it found. A newly aired episode has no miss recorded and
is searched right away. A skipped episode keeps its report row with the stats of its last real
search; one that was never searched itself (skipped because an earlier one is missing) reports
`awaiting_earlier_episode` — `no_torrent_found` would claim a search that didn't happen.

**Cost accepted:** an episode that's never released (a fansub that skipped one) blocks the
per-episode search of the ones after it — they're left to the anime search. And the state is in
memory: a restart forgets it, at the price of one full round of searches.

**Don't "fix" by:** applying it to the manual download (the button would do nothing for up to a
day — `misses` is nil there) or to `RunAnimeDebug` (a diagnostic must show every episode's search —
the one deliberate gap in [#58](058-runanimedebug-mirrors-processanimeepisodes.md)'s mirror); or persisting it to disk.

**Amendment (see [#210](210-an-episode-the-stored-sweeps-lack-is-waiting-not.md)):** on a check that matches the stored sweeps, a
`no_torrent_found` episode nothing has searched Nyaa for since it aired is reported as waiting
(`awaiting_sweep` or `awaiting_search_queue`, in the report's `waiting` list), not as a problem.
`no_torrent_found` stays for an online search that found nothing, the search queue's included.
