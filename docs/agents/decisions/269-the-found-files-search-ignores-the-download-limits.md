# 269. The found files' search ignores the download limits, and adopting a pack over the ceiling needs no OK

**Location:** `internal/daemon/found.go` — `searchFoundAnime` (`queueFallbackFor(…, nil).anyRow()`,
and `noIgnoreList` since [#288](288-the-found-files-online-search-skips-the-release.md));
`internal/daemon/search.go` — `categoryFallback.anyRow`.
Tests: `TestSearchFoundAnime_PacksOverTheCeilingAreCandidates`,
`TestSearchFoundAnime_ReleasesOnTheIgnoreListAreCandidates`.

**What it looks like:**
- a pack far over `max_batch_torrent_size_gb` (its queue's, [#197](197-the-pack-ceiling-is-a-queues-own-when-it-has-one.md)),
  a dead one (0 seeders) or one the anime's filters refuse
  ([#200](200-a-release-is-taken-by-the-highest-priority-filter.md)) ends the found files' category
  walk like any release, where every other search of the anime passes it over;
- a matched pack of 600 GiB is adopted and added to qBittorrent with no `ask_first` question
  ([#196](196-a-download-over-the-ask-first-size-waits-for-the.md)).

**Why it's right:** the user asked on 2026-12-07 to let the found files match packs over the
ceiling: the ceiling stops large downloads, and matching files already on disk downloads nothing.

- **What dropped them.** The scraper keeps a pack over the ceiling, flagged `AboveCeiling`. What
  lost it was the category walk ([#180](180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)):
  a category counts as "found something" only with a release the pass could take (`fallbackFor`'s
  `keeps`: seeders floor, the ceiling of its kind, the filters). A category whose only releases
  were over the ceiling, dead or filtered out was passed over, and the next category's fitting pack
  came back instead (measured: English with a 150 GiB pack and raw with a 20 GiB one gave the raw
  one alone). With English alone the big pack did come back, as `first`.
- **Every release counts, like a hand pick.** The search walks with `anyRow`
  ([#160](160-a-manual-episode-download-ignores-the-size-and.md)'s walk) and no filters: the user's
  file may come from any release of the anime, the dead and the huge ones above all (an old
  download nobody seeds). The category order itself stays: a later category is read only when
  the earlier ones hold nothing. The scope still flags the packs over the ceiling, so they don't
  count toward the pagination floor and the search reads on past them. The trade-off accepted:
  without the filters, the rows they refuse now count toward the floor, so for an anime with
  filters the descent can stop a page sooner than the pass's search does (the floor is 3 sure
  rows; `counts` drives both the floor and the walk, and splitting it for this one search wasn't
  worth a field).
- **What the ceiling guards on the way, checked.** Adopting adds the torrent to qBittorrent, but
  nothing of it downloads: the torrent is added stopped, `planFiles` skips every file that isn't
  on disk and they are set to priority 0 before it starts
  ([#165](165-a-torrents-files-are-chosen-with-qbittorrents-file.md)), and the placement is
  `Completed` from the start, so a missing file stops the torrent instead of fetching it
  ([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)). What qBittorrent can still fetch is
  bounded by the user's files, never by the pack: a piece that straddles a found file and a
  skipped one, and a piece of a found file the full recheck fails. Once placed, the disk budget
  reads qBittorrent's `size`, the wanted files' bytes. So `ask_first` and the disk checks, which
  exist for a download's size, have nothing to ask about, and adopting needs no OK. A huge pack's
  `.torrent` file is still read under `FetchTorrentMetafile`'s 16 MiB bound.

**Don't "fix" by:**
- walking the found files' search with the pass's `keeps` or the anime's filters again: a category
  of huge, dead or filtered packs hides its packs from the match;
- dropping the `AboveCeiling` rows from the found candidates "since the pass never takes them";
- holding a matched big pack for an `ask_first` OK: nothing downloads, and the files wait for an
  answer to a question that isn't there.

**Amendment (2026-12-09, see [#278](278-the-found-files-online-search-keeps-the-singles-of.md)):**
the search also keeps the singles of the files' own episodes. What counts, for the floor and the
walk alike, is now the packs among its rows (`packsOnly`, `countsRow`), so the walk and the descent
read what they read before, and the singles of each category walked come along.

**Amendment (2026-12-09, see [#279](279-the-found-files-category-walk-goes-on-while-a.md)):** "a
later category is read only when the earlier ones hold nothing" is now "or when their torrents
match none of the files": the next category is searched in a later slot once they are all read.

**Amendment (2026-12-09, see [#288](288-the-found-files-online-search-skips-the-release.md)):**
the release ignore list is one of the limits the search ignores: its scope keeps the releases the
list drops (`[Raw]`, `[Dub]` by default), so a file downloaded from one can match. Only this search;
the check, the pickers and the debug run keep the list.
