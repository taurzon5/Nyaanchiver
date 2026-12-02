# Download procurement: how the app finds and gets releases, decided step by step

**Date:** 2026-11-27
**Status:** all nine steps decided with the user on 2026-11-27. Built: qBittorrent only (step 8),
Nyaa's categories (step 1), matching with the review list (step 3), and the daily sweep, the search
queue and the airing setting (step 2 with step 4's airing rule, decisions/190–194), the rankings
(step 6, decisions/195) and step 5's very large downloads (decisions/196–198); step 5's lists and
filters (decisions/199–201); the rest not started
**Origin:** "i want to begin designing the app from how to procure the downloads, i want to give
my input at each step so as to choose the optimal option and give me a chance to change how it is
designed"
**Related:** [sources survey](../../agents/sources.md),
[release-filters](2026-11-23-release-filters-design.md) (its daily sweep and search queue are
step 2's starting point), [megapack](2026-11-23-megapack-downloads-design.md) (steps 4 and 8).

The steps, in order: 1 sources, 2 when to look, 3 matching, 4 kinds of release (episodes, season
packs, megapacks), 5 hard filters, 6 ranking, 7 choosing, replacing and upgrades, 8 downloading
(client, which files), 9 where files go (library, Shoko). Each step records what exists today, the
options weighed and the user's choice. A step is built only once it is decided.

## Step 1. Sources — decided 2026-11-27

**Today:** one source, Nyaa, read as HTML (`internal/nyaa`): the English-translated section
(`c=1_2`), every uploader (`f=0`), sorted by seeders with pages (`s=seeders&o=desc&p=N`), and a
torrent's page for a pack's file list, cached for good. Nyaa is the only source measured that sorts
by live seeders ([sources.md](../../agents/sources.md)).

**Weighed:** Nyaa only; Nyaa with a fallback; Nyaa with the release groups' own feeds (SubsPlease,
Erai-raws: airing shows only); a paid second path (Debrid, Usenet).

**Decided:**

- **Nyaa stays the main source, with a fallback.** When Nyaa has no live copy of an episode (old
  or niche anime), the app also tries **TokyoTosho**, which lists torrents from other trackers
  (acg.rip, bangumi.moe and others: different swarms). Its feed carries no seeder counts, so the app
  connects to each candidate's swarm to see whether it is alive before using it.
- **Nyaa's sections become settings**, all four: English-translated (the default, today's), raw
  releases, other languages, and trusted uploaders only. They must not overwhelm: the default stays
  as today and the rest sit out of the way, and **a guide explains each one** (what it brings, what
  it costs: raws need subtitles from elsewhere, other languages need the language read for the
  ranking, trusted-only drops good groups Nyaa never marked).
- **Where they are set:** global defaults, and a queue can switch to **custom** sections of its
  own (a "Raws" queue, say). A queue that doesn't switch follows the global defaults.
