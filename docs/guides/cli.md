# CLI Guide

The CLI (`nyaanchiver`) drives the daemon over the REST API. A bare
`nyaanchiver` prints the command tree. `--help` on every command states
`Usage`, `ArgsUsage`, flags and defaults.

## Global flags

| Flag | Env | Behavior |
|---|---|---|
| `--endpoint` / `--url` | `NYAANCHIVER_API_ENDPOINT` (or `AAD_API_ENDPOINT`, its name before the rename) | API URL (default `http://localhost:8091`) |
| `--api-key` | `NYAANCHIVER_API_KEY` (or `AAD_API_KEY`) | the key for the daemon's login. Unset and the endpoint is this machine (`localhost`, `127.0.0.1`, `[::1]`), the CLI reads it from the daemon's `auth.json` in the data folder (`NYAANCHIVER_DATA_DIR`, or the system service's when run as root). A remote endpoint never gets this machine's key. See [Login](#login) |
| `--json` | | stdout is the API `data` value (no `{success,data,error}` envelope). stderr is empty on success |
| `--verbose` / `-v` | | verbose output. Version is `--version` |

Put global flags before the command: `nyaanchiver --json status`.

Default output (no `--json`) is a human table or a one-line message.

| Outcome | Exit | Output |
|---|---|---|
| success | 0 | table / message; with `--json`, the API data |
| API / daemon error | 1 | stderr text; with `--json`, stdout `{"error":{"code":"…","message":"…"}}` using the API's `code` |
| destructive without `--yes` | 2 | code `CONFIRMATION_REQUIRED`, message lists the flags. No stdin, no prompt |
| not signed in | 1 | code `AUTH_REQUIRED` (no API key, or a wrong one) or `SETUP_REQUIRED` (no account yet), with how to sign in |
| daemon unreachable | 1 | code `DAEMON_UNREACHABLE`. `report` and `report crash-ack` never take this path |

## Process

```bash
nyaanchiver start
nyaanchiver stop
nyaanchiver open
```

`start` / `stop` manage the daemon process (systemd user unit or PID file). Without the systemd unit they trust `daemon.pid` only while a daemon holds the data folder's `daemon.lock`: a PID file a crashed daemon left is reported, never signalled. `open` opens the web UI.

## Loop

```bash
nyaanchiver loop start
nyaanchiver loop stop
```

Starts or stops the verification loop on the running daemon.

## Status

```bash
nyaanchiver status
nyaanchiver --json status
nyaanchiver last-check
nyaanchiver check
```

`status` prints the full payload: daemon state, last check, disk, AniList health, pending crash,
and the newer version the daemon's update check found (`latest_version`, `latest_version_url`;
empty when there is none or `check_for_updates` is off). When there is one, the table is followed
by `Update available: v2.11.0 (<release page>)`; `--json` carries just the two fields.
`last-check` is why the last automatic pass did not download. Its `waiting` list is the episodes the stored sweeps
don't have yet and nothing has searched Nyaa for: they wait for the next sweep or the search queue
(`animes get-now` takes one now), and are not problems. `check` triggers a pass now.

## Configuration

```bash
nyaanchiver config get
nyaanchiver config set anilist_usernames me,other
nyaanchiver config set check_interval 15
nyaanchiver config set completed_anime_path "/mnt/Anime, Series"
nyaanchiver config set notifications.batch_window_seconds 30
nyaanchiver config set priorities.web.fansubs SubsPlease,Erai-raws
nyaanchiver priorities defaults
nyaanchiver priorities get --json > priorities.json
nyaanchiver priorities set priorities.json
```

`config get` prints **every** JSON key `config.json` serializes. `config set` accepts any of those
keys by JSON name (case and underscores ignored). A key that already holds a list accepts
comma-separated values; anything else is JSON when it parses, otherwise a string.

A dotted key sets one field inside a nested object and keeps the rest of it. Setting the whole
object (`config set notifications '{…}'`) still works, but replaces it: a field left out of the JSON
is gone, webhooks included. A value under `notifications` / `notifications.webhooks` isn't echoed
back after saving: webhook URLs and headers hold tokens. Neither are `qbittorrent_password`,
`qbittorrent_api_key` and `shoko_api_key`, which `config get` shows as a placeholder.

`priorities defaults` is the default torrent priority lists: the shared ones (`resolutions`, `families`, `ignore_list`) and each source family's own (`bd`, `web`, `dvd_tv`, decisions/195). To change one: `config set priorities.<list> …` or `config set priorities.<family>.<list> …`.
`priorities get` prints the saved lists; `priorities set <file|->` saves them from JSON (`-` reads
stdin) and nothing else. A list the file leaves out keeps its saved value, and so does a null one, inside a family too; an old one-ranking file (`fansubs`, `codecs`… at the top) sets that list in every family, as the Priorities page does (`PUT /config/priorities`): unlike `config set`,
it doesn't run the folder and torrent-client checks, so an unplugged download drive doesn't block it.

## Animes

```bash
nyaanchiver animes
nyaanchiver animes --account alice
nyaanchiver animes --account anilist:alice --account mal:bob --unwatched
nyaanchiver animes --name frieren --type airing --sort name
nyaanchiver animes search "frieren"
nyaanchiver animes search "foo" --unreleased
nyaanchiver animes candidates 154587
nyaanchiver animes candidates 154587 --query "frieren s01"
nyaanchiver animes episode-candidates 154587 3   # one episode's releases; download one with replace-episode --magnet
nyaanchiver animes candidate 154587 1790123
nyaanchiver animes add 154587
nyaanchiver animes add 154587 --magnet "magnet:?xt=…"
nyaanchiver animes add 154587 --magnet "magnet:?xt=…" --query "frieren s01"
nyaanchiver animes add 154587 --now   # search Nyaa and download at once instead of following the search queue
nyaanchiver animes add 154587 --unblacklist   # it is on the blacklist: take it off and add it
nyaanchiver animes remove 154587 --yes
nyaanchiver animes remove 154587 --yes --delete-episodes
nyaanchiver animes remove 154587 --yes --blacklist   # a list anime: stop checking and downloading it
nyaanchiver animes settings 154587
nyaanchiver animes settings 154587 progress 12
nyaanchiver animes settings 154587 shoko 3 12   # Shoko series 3, its episode 13 is this anime's 1
nyaanchiver animes settings 154587 shoko none   # not in Shoko
nyaanchiver animes settings 154587 shoko auto   # back to the match from the MAL id
nyaanchiver animes settings 154587 shoko-packs remove   # a pack's episodes already in Shoko are removed
nyaanchiver animes settings 154587 shoko-packs default  # back to shoko_full_packs
nyaanchiver animes settings 154587 root hdd    # new torrents of this anime go to the hdd download folder first
nyaanchiver animes settings 154587 root none   # back to the fill order
nyaanchiver animes settings 154587 op-ed on     # take its creditless openings and endings (off, default)
nyaanchiver animes op-ed status 154587          # the OP/ED setting it follows, what was taken, the next search
nyaanchiver animes op-ed get 154587             # search Nyaa now and download them
nyaanchiver animes episodes 154587
nyaanchiver animes releases 154587   # the torrents that brought its episodes, with their tags
nyaanchiver animes debug 154587
nyaanchiver animes download 154587 3
nyaanchiver animes get-now 154587 9   # an episode waiting for the sweep: download it now
nyaanchiver animes find-again 154587 --yes               # search now, take each episode's best release
nyaanchiver animes find-again 154587 --episode 3 --yes   # the same for one episode
nyaanchiver animes redownload 154587 3 --yes
nyaanchiver animes redownload 154587 3 4 5 --yes
nyaanchiver animes delete 154587 3 --yes
nyaanchiver animes delete 154587 3 4 5 --yes
nyaanchiver animes release 154587 3
nyaanchiver animes replace 154587 --magnet "magnet:?xt=…" --yes
nyaanchiver animes replace-episode 154587 3 --magnet "magnet:?xt=…" --yes
```

`download`, `redownload`, `replace`, `replace-episode`, `find-again`, `get-now` and `add --now` wait
for a check that is running and then act on what it left: a check started meanwhile runs right
after. They wait up to 10 minutes before the command gives up.

`find-again` searches Nyaa now (the whole anime in one search, or one episode with `--episode`) and
takes each episode's best release by the anime's queue ranking, filters and limits, like a check. An episode
already on that release is left alone (`same`); one on another release gets it (`replaced`): the old
torrent and its files stay until the new one is in the library, then go, and come back if it fails.
Missing episodes download too (`added`). A best release over `ask_first_above_gb` downloads nothing
(`ask`): a missing episode's release is held in `reviews list` right away (accept or skip it there),
and for a replacement `animes episode-candidates` takes the release by hand. Releases you skipped in `reviews` are left out. Every episode the same? Check the priorities (`priorities`,
`queues`) for different results.

`get-now` is for an aired episode the app hasn't downloaded yet and is waiting for: the next sweep,
or the search queue (`animes episodes` shows it in the `waiting` column, with the next sweep's time).
It searches Nyaa now and downloads the best release the way a check would (ranking, filters,
limits), and the episode stays the app's own download, unlike `download`, which ignores the limits
and marks it manual. It never replaces a release and spends no search-queue budget. It is refused for
an episode downloaded, blocked, watched, not yet aired or already in Shoko, and for an anime the
checks don't follow (another list status, blacklisted); use `download` there. Over
`ask_first_above_gb` it downloads nothing and answers `ask`: the release is held in `reviews list`
right away for your OK.

`op-ed` is the anime's creditless openings and endings (NCOP/NCED, never menus or promotional
videos). The app finds them in whatever Nyaa torrent carries them (standalone creditless releases,
BD batches), reading at most four torrents' file lists per search, and downloads only those files
of it into the series' `Extras` folder. With the setting on (`config set download_op_ed true`, a
queue's own with `queues op-ed`, the anime's own with `animes settings <id> op-ed on|off|default`;
the anime's wins over its queue's, the queue's over the global one), the search queue looks for
them once the anime has finished airing and every episode is downloaded, after the episode
searches, and again every week while it finds none; each look spends one search of the budget.
`op-ed get` searches now whatever the setting, without spending budget; it is refused when they
were taken and their torrent is still there, or a downloaded pack of the anime holds some. `op-ed
status` says which setting the anime follows, the release taken and its files, and the next
search. The ones the search queue took are deleted with the anime's last episode (a blacklisted
anime keeps them); the ones `op-ed get` took are a manual download and stay until you delete their
torrent. Turning the setting off keeps what was taken.

