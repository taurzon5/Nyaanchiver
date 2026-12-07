# 195. A release is ranked by uncensored, then resolution, then its source family's place, then that family's own ranking

**Location:** `internal/nyaa/nyaa_regex.go` — `reSourcePatterns` (the remux spellings);
`internal/nyaa/priorities.go` — `Priorities` (`Resolutions`, `Families`, `BD`, `Web`,
`DVDTV`, `IgnoreList`), `FamilyRanking`, `compareReleases`, `ReleaseFamily`, `familySources`,
`Priorities.UnmarshalJSON` / `applyLegacy`, `DefaultPriorities`; `internal/daemon/search.go` —
`rankResults`; `src/cmd/cli/queues.go` — `dropNullLists`; the web UI's
`lib/domain/priorityLists.ts` and `components/PriorityListsEditor.svelte`. Tests:
`TestFamily_*`, `TestPriorities_LegacyJSONBecomesTheFamilies`, `TestPriorities_PartialJSONMerges`,
`TestDefaultFamilyOrders`, `TestProcessAnimeEpisodes_QueueRankingPrefersBDPack`,
`TestProcessAnimeEpisodes_KeepsTheScrapesOrderWhateverTheStatus`, the Priorities component and smoke
tests, `priorityLists.test.ts`.

**What it looks like:**
- one ranking is three: a BD ranking, a WEB ranking and a DVD & TV ranking, each with its own
  criteria order, sources, groups, codecs and audio list, under a shared resolutions list, a shared
  family order and a shared block list;
- uncensored and resolution are not in any criteria order: they always come first, for every release;
- the family decides before health, so a BD pack with 12 seeders beats a WEB pack with 80 at the same
  resolution;
- the old one-ranking keys (`criteria_order`, `fansubs`, `sources`, `codecs`, `audio`) are still
  read from `config.json`, `queues.json` and a `priorities set` file, and written to every family;
- there is no FINISHED-only sort any more, and audio ranks BD episodes too.

**Why it's right:** the user designed it on 2026-11-27 (procurement spec, step 6: "one priority queue
for webdl and one for bd and related") and settled the details on 2026-11-29:

- **Source ranks every release**, airing episodes included. The per-kind subsets (`episodeCriteria`
  without source and audio, `finishedSeriesCriteria` with source, movies with everything) are gone:
  each family's own criteria order is the whole story, for episodes, packs and movies. Audio counts
  in BD (shows and movies) because the BD ranking has it; WEB leaves it out by default.
- **Resolution, then family.** Asked how the families compare, the user picked "resolution compares
  every release first, then the Source list picks the family, then that family's ranking decides the
  rest, health included" over "family strictly first" (a 720p BD would beat a 1080p WEB) and over an
  order they arrange themselves. Uncensored stays first, as before. Since every release compared
  inside a family already shares a resolution, the resolutions list is one shared list: a family's
  own would never decide anything.
- **The family order is the Source list now.** It orders families (`bd`, `web`, `dvd_tv`); each family
  orders its own sources. DVD, TV and HDTV are a family of their own with a ranking of their own (the
  user's choice). An untagged name is WEB-DL, as #107 set.
- **Each family has every list of its own** (criteria order, sources, groups, codecs, audio): BD
  groups and WEB groups are different groups, and a BD encode may want HEVC first while WEB keeps
  H.264 for players (#70).
- **The default BD sources put the encodes before the remux** (`bd`, `bdrip`, `bdremux`): asked when
  the golden case `kimetsu-season2-range-pack` moved to a 44.7 GiB remux, the user wanted BD encodes
  first, with every one of these lists still editable. Found the same day: the source reader took
  "BD Remux" (with a space) for plain BD, so the order couldn't tell a remux from an encode; it now
  reads `BD Remux`, `BD-Remux` and `Blu-ray Remux` as BDRemux (`reSourcePatterns`).
- **Migration keeps what the user set, in the new order.** It does reorder one thing on every
  install: the family (the old Source list) now decides before health, as the user chose, so a pick
  can move from a healthier WEB release to a BD one (the golden case below). Inside a family the
  old relative order stays. An old ranking becomes the families: its criteria order without
  uncensored and resolution, and without audio in WEB and DVD & TV, where audio never counted for an
  episode; BD keeps audio where it was (the user: "that is configurable"); its sources split into the
  families' lists, the family order taken from where each family first appears; groups, codecs and
  audio copied to every family. A partial body still merges (#161): `{"bd":{"fansubs":[…]}}`
  changes BD's alone, an old flat `{"codecs":[…]}` changes every family's.
- **One sort.** With source in every ranking, the scrape's sort (the active ranking) is already the
  pass's, so the daemon sorts again only with a queue's own ranking (`rankResults`); the FINISHED-only
  second sort of #107 had nothing left to add.

**Measured:** the golden set moved two picks. `kimetsu-season2-range-pack` now takes NAN0's BD pack
over Tsundere's healthier WEB pack: that is the model. `sao-ii-roman-sequel` had to be re-recorded
(the new order opened a pack page the recording lacked) and exposed an old matching bug and the codec
tie's instability, both in `docs/backlog/` (the user's choice).

**Don't "fix" by:**
- Putting health or source back before the family "so a healthy WEB wins": the user chose family
  before health, with health inside each family's own order where it can be moved.
- Giving each family its own resolutions list: inside a family every release already has the same
  resolution, so it would be dead config.
- Bringing back a FINISHED-only sort or keeping audio off episodes: every kind ranks the same way, and
  where audio counts is the family ranking's call.
- Dropping the old keys from `UnmarshalJSON`: `config.json`, `queues.json` and saved `priorities get`
  dumps carry them, and without the migration they would be ignored and every install would fall
  back to the defaults.
- Decoding a `priorities set` file into a whole `Priorities` before sending it: the lists it leaves
  out would go as null and wipe the saved ones. The CLI sends the file as written, minus its nulls,
  inside the families too (`dropNullLists`).

**Amendment (see [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** the anime's filters come before this ranking: a release is taken by the highest-priority filter that accepts it, and this ranking orders only the releases one filter accepted.

**Amendment (see [#233](233-the-audio-language-ranks-first-in-every-family.md)):** each family has a seventh criterion, `language`, with its own list
`languages` (`dual`, `en`, `ja`). It comes first in every family's default order, before
health. Uncensored, resolution and the family still decide before it.