- **Every anime category is an option** (2026-11-27, the user: "add all the options for anime and
  the related"): Nyaa's anime section has four — Anime Music Video (`1_1`), English-translated
  (`1_2`, the default), Non-English-translated (`1_3`) and Raw (`1_4`) — plus the trusted-only
  filter. All of them are offered, with the same guide and the same global-then-per-queue setting.
- **Settled while building** (same day, the user's answers): several categories combine as a
  **fallback in a fixed order**, English → Non-English → Raw, a later one searched only when the
  earlier ones found nothing; **Anime Music Video is left out** of the anime search, since it holds
  OP/EDs, which get a section of their own (below); the release parser reads every subtitle
  language, but choosing by language waits for the filters (step 5). Built as `nyaa_sections`
  ([decisions/180](../../agents/decisions/180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)).
- **Separate sections for what isn't anime** (same day): **books** (Nyaa's Literature, `3_x`:
  manga, light novels), **pictures** (`5_x`), **OST** (Audio, `2_x`), **live action** (`4_x`) and
  **OP/EDs** (Nyaa's Anime Music Video, `1_1`, which also holds trailers and mis-filed episodes)
  each get a section of the app of their own, not a setting of the anime search. Each needs its
  own design pass after this one (the manga and novel note in `docs/backlog/` is the first of them).
  **Live action comes from Nyaa too**, not from Sonarr or Radarr (asked the same day; the user:
  "i want live action sourced from nyaa, we'll build it later"):
  [live-action-from-nyaa.md](../../backlog/live-action-from-nyaa.md).

## Step 2. When to look — decided 2026-11-27, built 2026-11-29

> **Built:** the daily sweep, the search queue with its own worker, the airing setting of step 4
> and the right-away download (decisions/190–194, decision 100 amended). Not built: the HEVC/AV1
> upgrade half of the airing default, which comes with step 7.

**Today:** every check (`check_interval`, 10 minutes) searches Nyaa once per anime with an aired
episode not downloaded yet, up to `max_search_pages` pages, plus a per-episode search that backs
off after a miss (1 h doubling to 24 h, decisions/100). An episode that never shows up keeps its
anime searched 144 times a day.

**Weighed:** a feed of new uploads read on every check plus a search queue (new episodes within a
check interval); the daily sweep plus a search queue (chosen on 2026-11-23 in the release-filters
spec, not built); today's per-anime search on every check; searching an airing anime often in the
hours after it airs.

**Decided:** **the daily sweep and the search queue**, as the release-filters spec §2 lays them
out — the user confirmed the 2026-11-23 choice. Once a day the app reads the previous day's
uploads (2–3 requests), matches them against the tracked anime and opens a page only when needed;
the per-anime search moves into a queue with a budget per period and time windows, for what a day
of uploads cannot hold (an anime just added, backlog, an episode the sweep hasn't brought, upgrade
searches). A new episode is found up to about a day after it airs; the sweep's frequency stays one
setting.

**Its numbers, decided the same day:**

- **The sweep runs at midnight**, local time; the hour is a setting.
- **An episode the sweep hasn't brought joins the search queue 1 day after it aired**, a setting
  (the 2026-11-23 proposal said 2).
- **The search queue runs 200 searches a day, spread evenly** (about one every 7 minutes) by
  default; the budget, its period (day, week, month, year) and time windows are settings.
- **Catching up after downtime:** at start the sweep reads back **to the last day it read** (the
  day the app was last online), so no day of uploads is skipped; it goes back **at most 30 days**,
  a setting, and anything older goes to the search queue.

**Build details, decided 2026-11-29** (before building the sweep):

- **Measured:** Nyaa's plain category listing (no query) does **not** stop at 1000 rows the way
  searches do: `c=1_2` page 100 answered with uploads from 39 days back. English-translated runs
  about 2.5 pages (75 rows each) a day, so a 30-day catch-up is about 75 requests, about 4 minutes
  at 3 s apart. Catch-up reads the listing; it does not need the search queue.
- **One search in the budget is one anime's whole online search** (every title variant, category
  and page it takes), not one Nyaa request.
- **The search queue has its own worker**, one search every period/budget (about 7 minutes at the
  defaults), not spent inside the regular check. It must not overlap a check.
- **Sweeps are kept on disk, a month by default** (the retention a setting). The last sweep is
  matched again on every check, without going online, so a retry or a loosened filter finds the
  day's uploads at once. The stored sweeps also serve catch-up and an anime just added (a local look
  before its search waits in the queue).
- **Right-away download for airing anime**, a separate option: the app reads Nyaa's RSS feed
  (`?page=rss`, the 75 newest uploads of a category, about 9 hours of English-translated) on every
  check and takes a matching airing episode at once instead of waiting a day for the sweep. Global
  setting with a per-queue override, like the other procurement settings; **off by default** (the
  1-day wait stays the default). The HEVC/AV1 replacement of that first release is built **later,
  with the upgrades of step 7**, not with the sweep.
- **Measured the same day:** a day of uploads is about 95 rows in Non-English-translated (`1_3`,
  1.3 pages) and about 30 in Raw (`1_4`, under half a page), so a day across the three anime
  categories is about 5 requests. The English RSS feed's 75 items spanned 6.3 hours.
- **An anime the queue searched and still misses an episode** waits before its next search with
  decisions/100's backoff, now per anime: 1 h, doubling to 24 h, reset when something is found.
- **The airing setting ships with all three choices**, "pick, then upgrade" the default. Until
  step 7 builds the upgrade it picks like "at the sweep".
- **An anime added in the app follows the queue too** (a local look in the stored sweeps, then its
  turn), unless the user clicks **Download now**, which searches at once as today.

## Step 3. Matching — decided 2026-11-27

**Today:** a release is tied to an anime by its name alone (`nyaa/nyaa_match.go`): its title words
against AniList's romaji and English titles and the synonyms (minus the manga/novel source titles),
with a Jaccard bar that is stricter for short titles and a check that every query word is present.
Season and episode are read from the name, absolute numbers are placed on the AniList sequel chain
(decisions/077, decisions/116), a pack's range comes from its file list. AniList's native title
(Japanese script) is fetched but only the dashboard search uses it. A close but unsure name is
dropped without a trace.