`debug` runs the daemon's `--debug-anime` pass inside the running daemon: it prints which episodes
would be searched and how many magnets each found, downloads nothing, and leaves the full trace in
the daemon log (`logs`). It can take minutes on a long series.

`animes` lists tracked titles (columns follow `AnimeInfo`) with the dashboard's filters, applied by
the CLI to what `GET /api/v1/animes` returns:

| Flag | Default | Behavior |
|---|---|---|
| `--account` | every account | animes that account has in a **download** status. `USER` picks that name on every service it is configured on; `anilist:USER` / `mal:USER` picks one; the username's case doesn't matter. Repeat for several (OR). `episodes_watched` / `episodes_pending` (and `recent`, the Status page's Recents shelf) become **that account's** — with several, the one furthest behind — so `--unwatched` and `--sort watched` answer for it. An account not in the config is an error listing the configured ones. An account whose list the daemon couldn't fetch (AniList/MAL down or rate-limited) carries no anime, so picking it fails with `ACCOUNT_LIST_UNAVAILABLE` instead of printing an empty list; without it picked, the human output warns on stderr (`--json` keeps stderr empty) |
| `--name` | | any title (English, romaji, native, synonyms) contains the text; case and diacritics ignored, like the dashboard search |
| `--unwatched` | false | hides the animes whose released episodes are all watched; one with none released yet stays |
| `--type` | `all` | `airing` (releasing or hiatus), `finished` (finished or cancelled), `standalone`, `blacklisted` |
| `--sort` | `last-download` | `name` (A–Z, Unicode collation: `Émile` sorts with the E's), `watched`, `last-download` (both most first); `--reverse` flips |

`search` is AniList; a term shorter than
3 characters returns an empty list, not an error. `candidates` is the ranked whole-title list the
picker shows (empty `items` is success, not an error). `--query` is a Nyaa `q` and skips title
variants and season/part. `candidates --queue <id>` ranks the list as that download
queue would (by default, the anime's own queue). `candidate <id> <nyaa_id>` is the picker's detail panel: the Nyaa URL and
the files inside the torrent (`--json` also carries the description as HTML). For a megapack, a
torrent whose videos belong to two entries or more of the anime's franchise, it adds the mapping
table: each entry with its episodes (`1-26 of 26`), files and size, the anime asked about marked
`(this anime)`, then the videos no entry takes and why (creditless openings, a special no entry's
name matches, a number past the last episode AniList lists). `--json` carries the `mapping` of any
torrent with two videos or more. `episodes` is followed
by an `On lists:` table — every configured account that has the anime, in any status, with its
progress and score (the anime page's panel). `add --magnet` skips auto-pick and looks the magnet up among the
candidates (pass the same `--query` you used with `candidates`), so it sends the release name, Nyaa id
and size the web picker sends — the daemon reads the episode range from them. A magnet that is not
among them is added with the magnet alone. `--skip-file PATH` (repeatable, on
`add --magnet` and `replace`) leaves a file of the torrent out, by its path in `animes candidate`:
qBittorrent never downloads it, and an episode left with no file is not recorded. Flags may follow the id (`animes add 154587 --magnet "…"` is
the same as flags-first). `add` is a standalone anime; on a blacklisted one it fails with
`BLACKLISTED` unless `--unblacklist` takes it off the blacklist first.

`remove` removes an anime added by hand (standalone); `--delete-episodes` deletes its downloaded
episodes too, otherwise the files stay, marked manually managed. An anime a list brings can't be
removed (the list would bring it back): `remove` refuses with `ON_A_LIST` unless you pass
`--delete-episodes` (its episodes are deleted and blocked, so they don't download again) and/or
`--blacklist`. `--blacklist` works on either kind and puts the anime on the blacklist (below).

`delete` and `redownload` take one or more episodes. Several go in one request: `delete` frees a
pack they share and deletes nothing if any of them is not downloaded; `redownload` keeps going past
a failed episode, lists the failures and exits non-zero.

`release` is not destructive and does not take `--yes`.

Download a new anime: `animes search` then `animes add <media_id>`.

## Books

Manga, one-shots and light novels, followed apart from anime. Any series can be followed, listed on AniList or not. Books are off
until `config set books_enabled true`; titles can be added by hand either way, and nothing
downloads on its own while books are off (`books download` and `books get-now` still do). With books on, each check also reads the reading lists (AniList's
MANGA list and MAL's manga list of the accounts in `anilist_usernames` and `mal_usernames`, in
`book_statuses`), at most every 30 minutes. Their volumes go to the download folders of kind
`books`. A followed title with auto-download on gets its missing volumes on its own: searched in the
search queue (`book_search_queue`), by a books worker of its own (`book_search_budget`), and from the
daily sweep's Literature uploads (`book_sweep_literature`); `books` shows each title's missing volumes
and next search. The daily scan (`book_daily_scan`, off by default) goes further: it takes each day's new English
Literature uploads that pass its filters, whatever title they are, each into a folder named after
its title (Kitsu's, `book_scan_details`). It is independent of the followed titles: it follows none, and leaves their
releases to their own downloads; `books daily` shows its last verdicts. The past scan (`books past-scan start`) does the same
for older uploads still seeded, by hand, within a size budget.

| Command | What |
|---------|------|
| `books` | The followed titles: kind, AniList's volume count, where each is followed from (by hand, the reading lists), auto-download, books folder. Says when books are off, and when the last book check couldn't read a list. `--account USER` (or `anilist:USER`, `mal:USER`; repeatable) and `--kind manga\|light-novel` filter |
| `books search <term>` | The manga, one-shots and light novels of AniList and Kitsu, with the id `books add` takes; marks the followed ones |
| `books add <id>` | Follow a title by hand, by the id `books search` shows |
| `books add --name TITLE [--kind manga\|light-novel]` | Follow any series by its name, with no reading list or AniList: Kitsu's title when it has one of exactly that name (its releases' other names come with it), else the name alone. Manga unless `--kind` says otherwise |
| `books show <id>` | One followed title |
| `books remove <id> --yes` | Stop following a title added by hand; its downloaded volumes stay. A title also on a reading list stays followed; one only on a list is refused (`ON_A_LIST`): take it off the list |
| `books candidates <id> [--query TEXT]` | The title's releases on Nyaa's Literature (English-translated), biggest first, with their volumes and chapters (`?` marks a bare number) |
| `books candidate <id> <nyaa-id>` | The release's files: kind, format, volumes, chapters, and which a download takes (one format per volume) |
| `books download <id> <nyaa-id> [--skip-file F]… [--magnet M --name N]` | Download the release into the title's books folder (`<folder>/Manga/<Series>/` or `Light Novels/<Series>/`, or `<folder>/<Series>/` in a flat folder; every file flat). Takes the files `books candidate` ticks; any `--skip-file` replaces that choice. Needs a books folder that takes the title's kind (`book_kinds`); follows the title by hand if it wasn't followed |
| `books get-now <id>` | Search the title now, outside the search queue, and download its missing volumes by the fixed rule: the most missing volumes covered first, then the most bytes per volume. Says what it added and what is still missing |
| `books daily` | What the daily scan made of the last sweep's English Literature uploads: each release with taken, skipped or failed, the title it went to (with an id for a followed title, whose release it leaves alone, or an AniList match, else the name it was filed under, Kitsu's or its own) and why. The scan is off until `config set book_daily_scan true` (with `books_enabled`); its filters are the `book_scan_*` settings |
| `books past-scan` | The running or last past scan since the daemon started: how far it got (pages, judged, taken and their size against its budget), how it ended, each release taken or failed with why, and the skips counted by reason |
| `books past-scan start [--query WORDS] [--pages N] [--min-seeders N] [--max-gb G]` | Start a past scan in the background: Nyaa's English Literature sorted by seeders, most first, 75 releases a page, 10 pages by default and 100 at most (Nyaa's limit). It takes what passes the daily scan's filters (`book_scan_*`, whether or not `book_daily_scan` is on), stops at a release with fewer seeders than `--min-seeders` (default `min_seeders`, at least 1) and never takes more than `--max-gb` (default 50 GiB). `--query` narrows the listing to Nyaa's search |
| `books past-scan stop` | Stop it after the release it is on |
| `books settings auto-download <id> on\|off\|default` | Whether its volumes download on their own (default on) |
| `books settings root <id> <name>\|none` | The books download folder it goes to, or `none` for the fill order |

```bash
nyaanchiver books search "apothecary diaries"
nyaanchiver books add 107136
nyaanchiver books settings root 107136 manga
nyaanchiver books candidates 107136
nyaanchiver books candidate 107136 1890123
nyaanchiver books download 107136 1890123
```

With books off (`books_enabled`, the default), `books download` and `books get-now` still download;
`config set books_hand_downloads false` turns those off too, and they answer `BOOKS_OFF` (409)
until either switch is on ([decisions/240](../agents/decisions/240-with-books-off-nothing-downloads-on-its-own-but-a.md)).

## Queues

```bash
nyaanchiver queues
nyaanchiver queues add "Watch first"
nyaanchiver queues order watch-first default
nyaanchiver queues rename watch-first "Top"
nyaanchiver queues priorities get watch-first --json > top.json
nyaanchiver queues priorities set watch-first top.json
nyaanchiver queues priorities set watch-first default top.json
nyaanchiver queues priorities set --all top.json
nyaanchiver queues categories get raws
nyaanchiver queues categories set raws raw --trusted-only
nyaanchiver queues categories global raws
nyaanchiver queues right-away get airing
nyaanchiver queues right-away set airing on
nyaanchiver queues right-away global airing
nyaanchiver queues limits get bd
nyaanchiver queues limits set bd --pack-gb 300 --min-seeders 1
nyaanchiver queues limits global bd
nyaanchiver queues op-ed set finished on
nyaanchiver queues op-ed global finished
nyaanchiver queues delete watch-first --yes
nyaanchiver animes queue 154587 watch-first
nyaanchiver animes add 154587 --queue watch-first
```

Download queues search in their order: each check searches every anime of the first queue, then
the next, so a later queue's searches wait. Downloads share `max_concurrent_downloads` whatever
their queue. Each queue ranks releases with its own priority lists; the ignore list is shared, and
the default queue's lists are the ones `priorities get` shows. `queues` lists the ids in order, with
how many anime each holds (the default queue holds every anime no other queue lists). `add` makes a
queue at the end with a copy of the default ranking; `order` needs every id once; `delete` sends the
queue's anime back to the default queue (the default queue can't be deleted). `queues priorities
set` replaces the lists the JSON names and keeps the others; given several ids (or `--all`), it does
that for each queue, as the Priorities page does for the queues ticked: the lists the file names
become the same in all of them, the others stay each queue's own. The ignore list is the default
queue's alone (every queue shares it): only `queues priorities set default <file>` sends it, and
with several ids or `--all` the file's is sent to no queue. A family's lists go under its key
(`{"bd": {"fansubs": [...]}}` changes BD's alone). A null list in the file is skipped, inside a
family too (`[]` empties one), and a mistyped id changes no queue. `animes queue <id> default` moves an
anime back.

`queues categories` is which Nyaa categories a queue searches: `english`, `non-english` and `raw`,
tried in that order, a later one only when the earlier ones found nothing the app could download.
A queue follows the global setting (`config set nyaa_sections.categories …`) until `set` gives it
its own (`--trusted-only` keeps only Nyaa's trusted uploaders); `global` makes it follow the global
setting again. Both take several ids, or `--all` for every queue but the default one, which always
follows the global setting. `get` says which set the queue uses and where it comes from.

`queues right-away` is whether a queue's airing anime take an episode from Nyaa's RSS feed at once,
on every check, instead of waiting for the daily sweep. A queue follows the global setting
(`config set right_away_airing true`, off by default) until `set <id>... on|off` gives it its own;
`global` makes it follow again. Same ids and `--all` as `queues categories`.

`queues limits` is a queue's own size ceilings and seeders floor over the global
`max_episode_torrent_size_gb`, `max_batch_torrent_size_gb` and `min_seeders` (`PUT/DELETE
/queues/{id}/limits`, decisions/197). `set` changes only the limits its flags name
(`--episode-gb`, `--pack-gb`, `--min-seeders`; `0` turns one off for the queue) and keeps each
queue's others; `global` makes every limit follow the global value again; `get` shows each value
and whether it is the queue's own. The default queue always follows the global ones. Same ids and
`--all` as `queues categories`.
`queues op-ed` is whether a queue's finished anime get their creditless openings and endings
(`animes op-ed`). A queue follows the global setting (`config set download_op_ed true`, off by
default) until `set <id>... on|off` gives it its own; `global` makes it follow again. An anime's own
setting wins over its queue's. Same ids and `--all` as `queues categories`.

## Sweep and search queue

```bash
nyaanchiver sweep
nyaanchiver sweep run
nyaanchiver search-queue
nyaanchiver search-queue --json
```

A check doesn't search Nyaa. Once a day, at `sweep_hour` (midnight by default, local time), the
**sweep** reads every upload Nyaa listed since the last one, in the first category of each Nyaa
categories setting (the global one and each queue's own), and
keeps it `sweep_keep_days`; every check matches the anime against the last day's sweeps without a
request. After downtime the sweep reads back to the last upload it read, at most
`sweep_catch_up_days`. `sweep` shows the last sweep (when, how many uploads, how many requests, how
far back), the next one and the categories; `sweep run` sweeps now and checks after it.

What the sweeps leave missing waits in the **search queue**: an episode `search_queue_after_hours`
(24) after it aired, an old episode with no airing date and an anime the app hadn't seen at once.
The queue's worker searches Nyaa one anime at a time, `search_queue_budget` (200) searches per
`search_queue_period` (`day`), spread evenly over `search_queue_windows` (any time by default); a
release it finds downloads at once. An anime whose search leaves an episode missing waits 1 h,
then 2 h, 4 h … up to 24 h. `search-queue` shows the budget left, the next search and the titles
waiting, oldest first, each with what it searches for: a new anime, a missing episode, a finished
anime's openings and endings, or a book title's volumes (its id is then an AniList manga id). Hand actions skip the queue: the picker, `replace-episode`, `animes debug`,
and `animes add --now`. An `animes add` without `--magnet` or `--now` follows the queue: the stored
sweeps are checked at once and the rest waits its turn. The search queue is not the download queues
(`queues`), which order and rank the searches.

## Blacklist

```bash
nyaanchiver blacklist            # same as blacklist list
nyaanchiver blacklist add 154587
nyaanchiver blacklist remove 154587
```

The app's own blacklist: a blacklisted anime is no longer checked or downloaded, its unfinished
torrents are paused, and its files stay; no automatic delete rule touches them. `remove` takes it
off and resumes the torrents the blacklist paused (not one you had paused yourself). It is not
`excluded_lists`, which names AniList custom lists. `animes --type blacklisted` shows both kinds.

## Lists

```bash
nyaanchiver lists                                   # every list, with how many anime it holds now
nyaanchiver lists add "Kids — dubbed"               # an empty list; its id is printed
nyaanchiver lists source add kids-dubbed --account anilist:me --status CURRENT
nyaanchiver lists source add kids-dubbed --account anilist:me --custom-list Kids
nyaanchiver lists source add kids-dubbed --added-by-hand
nyaanchiver lists anime add kids-dubbed 21 154587   # picked one by one (AniList media ids)
nyaanchiver lists except add kids-dubbed 101922     # left out even when a source brings it
nyaanchiver lists show kids-dubbed                  # sources numbered, and the anime it holds now
nyaanchiver lists source remove kids-dubbed 2
nyaanchiver lists rename kids-dubbed "Kids"
nyaanchiver lists delete kids-dubbed --yes
```

The lists made in the app say which anime a filter applies to (decisions/199). A list holds the anime
of its sources, plus the anime picked one by one, minus its exceptions. A source is an account's
status list (`--account anilist:<user>|mal:<user> --status CURRENT|PLANNING|COMPLETED|DROPPED|PAUSED|REPEATING`),
an AniList custom list (`--account anilist:<user> --custom-list <name>`) or the anime added by hand
(`--added-by-hand`). A source only brings what the app downloads at all: a status in
`download_statuses`, and a custom list's entries in those statuses or a download custom list. What a
list holds comes from the last check's fetch, so a new source shows its anime after the next check.
Every change reads the list (`GET /lists`) and saves it whole (`PUT /lists/{id}`).

## Filters

```bash
nyaanchiver filters                                  # every filter: priority, on/off, lists
nyaanchiver filters add "Dual audio BD"              # enabled, priority 0, on no list
nyaanchiver filters lists dual-audio-bd kids-dubbed  # the lists it applies to
nyaanchiver filters priority dual-audio-bd 20
nyaanchiver filters show dual-audio-bd --json > f.json   # edit the fields, then:
nyaanchiver filters set dual-audio-bd f.json
nyaanchiver filters disable dual-audio-bd
nyaanchiver filters for 154587                       # its lists and the filters that apply
nyaanchiver filters delete dual-audio-bd --yes
```

A filter applies to the anime of its lists (decisions/200). A release is taken by the
highest-priority filter that accepts it, and the ranking orders only the releases of one filter; an
anime with filters takes nothing they all refuse, and the check reports `filtered_out` with the
field that refused the most. An anime in no list a filter uses downloads as before, and a torrent you
pick yourself is never refused. `set` merges a JSON file over the filter: every field set must pass,
an empty one matches anything. A list field (`resolutions`, `sources`, `services`, `video_codecs`,
`bit_depths`, `audio_codecs`, `audio_channels`, `audio_languages`, `subtitle_languages`,
`subtitles` — `hardsub`/`softsub`, `containers`, `release_groups` — wildcards, `other` —
`uncensored`, `repack`, `batch`, `trusted`, `remake`) is `{"match": [...], "except": [...], "logic":
"any"|"all"}`, Except winning; `releases` is `{"match", "except", "regex": true|false}` over the whole
name; `size_gb_per_episode` and `seeders` are `{"min", "max"}`; `kinds` limits it to `episode`,
`pack` or `movie`; `when_not_stated` picks its own mode (decisions/201; the default is
`config set filters_when_not_stated …`).

```json
{"audio_languages": {"match": ["ja", "en"], "logic": "all"},
 "subtitles": {"except": ["hardsub"]},
 "sources": {"match": ["bd", "bdrip", "bdremux"]},
 "kinds": ["pack", "movie"]}
```

## Reviews

```bash
nyaanchiver reviews                         # every release held for review, newest first
nyaanchiver reviews list --anime 20605      # one anime's, with its remembered rejections
nyaanchiver reviews accept 20605-1234567    # download it and keep its title as an alias
nyaanchiver reviews reject 20605-1234567 --title   # and every release with that title
nyaanchiver reviews skip 20605-7654321      # a large download: leave it out, the next one goes
nyaanchiver reviews unreject 20605 --title "Tokyo Ghoul re"
```

A release whose name is one word off an anime's title (every title word there plus one more, or
one missing) is **held for review** instead of downloaded, and only while the episode it was found
for is still missing. `accept` downloads it (an episode, or the episodes of a pack it was held for)
and keeps its title as an alias of the anime, so the next release named that way downloads on its
own. `reject` takes it off the list: `--release` never holds that release again, `--title` never
holds a release with its title again (and takes the other held ones with it), neither lets the next
search hold it again. `unreject` undoes one (`--name` for a release, `--title` for a title, as
`list --anime` shows them).

A **large download** (`kind` `large`) is a release that matched outright but is over
`ask_first_above_gb` (decisions/196): its episodes wait here for your OK. `accept` downloads it
(no alias is kept, its name already matches); `skip` is `reject --release`: the release is left out
for good and the next one for those episodes goes.
## Found files

```bash
nyaanchiver found scan "/media/anime/old downloads"   # list its video files and match them
nyaanchiver found                                      # each file and what became of it
nyaanchiver found list --state unmatched
nyaanchiver found anime 3fa1c2d4e5b6 154587 --folder   # its anime, for the whole folder
nyaanchiver found torrent 3fa1c2d4e5b6 https://nyaa.si/view/1234567
nyaanchiver found retry 3fa1c2d4e5b6
nyaanchiver found forget 3fa1c2d4e5b6                  # off the list; the file stays
```

Anime you downloaded elsewhere, even renamed and in renamed folders, can be adopted where they are:
`scan` lists the video files of any folder qBittorrent can see (through `qbittorrent_path_map` if
it runs in Docker) and guesses each one's anime from its own name and its folders' names; with
Shoko on, a file Shoko recognized takes the anime Shoko says it is, when its series maps to one
AniList anime (a match you set by hand on the anime page counts). The
anime's torrents are then looked for on Nyaa: the stored daily sweeps first, then one search of the
search queue's budget for its packs and the single-episode releases of the episodes the files'
names give, after the episodes' searches, so a big folder is matched over hours. When none of the
torrents of a Nyaa category holds a file, the next category you have on (non-English, then raw) is
searched with another search of the budget; the first category that matches a file ends it, and a
file left over says which categories were searched. A
torrent matches a file only when one of its files has **exactly** the file's size and the same
bytes (pieces hashed against its `.torrent` file); names never decide. A matched torrent is
adopted: its episodes are recorded and qBittorrent seeds it from the files, nothing moved. Files of
the torrent you don't have are not downloaded, so packs over `max_batch_torrent_size_gb`, dead
torrents and releases on the ignore list (`[Raw]`, `[Dub]`…) are matched too, and adopting one never
asks first. `keep_found_files` (on by default) keeps the app
from ever deleting adopted files; off, they follow the usual delete rules.

A file whose anime wasn't guessed (`no_anime`) needs `anime`; one no torrent matched
(`unmatched`) can be given another anime, or the Nyaa upload it came from (`torrent`, an id or a
`/view/` address). `failed` says why in the list (qBittorrent doesn't see the folder, the torrent is
already in qBittorrent, the app has those episodes already). Scanning a folder again retries its
unmatched and failed files: each is checked again against every torrent its anime's search found
(no new search, and a `.torrent` file already read is never asked for again), and if its episode is
one the search didn't look for, that episode's releases are searched in each category already
searched, one search of the budget each. The same goes for a file scanned later in another folder.
Within 12 hours of the anime's search no whole new search runs; `retry` asks for one.

## Aliases

```bash
nyaanchiver animes aliases 153518                 # learned and typed
nyaanchiver animes aliases add 153518 Dunmeshi    # needs typed_aliases on
nyaanchiver animes aliases remove 153518 Dunmeshi
```

An alias is searched after the AniList titles and matched like them. Accepting a review adds one;
typing one is an option, off by default (`config set typed_aliases true`). `remove` takes off any
alias, which is how a wrong accept is undone.

## Torrents

```bash
nyaanchiver torrents
nyaanchiver torrents files HASH
nyaanchiver torrents skip HASH 3 4 --yes
nyaanchiver torrents skip HASH "Pack/Show - 05.mkv" --yes --block
nyaanchiver torrents want HASH 3
nyaanchiver torrents pause HASH
nyaanchiver torrents resume HASH
nyaanchiver torrents announce HASH
nyaanchiver torrents prioritize HASH
nyaanchiver torrents prioritize HASH1 HASH2
nyaanchiver torrents delete HASH --yes
nyaanchiver torrents delete HASH --yes --keep-data --block
nyaanchiver torrents redownload-missing
nyaanchiver torrents redownload-missing HASH1 HASH2
nyaanchiver torrents test
```

`files` numbers the torrent's files and marks the ones not downloaded (`skipped`).
`skip` stops downloading files, by those numbers or by their paths: a file already downloaded is
deleted, unless it is finished in one of Shoko's import folders, and the rest keeps seeding. An
episode left with no file loses its record, so the app may download it from another torrent;
`--block` stops that. `want` downloads skipped files again, and their episodes get their records
back. Both hit `PUT /torrents/{hash}/files`; a torrent whose file list is not placed yet (no
metadata) is refused with `FILES_NOT_PLACED`.

`test` hits `POST /torrent-client/test` with the saved settings: it signs in to qBittorrent,
prints its version and Web API version, and says whether qBittorrent sees the library folder (or
what is wrong: too old, a path map that points elsewhere). It also prints how it signed
in (API key or password), whether qBittorrent sees the incomplete folder when one is set,
qBittorrent's own download queue (how many downloads run at a time, "no limit", or "off"), which is
what applies unless `qbittorrent_manage_settings` lets the app set it, and a hint when qBittorrent
uses memory-mapped disk I/O. A failed sign-in or an unreachable
qBittorrent is an error. It saves and changes nothing. Set the address and the login with
`config set` first when they are not qBittorrent's defaults, e.g.
`nyaanchiver config set qbittorrent_url http://192.168.1.20:8080`.

`redownload-missing` hits `POST /torrents/redownload-missing`: every finished torrent
whose library files were deleted outside the app (or whose library folder was replaced) downloads
them again into the same paths — or only the hashes given, sent as `{"hashes":[…]}`. A torrent whose missing files don't fit on disk is skipped and
counted.

One hash on `prioritize` hits `POST /torrents/{hash}/prioritize`. Two or more hits
`POST /torrents/prioritize` with `{"hashes":[…]}` in the order given.

`--keep-data` and `--block` default to false.

## Shoko

```bash
echo -n "$SHOKO_PASSWORD" | nyaanchiver shoko login --url http://127.0.0.1:8111 --user admin
nyaanchiver shoko status
nyaanchiver shoko sync
nyaanchiver shoko sync --full
```

`login` hits `POST /shoko/login`. It reads the password from standard input: piped, or typed after
the prompt, where it shows as you type. It saves only the address and the API key Shoko returns.
Then turn Shoko on with `config set shoko_enabled true`. `status` shows whether it is on and signed
in, the last sync, how many episodes of followed anime Shoko has, whether it follows Shoko's
changes as they happen (`shoko_watch`), Shoko's import folders as Shoko sees them (a drop source
marked), and the last time the app asked Shoko to import new files. `sync` starts a check pass that
syncs first, and `--full` reads all of Shoko again, so files deleted or moved there stop counting.
A match that needs checking by hand is set with `animes settings <id> shoko …`, above. A pack chosen
for the missing episodes downloads whole, so it also brings the episodes Shoko has. With
`shoko_full_packs` on (the default) the app keeps them as its own; `config set shoko_full_packs
false` removes them instead (never downloaded, or deleted once the pack finished; the pack keeps seeding the rest), and
`animes settings <id> shoko-packs download|remove|default` chooses for one anime. To download into
Shoko, list one of Shoko's import folders among the download folders. `shoko
status` lists Shoko's folders, as Shoko sees them and, through `shoko_path_map`, as the app does,
and says for each download folder whether it is in Shoko. When the two see a folder at different
paths (Docker), map it: `config set shoko_path_map '[{"app":"/mnt/shoko-drop","shoko":"/import"}]'`.
`config set download_roots` replaces the whole list, so name every folder:
`config set download_roots '[{"name":"shoko","path":"/mnt/shoko-drop"},{"name":"library","path":"/mnt/anime"}]'`.
Each download that finishes in a folder in Shoko keeps seeding, and Shoko is asked to import it;
any other folder takes what you download outside Shoko.

## Login

The web UI and the API need a sign-in ([decisions/234](../agents/decisions/234-the-app-has-one-login-account-in-authjson-signed.md)).
The CLI is signed in by the API key (`--api-key`, above), so it has no `login` or `logout`.

```bash
nyaanchiver auth status
echo -n "$PASSWORD" | nyaanchiver auth setup --username owner
echo -n "$PASSWORD" | nyaanchiver auth setup --username owner --setup-code ABCD-EFGH
echo -n "$NEW_PASSWORD" | nyaanchiver auth password
nyaanchiver auth mode
nyaanchiver auth mode disabled_for_local
nyaanchiver auth api-key
nyaanchiver auth api-key --regenerate --yes
```

- `status` (`GET /auth/status`): whether the account exists, how this CLI is signed in
  (`api_key`, `local`) and who must sign in.
- `setup` (`POST /auth/setup`) makes the account, once. It reads the password from standard
  input (piped, or typed after the prompt, where it shows as you type). On the daemon's machine
  nothing else is needed. From another one, or into a Docker container, pass `--setup-code` with
  the code in the daemon's log, on the line that starts with "No login account yet"
  (`docker logs <container>`). Or run the CLI inside the container: `docker exec <container>
  nyaanchiver auth setup …` counts as the same machine.
- `password` (`PUT /auth/password`) sets a new password from standard input and signs every
  browser out. With the API key the current password isn't asked, which is how a forgotten one is
  reset: run it on the daemon's machine as the daemon's user or root.
- `mode` (`GET/PUT /auth/settings`) shows or sets who must sign in: `enabled` (everyone, the
  default) or `disabled_for_local` (a browser or the CLI on the daemon's own machine, at
  `localhost` or `127.0.0.1`, skips it; a request through a reverse proxy still signs in).
- `api-key` (`GET/POST /auth/api-key`) prints the key; `--regenerate --yes` makes a new one, and
  the old one stops working at once.

An `AUTH_REQUIRED` error means the CLI sent no key or a wrong one.

## Folders

```bash
nyaanchiver folders
nyaanchiver folders /mnt
nyaanchiver folders create /mnt/anime/winter
```

Lists the folders inside a folder on the machine the daemon runs on (in Docker or an LXC, the
container's), as the Config page's **Browse…** does, and says whether the daemon can write there.
Hidden folders are left out; with no path it lists `/` (the drives on Windows). `create` makes a
folder in an existing one.

## Library

```bash
nyaanchiver library adopt --yes
```

When the library folder has lost its `.aad_root` marker, the check stops, nothing downloads and the
Status page says the folder is not your library: its drive may not be mounted (a qBittorrent that
can write the mount point recreates the folder there), or you replaced the library. **Only if you
replaced it on purpose**, `library adopt` makes the folder at the library's path your library, as
**Use as new library** on the Status page does: a check starts, the episode records lose the old
library's paths, and finished downloads that were in it show as File not found until you
redownload them. If its drive just isn't mounted, mount it instead. Picking a new library path in
Settings does this for you. 409 `LIBRARY_NOT_HELD` when the folder already is your library.

## Backups

```bash
nyaanchiver backup list
nyaanchiver backup create
nyaanchiver backup download nyaanchiver-20261207-120000-manual.zip --out ~/nyaanchiver-backup.zip
nyaanchiver backup restore-settings nyaanchiver-20261207-120000-manual.zip --yes
nyaanchiver stop
nyaanchiver backup restore nyaanchiver-20261207-120000-manual.zip --yes
nyaanchiver backup restore ~/nyaanchiver-backup.zip --parts config,state --yes
```

A backup is one zip of `config.json` (settings), `auth.json` (login) and `state.db` (every record),
readable by the daemon's user only ([decisions/261](../agents/decisions/261-backups-are-one-zip-of-configjson-authjson-and.md)). The daemon makes one every
`backup_interval_hours` while something changed, before a new version's first run, and before a
restore; `backup_keep` newest are kept, in `backup_folder` (default `<data folder>/backups`).

- `list` (`GET /backups`), `create` (`POST /backups`), `download` (`GET /backups/{name}/download`).
- `restore-settings` (`POST /backups/{name}/restore-settings`) puts the settings back while the
  daemon runs, after a safety backup.
- `restore` brings back the login and the records too, so it needs the daemon **stopped**: it runs
  on the daemon's machine against its data folder and holds the folder's lock while it works. It
  takes a backup's name or a zip's path (moving the app to another machine). What is there is backed
  up first and set aside next to each file (`<file>.replaced-<time>`), never deleted. `--parts`
  picks `config`, `auth`, `state`.

## Recovery

```bash
nyaanchiver recovery status
nyaanchiver recovery restore nyaanchiver-20261207-120000-scheduled.zip --yes
nyaanchiver recovery fresh --yes
```

When `config.json` is empty, not valid JSON, or missing while the app's records are there (deleted with the daemon stopped), the daemon doesn't start on defaults: it waits on
its recovery page, which the web UI shows, and every other route answers 503 `RECOVERY_REQUIRED`.
`status` (`GET /recovery`) says why (file, line, column) and lists the backups that hold the
settings. `restore` (`POST /recovery`) puts one back, `fresh` starts with the defaults and leaves
the loop stopped until you save the settings and start it. Either way the broken file is kept as
`config.json.broken-<time>`. Outside recovery both are refused with `NOT_IN_RECOVERY`.

## Update

```bash
nyaanchiver update
nyaanchiver --json update
nyaanchiver update install --yes
nyaanchiver update install --version v0.3.0-rc.1 --yes
nyaanchiver update settings --channel auto
nyaanchiver update settings --channel stable --auto-update=false
```

`update` (`GET /update`) says what is installed, the newest release on the update channel and its
release notes, the channel (automatic follows the installed version: pre-release on an rc), whether
auto-update is on, whether this install can update itself and, when it can't, what to do instead
(Docker: `docker compose pull`, then `up -d`; Windows: the new `.exe`; an install made without the
updater: the `install.sh` command that adds it). Then the state (`idle`, `requested`, `running`,
`done`, `failed`) and the last update's result; the tail of its output with `--verbose`, or when it
failed.

`update install` (`POST /update`) asks the built-in updater for a release: the newest on the
channel, or `--version`. The daemon never replaces its own binary: the updater installed next to it
(`nyaanchiver-update.path`, on a Linux install made by `install.sh`) runs that release's own
`install.sh` and restarts the app, which backs up first on the new version's first start. It answers
at once; follow it with `update`. Refused with `UPDATE_UNSUPPORTED` (why, and what to do),
`NO_UPDATE_KNOWN` (no newer release known: the check is off or hasn't run; give `--version`),
`NOT_NEWER` (never a downgrade), `UPDATE_RUNNING`, or `INVALID_VERSION` (not `vX.Y.Z` or
`vX.Y.Z-rc.N`). Needs `--yes`: the app restarts.

`update settings` (`PUT /config/updates`) changes only the flags given: `--channel` (`auto`,
`stable`, `pre-release`) and `--auto-update` (`--auto-update=false` turns it off). The same fields
as `config set update_channel` and `config set auto_update`, without the full config save's checks.
A changed channel checks for updates at once.

## Logs

```bash
nyaanchiver logs
nyaanchiver logs --lines 100
nyaanchiver logs --level error
nyaanchiver logs --search "nyaa"
NO_COLOR=1 nyaanchiver logs
nyaanchiver logs files
nyaanchiver logs --file daemon-2026-12-08T14-03-11.512.log.gz --level warn
nyaanchiver logs export
nyaanchiver logs export --since 24h --output /tmp/aad-logs.zip
nyaanchiver logs export --no-titles
```

`logs` reads the daemon log file (last 1000 lines by default). `logs files` lists the log files,
`daemon.log` first, then the older ones the log rotated out (compressed), newest first, with when
each ended; `logs --file NAME` reads one of them, with the same `--lines`, `--level` and `--search`.
`logs export` writes every log,
redacted (passwords, keys, webhook URLs, account names), into one zip to hand over when looking
for a bug: the bug report, `daemon.log` with its rotated files, the crash files and, with titles
kept, the qBittorrent, browser and service journal logs. `README.txt` inside lists what is in it and
what is missing. Search `daemon.log` for one `check_id`, `search_id` or `request_id` to follow one
bug. Turn on debug lines first with `config set log_level debug` (no restart needed); back with
`config set log_level ""`.

Both read the data folder on this machine, with the daemon running or not. On a system install
(`install.sh --system`, the LXC) the daemon runs as its own user: run as root, they read that
user's folder. `NYAANCHIVER_DATA_DIR` points them at any other. With no data folder here, `logs`,
`logs files` and `logs export` ask the daemon at `NYAANCHIVER_API_ENDPOINT` instead.

## Report

```bash
nyaanchiver report
nyaanchiver report --output /tmp/aad-report.txt
nyaanchiver --json report --no-titles --error "…" --context "…" --anime 154587
nyaanchiver report crash-ack
```

Reads the data dir on disk (the system service's when run as root, as `logs` does). The daemon may
be dead. With titles kept, the bundle ends with the newest lines of the qBittorrent and browser logs
and, where it can read it (root), the service journal. `--json` prints `{bundle, environment}`.
`crash-ack` archives `crash-pending.log`; `/status` then clears `pending_crash_at` on the next poll.

## Notifications

```bash
nyaanchiver notifications test discord
nyaanchiver notifications preview discord
nyaanchiver notifications get --json > notifications.json
nyaanchiver notifications set notifications.json
```

`test` fires a test payload at the webhook named in config. `preview` renders the same sample payload
(method, URL, headers, body) and sends nothing — check a template before it reaches the service.
`get` prints the webhooks and the batch window; `set <file|->` saves them from JSON and nothing else
(`PUT /config/notifications`); a key the file leaves out keeps its saved value, as the Notifications page does. The output of `get` holds the
webhooks' URLs and headers, which can carry tokens.

## Destructive flags

These require `--yes`. Optional flags map 1:1 onto API query params (the param named in parentheses when it differs); absent means `false`:

| Command | Extra flags |
|---|---|
| `animes remove` | `--delete-episodes` (`delete_files`) `--blacklist` |
| `animes redownload` | |
| `animes find-again` | `--episode` (one episode instead of the whole anime) |
| `animes delete` | |
| `animes replace` | `--magnet` (required) |
| `animes replace-episode` | `--magnet` (required) |
| `books remove` | |
| `auth api-key --regenerate` | |
| `backup restore-settings` | |
| `backup restore` | `--parts` |
| `recovery restore` | |
| `recovery fresh` | |
| `torrents delete` | `--keep-data` `--block` |
| `update install` | `--version` (in the body; default the newest on the channel) |
| `library adopt` | |

## Examples

```bash
nyaanchiver start
nyaanchiver config set anilist_usernames myusername
nyaanchiver config set completed_anime_path /path/to/library
nyaanchiver loop start
nyaanchiver --json animes
nyaanchiver animes search "sousou no frieren"
nyaanchiver animes add 154587
nyaanchiver check
nyaanchiver logs --level warn -q retry
```

## Troubleshooting

**Command not found.** Install it on `PATH` (`~/.local/bin/` on Linux).

**`DAEMON_UNREACHABLE`.** `nyaanchiver start`, then retry. `report` still works.

**`CONFIRMATION_REQUIRED`.** Pass `--yes` (and the optional flags listed in the message).

## See also

- [WebUI Guide](webui.md)
- [Development Guide](development.md)
