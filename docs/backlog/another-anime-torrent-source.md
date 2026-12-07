# Find another anime torrent source besides Nyaa

Found on 2026-12-07 while cleaning up this project's subchats: the user said the TokyoTosho fallback
"may not be usable" and asked to look for other sources. Not started. Delete this file when it is
fixed or dropped.

## Where it stands

Nyaa is the only source. What was measured before, and why each was left out, is in
[sources.md](../agents/sources.md) ("Other sources evaluated", "AnimeTosho"):
- **TokyoTosho:** its RSS gives no seeders, and in a 65-title measurement of old and niche anime
  it brought no live torrent the app could use. Its work sits unmerged on
  `claude/tokyotosho-fallback-772167` (5 commits), on hold. If it is ever reopened, its chat's
  build plan was: a fallback only when Nyaa finds nothing, the swarm scraped for at least
  `min_seeders` (and at least 1, an unknown swarm never used), one request per anime cached 24 h,
  15 s between requests, and a `tokyotosho_fallback` setting, on by default.
- **AnimeTosho:** a complement, not a replacement: no seeder sort, seeders cached for weeks, no
  file list for old packs.
- **AniDex:** behind a DDoS-Guard JavaScript challenge.
- **Fansub RSS** (SubsPlease, Erai-raws): the current season only.
- **Usenet and debrid:** another download path and a paid service.

## Candidates not measured yet

None of these was checked; each needs the same measurement as TokyoTosho's before any code:
- **Torznab, through Prowlarr or Jackett:** one standard API (search, seeders, size, categories)
  over whatever indexers the user runs, private trackers included. The app would take a Torznab
  URL and key instead of knowing each site. Likely the widest reach for the least code, at the cost
  of the user running Prowlarr or Jackett.
- **SeaDex (releases.moe):** a curated "best release" per anime, keyed by AniList id, pointing at
  Nyaa or private trackers. Not a source of torrents by itself, but it could name the right release
  for old titles, where Nyaa search ranks badly.
- **Chinese indexers** (dmhy, Mikan, bangumi.moe, acg.rip): large catalogs with RSS, many raws and
  Chinese-subtitled releases. Check what they hold for English-translated releases, whether they
  give seeders, and how their names parse.
- **Private trackers** (AnimeBytes and similar): the best catalogs, but an account, ratio rules and
  invite-only access. Only through Torznab or with the user's own credentials.

## What to measure

- The same 65 old and niche titles TokyoTosho was measured on (`internal/tokyotosho/live_measure_test.go`
  on that branch), plus a few airing ones: how many get a live, matching torrent Nyaa doesn't have.
- Whether the source gives seeders, size and a magnet or infohash, and its rate limits.
- How a second source fits the search queue and the ranking (decisions/233 and the family
  criteria), and the CLI parity rule for any new setting.