**Weighed:** names only; names plus aliases (typed on the anime page, learned from hand picks);
names plus AnimeTosho's AniDB tags as a second opinion; both.

**Decided:**

- **The titles matched are the English, the Japanese (native) and the romaji title.** The native
  title is new: it matters most for raw releases (step 1), whose names often carry it.
- **An unsure match is held for review**, never downloaded on its own: it is listed on the anime's
  page and in a "To review" list with Accept and Reject. Accepting downloads it and keeps its name
  as an alias of that anime, so the next one matches outright.
- **AniList's synonyms stay** in the matching (short names like "Danmachi"), as today.
- **Typed aliases are an option, off by default.** Turned on, the anime's page (and a CLI command)
  takes extra names to match; off, aliases come only from accepted reviews.

**Decided while building it (2026-11-27), and built on `claude/matching-review-95403b`:**

- **The unsure band is "one word off"**: every title word in the name and Jaccard at least 0.75 of
  the bar, or a word missing and Jaccard at least 0.5. Chosen by the user over three other bands
  run on 197 hand-labeled real names (decisions/172 has the table).
- **Synonyms were not in the matching before** (they only fed season and part). A name that
  matches only a synonym is **held for review**, never downloaded: some synonyms name another entry.
- **Reject has two independent choices**, remember the release and remember its title, any
  combination, none included; a remembered one can be undone on the anime's page.
- **"To review" sits next to Blacklist** in the rail, with a count badge.
- A release is held only while the episode it was found for is missing.
- Found on the way and fixed with it (decisions/171): old releases with no episode marker were
  rejected for their "(…)" groups and DVD-era tags, which made old anime look dead on Nyaa.

## Step 4. Kinds of release — decided 2026-11-27

**Today:** an airing anime downloads episode by episode; a finished one takes a season pack that
covers the missing window (decisions/079), with packs over `max_batch_torrent_size_gb` (100 GiB)
refused. Megapacks are recognized and mapped in the picker (decisions/163) but the pass doesn't act
on the mapping; a torrent's files can be chosen with qBittorrent (decisions/165).

**Decided:**

- **A finished anime looks for a megapack of its franchise first, then a season pack, then single
  episodes** (the 2026-11-23 order, confirmed). With file choice, a megapack no longer costs the
  disk of what isn't wanted.
- **An airing anime takes episodes as they air.** Swapping them for a batch later is step 7.

**Measured for airing anime (2026-11-27, the user: "to get better release test the fetching"):**
the app's own per-episode search (`ScrapNyaa`, title variants as the pass tries them) for the last
four aired episodes of six shows airing that week (The Apothecary Diaries S3, Black Clover S2, The
Exiled Heavy Knight, Firefly Wedding, Even the Student Council Has Its Holes!, The Laid-Off Cheat
Mage): 16 episodes, 287 releases, 10 to 22 per episode (median 15).

| When after airing | Releases |
|---|---|
| under 1 h | 71 |
| 1–6 h | 101 |
| 6–24 h | 8 |
| 1–3 days | 17 |
| over 3 days | 35 |

- The first release is out a median **0.5 h** after airing (1.5 h at most); SubsPlease, Erai-raws
  and ToonsHub all land around 1.5 h.
- About **three quarters of the releases are out within 6 h**, including most of what makes a
  better pick: the HEVC/AV1 encodes (median 4.4 h; ASW 2.4 h, Judas 5 h) and the dual or English
  audio releases (median 2.5 h, on the shows that have a simulcast dub).
- After a day there are mostly re-encodes in smaller sizes (denisplay at 2–10 days, Shika at 17
  days) and re-uploads: nothing better in quality.
- For the daily sweep: an episode that aired in the evening has its whole first-day set by
  midnight; one that aired at 23:30 has only the first wave when the sweep runs.

**Decided after the measurement:** **when an airing episode is picked is a setting with three
choices** — wait 6 h after airing (an episode younger than that at the sweep waits for the next
one; the hours a setting), pick at the sweep whatever is out, or pick then upgrade — and **the
default downloads the first release and then upgrades to an HEVC or AV1 encode** once one appears
(the user: "download the first release and then upgrade to hevc or av1"). That upgrade target goes
against the default codec ranking, which puts H.264 first for players (decisions/070): it is its
own rule for airing episodes, a smaller file of the same episode, not the ranking's choice.
- **What a pack brings beyond the tracked anime is a setting with three choices**: the related
  entries come along, tracked, and can be unticked (the default, the 2026-11-23 "Download related
  seasons"); only what is tracked; or only what is tracked, with the rest listed on the anime's
  page as "also in this pack" to tick.
- **No megapack queue.** The user: "queue is not meant for downloads but searching on nyaa". Queues
  hold back **searches** only; a found release, megapack or not, starts downloading as any other,
  within the download limit and the disk guard. This also drops the 2026-11-23 option of the search
  queue holding back downloads (release-filters, decided row 11).

## Step 5. Hard filters — decided 2026-11-27

> **Built 2026-11-29:** ask first (decisions/196), a queue's own size ceilings and seeders floor
> with "download anyway" for packs above the ceiling (decisions/197), and the disk check switch
> (decisions/198). Settled with the user the same day: the global size ceilings and `min_seeders`
> stay the default and a download queue can override them (filters don't touch them); a pack over
> the pack ceiling is still refused, "ask first" covering 50 GiB up to it; ask first waits in To
> review, the episodes wait, Skip lets the next release in, `approval_needed` once per torrent;
> "download anyway" is in the picker and linked from the anime's page; the disk check off keeps
> refusing a torrent bigger than all the free space. The lists made in the app are built too
> (decisions/199): their own `lists.json`, sources per account and status, AniList custom lists, the
> anime added by hand, anime picked one by one and exceptions; a download queue is not a source.
> The filters are built too (decisions/200, 201): `filters.json`, every field the release parser
> reads (bitrate left out), the four "when the name doesn't say" modes with the known-groups table,
> tiers before the ranking, `filtered_out`, the picker grouped by filter. Settled with the user while
> building: a pack that covers the window keeps its episodes over their own higher-tier releases (no
> double download), a store that can't be read keeps its last good read, and an anime's filters also
> decide which unsure releases are held for review. `accept_after` (waiting) comes with step 7.

**Today:** what refuses a release is the block list (a name substring), `min_seeders` (3), the
size ceilings per torrent (`max_episode_torrent_size_gb` 5, `max_batch_torrent_size_gb` 100) and
the disk guard (`min_free_disk_gb`); a hand pick skips the size and seeder limits
(decisions/160). The release-filters spec (2026-11-23) planned autobrr-style filters on lists
made in the app; not built.

**Decided:**

- **Filters live on separate lists**, as planned on 2026-11-23: lists made in the app (anime
  picked one by one, AniList/MAL lists, custom lists), and a filter applies to any selection of
  lists, independent of the download queues.
- **Several filters with priorities**, autobrr-style, as planned: a release is taken by the
  highest-priority filter that accepts it.
- **The size ceiling keeps measuring the whole torrent**, with a **manual override**: a pack
  refused for its size can still be downloaded by hand ("download anyway"), the file choice
  then deciding what lands on disk.
- **Very large downloads: two independent switches** (the user: "allow for selecting both and
  none"): **ask first above a size** (the app waits for an OK on the anime's page and sends a
  notification; default **on**, at **50 GB**: normal season packs start on their own, big BD packs
  and megapacks wait) and **the disk check** (the free-space guard; default **on**). Both, either
  or neither can be on; with neither, a download starts whatever its size and the free space.

## Step 6. Ranking — decided 2026-11-27

> **Built 2026-11-29** (decisions/195). Settled with the user the same day: uncensored, then
> resolution (one shared list), compare every release first; then the Source list, which now orders
> the families, picks the family; then that family's own ranking (its criteria order, sources,
> groups, codecs, audio) decides, health included. DVD, TV and HDTV are a third family with its own
> ranking. Audio counts in BD (shows and movies), not in WEB by default. The BD sources default to
> the encodes before the remux. Migration copies today's ranking into each family, audio only into
> BD.

**Today:** each queue ranks what passes with its criteria order (uncensored, resolution, health,
source, codec, fansub, audio, size); Source ranks only movies and finished series, Audio only
movies.

**Decided:**

- **Source ranks every release**, airing episodes included.
- **Filter priority first.** A release accepted by a higher-priority filter wins; the queue's
  ranking orders only the releases the same filter accepted. Chosen after a test on the app's real
  ranked candidates for six finished shows (Frieren, Kimetsu, Mushoku Tensei, Jujutsu Kaisen,
  Chainsaw Man, Cowboy Bebop) with two filters, "BD dual audio" (20) and "1080p" (10): with the
  default ranking both methods picked the same release every time; with a smallest-download-first
  ranking they split on Chainsaw Man (filter priority: PHTMini BD multi-audio 6.7 GB; ranking only:
  Judas WEB 3.4 GB). They differ only where filters and ranking disagree, and then the filter wins.
- **Two rankings per queue, split by the release's source family** (the user: "one priority queue
  for webdl and one for bd and related", confirmed): a WEB ranking for WEB-DL and WEBRip releases,
  a BD ranking for BD, BDRip and BDRemux, each with its own criteria order. The Source list decides
  between the families first; inside a family its own ranking decides, so audio can count in the
  BD ranking (FLAC before Opus, dual audio first) while the WEB ranking leaves it out. This is how
  audio becomes a "conditional priority": it ranks where the family's ranking puts it.

## Step 7. Choosing, replacing and upgrades — decided 2026-11-27

**Today:** a picked release stays; nothing replaces it but the user's own "Replace". The
release-filters spec (2026-11-23) planned upgrades, following a release, a Replaced page and an
approval setting; not built.

**Decided:**

- **Always upgrade**, as planned: a release better by the filters and the ranking replaces the one
  downloaded; **pin** (an episode or an anime) stops upgrades, **keep both** downloads the better
  one as well.
- **Following a release group is for airing anime.** An airing anime keeps its group and key tags
  for the season (the 2026-11-23 plan, with the per-tag override); a finished or just-finished
  anime picks the best release for each episode by default, and following can be turned on for it.
  With the airing default of step 4 (first release, then an HEVC/AV1 encode), the line followed is
  the release an episode ends up with.
- **Replaced files are kept 3 days**, a setting in hours or days, listed on a Replaced page where
  they can be restored or deleted at once.
- **Approval is a setting with all three modes:** automatic (the default), before downloading, and
  before removing the old file.

## Step 8. Downloading — decided 2026-11-27

**Today:** the built-in client (rain) is the default and qBittorrent an option; only qBittorrent
chooses files (decisions/165) and keeps a seeding queue of its own; seeding is one switch,
`disable_seeding`.

> **Done since:** dropping rain (below) is built and on master since 2026-11-27; seeding to a ratio
> or time limit is not.

**Decided:**

- **qBittorrent only.** Rain is dropped, as decided on 2026-11-23 in the megapack spec; that spec's
  list of what dropping it touches (hardlink mode, the incomplete folder, rain-only decisions, the
  Docker image) is the work list.
- **Seeding to a ratio or a time**, whichever comes first, **plus the switch to stop seeding** as
  today. The ratio and the time are settings.
- **Unticking a downloaded episode doesn't block it by default** (decisions/165's default,
  confirmed): it is missing again and may come from another torrent; the dialog's "block" box and
  `--block` stay for when it shouldn't.

**Dropping rain, decided the same day before building it:**

- **On its own branch**, `feat/qbittorrent-only`, merged when the whole switch works.
- **Rain's torrents are forgotten, their files kept.** At the first start without rain nothing is
  re-added: the files stay in the library, the torrents stop seeding, the records keep pointing at
  the files. (The import of the qBittorrent spec stays unbuilt.)
- **Every install connects to the user's own qBittorrent**, Docker included: the app ships none
  and starts none; the docs and `install.sh` say how to run one.
- **Hardlink mode is removed.** Direct mode is the only library mode; the setting, the code and the
  `.torrents` copy go; existing hardlinks stay as ordinary files.

## Step 9. Where files go — decided 2026-11-27

**Today:** direct library mode only: one folder per series under the download folders in their
priority order (decisions/154); a single episode lands in `Season NN`, a pack keeps the torrent's
layout under the series folder, movies and specials go to `Specials`; renaming for Jellyfin is an
option, off by default (`rename_files_for_jellyfin`); a torrent in one of Shoko's import folders is
handed to Shoko (decisions/152). Folder rules, a movie library and renaming a pack's season folders
are planned (direct mode, PRs 3–4).

**Decided:** all three are **settings**:

- **A pack's layout:** `Series/Season NN` folders by default, the torrent's own layout as an option.
- **File names:** the release's names kept by default; renaming to `Series - S01E05` as an option,
  extended to packs.
- **Movies:** a movie library of their own by default (`Movies/Title (Year)/`), the series'
  `Specials` folder as an option.

Shoko's hand-off is unchanged.
