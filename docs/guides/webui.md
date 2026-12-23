# WebUI Guide

This guide covers the Nyaanchiver web interface.

## Overview

The WebUI is a Svelte single-page app embedded directly in the daemon binary — no separate installation or server needed. It uses hash-based routing, so URLs look like `http://localhost:8091/#/status`.

Each page's buttons (Save, Check now, Download this, …) sit in a bar pinned to the top of the page,
so they stay in reach however far down you scroll. Leaving Configuration, Priorities or
Notifications with unsaved changes asks first: **Save** saves them and goes on (if the save fails,
you stay to fix it), **Exit anyway** leaves without them, and Escape stays on the page.

## Accessing the WebUI

After starting the daemon, open **http://localhost:8091** in your browser.

### Signing in

The app has a login. The first visit asks you to **create the account**: a username and a password
(at least 8 characters). From another machine, or with the app in Docker, it also asks for the
**setup code** printed in the daemon's log, on the line that starts with "No login account yet"
(`docker logs <container>`, `journalctl -u nyaanchiver`), so nobody else on the network can make the
account first. After that, every visit signs in; a sign-in lasts 30 days.

The **Account** page (`/account`, under More) shows who is signed in and signs out, changes the
password (which signs every other browser out), shows and replaces the **API key** the CLI and
scripts send, and sets **who must sign in**: everyone (the default), or everyone but a browser on
the daemon's own machine opened at `localhost` or `127.0.0.1`.

Forgot the password? On the daemon's machine, run `nyaanchiver auth password` as the daemon's user
or root: the CLI reads the API key there and needs no password.

## Pages

### Status (`/` or `/status`)

The main dashboard:

- **Daemon card** — current status (stopped/running/checking), last check time, next check countdown, and Start/Stop/Force-check controls
- **Library card** — total anime and episode counts
- **Disk card** — with several download folders, one line per folder: its name and free space, red when it can't take a new torrent. Otherwise free/total space on the library's filesystem (`completed_anime_path`, where torrents also download), with a warning color when space is low
- **Nyaa sweep & search queue** — when the app last read Nyaa's uploads (how many, in how many requests) and when it reads them next, with **Sweep now**; how many anime wait for an online search, how much of the search budget is left this day (or week, month, year), when the next search runs (and whether it is outside the search hours), and the first five waiting, each with what it searches for (an episode count, new, openings and endings, or a book): an anime opens its page, a book title has no page yet. See [Torrent Search](options.md#when-to-look)
- **Recently downloaded** — a horizontal shelf of the animes with episodes downloaded in the last `recent_shelf_days` (3 by default, Downloads settings; 0 turns it off) that you haven't watched yet, newest first, at most 12. Each card shows the cover, a NEW badge, the title, the episodes ("Episode 5", "Episodes 1–3, 5", "1–12 · pack") and how long ago, and opens the anime. Watching the episodes takes the card off; opening it doesn't. With the user filter on, it follows the picked accounts' progress, like the table. Absent when there is nothing
- **Last check** — the problems and limits of the last check pass; each row opens its anime
- **Monitored animes** — searchable table of tracked anime (progress, last download, blacklist status). Type is a radio (Airing / Finished / Standalone / Blacklist, or All); Unwatched is an independent toggle so Finished+Unwatched is the binge queue. Counts follow search + Unwatched. With two or more list accounts there is also a **user** filter: a multi-select; an anime counts for an account when that account has it in one of the download statuses; several accounts are OR, and the progress, Unwatched and every count then follow the selected accounts' own progress instead of the slowest account's. Active filters persist in the querystring (`q`, `unwatched=1`, `type`, `account=<anilist|mal>:<user>`; an account no longer configured is dropped from it with a notice, and the username's case doesn't matter). When an account's list couldn't be fetched, picking it shows a notice saying so instead of an empty list; the X next to `N of M` clears them all. With two download queues or more, each row says which queue the anime searches in (**Queue Default**, **Queue <name>**). Click a row to open its detail page

Status changes push over WebSocket, so the page updates live without a refresh.

### Anime Detail (`/status/:id`)

Per-anime episode list, opened by clicking an anime on the Status page:

- **On lists** — every configured account that has the anime on its list, in any status, with its own status, progress (`ep 7/12`) and score in that account's own format (`85/100`, `8.5/10`, `★ 4/5`, a face for AniList's 3-point scale; MAL is always `x/10`), avatar and a link to the account's list
- Episode table (episode number, Anilist watch status, downloaded state)
- **Download queue** (once you have two queues or more): the queue the anime searches in and ranks
  with; changing it saves at once
- **Creditless openings and endings**: the anime's openings and endings without credits (NCOP/NCED;
  never menus or promotional videos), taken from whatever Nyaa torrent carries them, downloading
  only those files of it into the series' `Extras` folder. **Download them** follows the queue
  (the option says whether that is on) or is set on or off for this anime alone, and saves at once.
  With it on, the search queue looks for them once the anime has finished airing and its episodes
  are downloaded, and again every week while it finds none; the panel says when it looks next.
  **Get OP/ED** searches now, whatever the setting. The panel names the release taken and its file
  count. The button is greyed out once they are taken (and their torrent is still there), or when a
  downloaded pack already holds them. The ones the search queue took are deleted with the anime's
  last episode (a blacklisted anime keeps them); the ones **Get OP/ED** took are yours, like any
  manual download, and stay until you delete their torrent
- Header **Replace torrent** opens the [torrent picker](#torrent-picker) (`/status/:id/torrents`)
- An episode's **Choose torrent** (in its row menu) opens the same picker on that one episode's
  releases (`/status/:id/episodes/:n/torrents`), all of them, since a hand pick ignores the size and
  seeder limits; downloading one first asks, then replaces the episode if it was downloaded
- Header **Delete**: an anime you added by hand is removed from the app, its downloaded files with
  it unless you untick **Delete downloaded files**. An anime from a list can't be removed (the list
  would bring it back): the dialog names the account and offers **Delete downloaded files** (they
  won't download again) and **Blacklist it**, ticked by default. Blacklisting stops checking and
  downloading the anime and pauses its unfinished downloads; its files stay. A blacklisted anime
  shows **Blacklisted** here and on the Status page, with **Remove from blacklist** in the header
- Per-episode actions: download, delete, re-download, replace with a manual magnet link (the
  per-episode modal stays here), and **Find again** on a downloaded episode
- **Find again** (header, and in a downloaded episode's ⋯ menu) searches Nyaa now and takes the best
  release by the anime's ranking, filters and limits, like a check: an episode already on it is left alone;
  one on another release gets the new one, and the old torrent and its files stay until the new one
  is downloaded, then go (and come back if it fails). From the header it covers every aired episode
  in one search, missing ones included (not blocked ones, nor ones Shoko already has). It asks first.
  "Already the best release" means a different result needs different priorities. A best release
  over the Ask First size doesn't download: the toast says so, a missing episode's release waits in
  To review right away, and for a replacement **Choose torrent** takes it by hand
- **Get now** on an aired episode the app hasn't downloaded yet: the row says what it waits for
  (**Waiting for the sweep at** the next sweep's time, or **Waiting for the search queue**), and the
  button searches Nyaa now and downloads the best release the way a check would after the sweep,
  with your ranking, filters and limits (over the Ask First size it downloads nothing and holds
  the release in To review for your OK). The episode stays the app's own download (deleted after
  watching like any other, when that's on). **Download** is in the ⋯ menu for a copy that ignores
  the limits and is kept as yours
- **Torrents** — below the episode table, one card per torrent that brought the anime's episodes:
  the release name (linked to its Nyaa page), the episodes it covers, its group and size, its state
  (downloading, seeding, in the library without seeding, not in the client, removed), how it came
  (a check, a manual download, the picker, a pasted magnet, To review, Find again, Get now), when it
  was added and uploaded, the seeders when it was chosen, and chips for what its name says:
  resolution, source and service,
  codecs, audio and subtitle languages. A value the name doesn't state is assumed (Japanese audio,
  WEB-DL, and English subtitles for a release from Nyaa's English-translated category) and its chip
  is dashed with a "?". A release from the Raw or Non-English-translated category starts with a
  **Raw** or **Non-English-translated** chip and assumes no subtitles. A torrent added before release
  details were kept says so. **Keep Cards of Removed Torrents** (Downloads settings, on by default)
  keeps the card of a torrent that is gone, marked removed
- Bulk actions on selected episodes: download, delete, release (unpin from retry queue)
- File list of the torrent attached to an episode, when metadata is in

### Add anime (`/add`)

Search AniList and add a title as a **standalone** anime (tracked without being on any AniList
list). An AniList account is optional; this is the entry point for an install with none.

With more than one [download queue](#priorities-priorities), a **Queue** choice sits under the search: the
anime goes into that queue before its first search, here or from the picker.

Each card has two buttons. **Add** tracks the anime without searching Nyaa: the app matches it
against the uploads it read in the last days at once, and what they don't have waits for its turn
in the search queue (the Status page shows it). **Download now** searches Nyaa at once: it first
searches ranked whole-title torrents; an empty first search adds without opening the picker
(singles, or track-with-zero for an unreleased title), and a non-empty list, or Nyaa being down,
opens the [torrent picker](#torrent-picker).

A blacklisted anime says **Blacklisted** on its card. Adding it asks first: confirming takes it off
the blacklist and adds it.

<a id="torrent-picker"></a>

### Torrent picker (`/add/:id/torrents`, `/status/:id/torrents`)

Confirm or swap the ranked whole-title torrent before anything is saved. The header is the
anime (cover, title, format · episodes) plus a packs-only count line — this screen lists
packs, not singles. At most 8 rows; the first is the auto-pick. Selecting a row loads its Nyaa
description on demand (the other rows are not fetched). The query field is a labeled Nyaa `q`
with a Search button and is not saved.

After the packs that fit come the packs only the pack ceiling refuses (Max Batch Torrent Size, or the
anime's queue's own), greyed out with an **Above the size ceiling** chip and never recommended.
Picking one turns the button into **Download anyway**. When a check took no pack for that reason,
the anime's page says how many it found, with a **Download anyway…** link here.

A row whose name says it holds more than one season or the movies (`S01-05`, `Complete Series`,
`+ Movies`) carries a **Megapack** chip. When the selected torrent's videos belong to two entries
or more of the anime's franchise, the detail shows **What goes where**: each entry (season, movie,
OVA) with its format, year, the episodes found (`Episodes 1–26 of 26`) and their size, this anime
marked, and a fold with the files no entry takes and why.

The entries and the files have boxes: untick what you don't want and qBittorrent
never downloads it. A megapack starts with everything an entry takes ticked and the files no entry
takes unticked; any other pack starts with everything ticked. A line says how much downloads
(`Downloading 12 GB of 20 GB · 40 of 63 files`), and an episode of this anime whose files are all
unticked is not recorded as downloaded.

**Download this** sits in the list card and always posts the highlighted row. The magnet strip
below the grid has **Download magnet** for a pasted URI; a paste does not override the list
button. Add returns to Add; Replace returns to the anime page. Cancel saves nothing. From the
anime page (Replace torrent), both buttons first ask: every downloaded episode of the anime is
deleted with its files (files handed to Shoko stay), then the torrent downloads in their place. The per-episode replace modal
stays on Anime Detail.

### Downloads (`/downloads`)

Live table of the app's torrents in qBittorrent, one section at a time: in Anime, the anime
torrents; in Books (**Book downloads**), the manga and light novel ones, grouped by title: progress, speeds, queue order, pause / resume /
announce / prioritize / delete (single or bulk). Expanding a row shows the files inside the
torrent. Each file has a box: untick files to stop downloading them, tick a
skipped one (**Not downloaded**) to get it, then **Save file choice**. Unticking asks first: a file
already downloaded is deleted (a finished one in Shoko's folders stays), and an episode left with no file loses its
record, so the app may fetch it from another torrent unless you tick **Don't download those
episodes automatically**.

### Books (`/books`)

The **Anime | Books** switch at the top right of every page swaps the navigation for the section's
own pages; it is remembered per browser, and a link to a book page picks Books by itself. Downloads,
Configuration and the More menu are shared. Books are off until Configuration → Books turns them on
(the Books page says so, with a link).

- **Books** lists the followed manga and light novels: those on your reading lists and those added
  by hand, with a search box and a Manga / Light novel filter. Each opens its page.
- **Add book** (`/books/add`) searches the manga, one-shots and light novels of AniList and Kitsu;
  **Follow** adds one by hand and opens its page. A series neither lists is followed by the name you
  searched, with **Follow as manga** or **Follow as light novel** under the results.
- A **title's page** (`/books/:id`) shows the volumes owned and missing, the last and next search,
  its own **Auto-download** and **Books folder**, the reading lists it is on, and its downloads with
  their progress. **Find releases** opens its releases, **Get now** searches it now and downloads its
  missing volumes, and **Stop following** removes a title added by hand (its files stay).
- **Releases** (`/books/:id/releases`) lists the title's releases on Nyaa's Literature; opening one
  reads its files, ticked as a download would take them (one format per volume). Untick what you
  don't want, then **Download**.
- **Daily scan** (`/books/daily`, linked from Books) shows what the last daily scan made of the
  sweep's English Literature uploads: each one **Taken**, **Skipped** or **Failed**, the title it
  went to (a link when you follow it, else **Follow**, which searches its missing volumes and takes its
  new ones from then on), and why. A title you follow is normally skipped here: it downloads on its own.
  The scan is off by default; its settings are in Configuration → Books
  ([Options Guide](options.md#daily-scan)).
- **Past scan** (`/books/past`, linked from Books and Daily scan) takes older English Literature
  uploads that are still seeded, most seeded first, with the daily scan's filters. Set the search
  words (optional), how many pages to read (75 releases each, up to 100), the fewest seeders and the
  size budget, then **Start past scan** at the top; **Stop** stops it after the release it is on.
  While it runs the page shows how far it got, each release it took or couldn't read, and its skips
  counted by reason. It is kept until the app restarts.

### Config (`/config`)

Daemon configuration, split by the **Anime | Books** switch: each section shows its own groups,
and the ones both use (Downloads, Torrent Client, General, Logs, Notifications) in both; a save
that misses a field in the other section's group moves there. Grouped into sections: Library, Lists (AniList and MyAnimeList usernames, Excluded Lists, and **Download Custom Lists**: an AniList custom list whose anime all download, whatever their status on AniList), Downloads, Books (the **Books folders**, books on, the reading lists followed, the searches, and the **Daily scan** with its filters: [Options Guide](options.md#books)), Torrent Client, Shoko, General (Check for Updates, **Update Channel** and **Update Automatically**, the **Updates** panel with **Update now**, First Steps, Keep Cards of Removed Torrents, the Recently Downloaded Shelf, Backups), Logs (**Download Logs**: every log, redacted, as a zip, everything on disk or the last 24 hours or 7 days, the same as the Logs page's Export; Log Level and how long logs are kept; and under them the **Log Viewer**, the Logs page's viewer: the live log or an older file) and Torrent Search (advanced). Torrent Search, under When to look, has **Download creditless openings and endings** (off by default): a finished anime's NCOP/NCED videos, once its episodes are downloaded, into its `Extras` folder; a queue (Priorities) and an anime (its page) can set their own. Torrent Search ends with **Nyaa Categories**, closed by default: English-translated (the default), Non-English-translated and Raw, tried in that order as a fallback (a later one only when the earlier ones found nothing), and Trusted uploaders only, each with a line on what it brings and what it costs ([Options Guide](options.md#nyaa-categories)). Covers paths, check interval, episode limits/retries, and download/delete rules. **Keep Found Files** (on by default, next to it in Library) keeps the files adopted through Found files out of every delete. Deleting watched episodes and by list status sits in Library under **Delete Downloads Automatically**: Delete Watched Episodes Automatically, Watched Episodes to Keep and List Statuses to Delete (the per-anime episode limit, which also deletes, stays in Downloads). While Delete Downloads Automatically is off (downloads kept forever) they are dimmed. The **Library Folder** is the only required setting: each torrent is written straight into the library (series and season folders) and seeds from there, and saving a folder the app can't write to is rejected. A library folder that goes missing once the app has used it (a drive that isn't mounted) is never created again on its own: checks stop until it is back, Status shows why (the folder's path under Technical details), and the Library folder is gone notification goes out once. Meanwhile no anime downloads (books go on): a download you start is refused with that reason before anything is deleted, and the search queue waits. Other settings still save meanwhile, and saving doesn't create the folder: creating it (the picker's **Create**) or picking another path starts a new, empty library there ([Options Guide](options.md#library-folder)). A **Browse…** button under the Library Folder, the incomplete folder and each download folder opens a folder picker of the machine the app runs on (in Docker or an LXC, the container's): go into a folder or up, then **Use this folder**; it warns when the app can't write there. The library's picker can also create a folder; the incomplete and download folders must already exist, so a drive that isn't mounted isn't filled through its empty mount point. An address typed without `http://` or `https://` (qBittorrent, Shoko, a webhook) gets one when you leave the field: `http://` for a local address (an IP, `localhost`, a name with no dot, `.local`/`.lan`, or one with a port), `https://` for a public name. The **Torrent Client** group is your own qBittorrent 5.0+, the app's only torrent client, with a line saying so: its WebUI address (empty = `http://127.0.0.1:8080`), login (user `admin` by default) or API key, category and an optional folder mapping, with a **Test connection** button (`POST /torrent-client/test`) that tries the values before they are saved: it says whether the API key or the password signed in, checks that qBittorrent sees the library (and the incomplete folder, when set, and each download folder), and shows qBittorrent's own download queue. **Let the app manage this qBittorrent's settings** (off by default) sets qBittorrent's download queue from Max Concurrent Downloads, turns off its ".!qB" extension and moves memory-mapped disk I/O to "Simple pread/pwrite" (after a qBittorrent restart); leave it off for a qBittorrent you also use for other things. **Download Folders** spreads torrents over several folders: a new torrent goes to its anime's folder (picked on its page, **Download folder**), else the folder its series already lives in, else the first folder in the list with room: each folder fills until its drive would keep less than its **Keep Free (GiB)** (empty = Min Free Disk Space), then the next one takes over. Move a folder up to make it the highest priority. Once the library is one of the folders, its row is marked **Library** and carries its path: the Library Folder field is replaced by a line naming that folder, and changing the row's path moves the library. When the low-disk alert has several folders, it speaks only when even the roomiest one runs low, and names it. The order only decides where new torrents go: what is already downloaded stays in its folder, and a new episode of a series still goes next to the series. Each folder must already exist. With an incomplete download folder, qBittorrent downloads there and moves the episode into the library itself. **Disable Seeding** means almost no upload: each torrent is held to an upload limit (16 KiB/s by default, set under it in Downloads) until its episode is in the library. The **Shoko** group starts with the sign-in; **Use Shoko** below it stays greyed out until you are signed in, and the rows that depend on it are dimmed while it is off. It signs in to a Shoko Server: the password is sent once, and only the key Shoko returns is kept. It then turns on **Use Shoko**: episodes already in your Shoko library are never searched for or downloaded, the anime page marks them **In Shoko** with the file's path (with a warning when Shoko can't reach the file right now; their Download button moves to the ⋯ menu), and a **Shoko** panel there says which Shoko series the anime matched. A partial match, where the series shares the MAL id but the episodes don't line up, is confirmed by hand with the series id and offset (the Shoko episode number of this anime's episode 1, minus 1); a clean match keeps those fields behind **Correct the match**, and **Not in Shoko** overrides a wrong match. The group also sets how often Shoko is read again, has a **Full resync** button (and **Read All of Shoko Again Every**, 30 days by default, for the one change Shoko 5 doesn't announce: a file unlinked from an episode; Shoko 6 announces it), and **Follow Shoko's Changes as They Happen** (on by default): a file added to an episode or deleted in Shoko shows up within seconds, and the group says whether it is connected. It connects within a second of signing in or saving; until it does the line says it is connecting, and it turns red only with the error of a failed connection. A pack chosen for your missing episodes downloads whole, so it also brings the episodes you have in Shoko: **Download Full Megapacks** (on by default, for the whole list) records them as the app's own, so they show as downloaded and follow the usual rules; off, they are removed: never downloaded, or deleted once the pack finishes, and the pack keeps seeding the rest. The anime page's Shoko panel chooses for one anime (Default, Download them, Remove them). The group also lists **Shoko's import folders** as Shoko reads them; the app never manages them. When Shoko or this app runs in Docker, the **Shoko Path Map** says where this app sees each folder. Each download folder then says **In Shoko** (with Shoko's folder) or **Not in Shoko**, checked when you save, and Download Folders offers Shoko's folders this app doesn't download into yet: one click adds it, path translated and editable (with an empty list the Library Folder stays a download folder after it); Save keeps it. Other folders take what you download outside Shoko. When a download finishes in a folder in Shoko, the app asks Shoko to import it at once and the torrent keeps seeding; a torrent whose files Shoko moved leaves the client. On the anime page such an episode says **Waiting for Shoko** until Shoko has it, then **In Shoko**; deleting it there removes only the app's record, never the file. A change to the qBittorrent settings applies on the next check, with no restart. The password and key are never shown again once saved. See [Config Reference](../agents/config.md) for the full field list and defaults.

If required config is missing, the daemon opens this page automatically with a `?missingConfig=true` banner.

**Updating the app.** When the daily check finds a newer release on the update channel, a badge
(`v1.1.0 available`) shows next to the version, at the bottom of the side rail (in the **More** menu
on a phone). It opens the update dialog: the installed version, the newest one with a link to its
release notes, the **Update Channel** (Automatic follows the version you run: release candidates
while you run one, stable releases otherwise; or Stable releases only, or Pre-releases too) and
**Update Automatically**, which save as soon as you change them, and **Update now**. Configuration →
General has the same two settings (saved with Save) and the same **Updates** panel; there **Update
now** waits until the page's changes are saved, since the page reloads after the update. **Update
now** asks first, naming the version, linking its release notes and saying that the new version
backs up your settings, login and records on its first start. Then it shows the progress: asked,
installing, restarting while the app is away; once the app answers on the new version the page
reloads by itself (unless a page holds unsaved changes: then a **Reload now** button). A request
nothing picks up within a minute says how to check the updater on the server. A failed update shows
the installer's message and the tail of its output. Updating from the app works on a Linux install
made by `install.sh` (`install-lxc.sh` included); elsewhere the panel says what to do instead (Docker:
`docker compose pull`, then `docker compose up -d`; Windows: the new `.exe`; an install made before the
updater existed: the install command that adds it). The app never replaces its own files: it hands
the version to the updater installed next to it, which runs that release's own installer
([decisions/280](../agents/decisions/280-the-daemon-never-replaces-its-own-binary-it-writes.md)).

### To review (`/review`)

Its own entry in the sidebar, with a count badge. Two kinds of release wait here, each with its
anime; an anime's page lists its own. A release whose name is one word off the anime's title is
never downloaded on its own: **Accept** downloads it and keeps its title as a name of the anime,
**Reject** takes it off the list (remembering the release, its title, both or neither). A **large
download** matched outright but is over the Ask First size: its episodes wait for your answer.
**Download** starts it; **Skip** leaves it out for good and lets the next release for those episodes
go.

### Found files (`/found`)

Its own entry in the sidebar (in **More** on a phone). For anime you downloaded elsewhere, even
renamed and in renamed folders: type a folder (any folder qBittorrent can see) and **Scan**. Each
video file is listed with the anime guessed from its name or its folders' names (with Shoko on, the
anime Shoko recognized the file as, when its series maps to one AniList anime), then matched to the
Nyaa torrent it came from by its exact size and bytes, never by name. A matched file is **Adopted**
where it is: its episodes are recorded and qBittorrent seeds it; nothing is moved, and the torrent's
files you don't have are not downloaded (so packs over the size ceiling, dead torrents and releases
on the Block list count too, and adopting one never asks first). Matching uses the search queue's budget after your
episodes' searches, one search per anime, plus one per further Nyaa category while none of the
torrents found so far matches its files, so a big folder takes hours. A file scanned later (the
same folder again, or another one) is checked against every torrent its anime's search found, with
no new search, and when its episode is one that search didn't look for, that episode is searched too,
one search per category already searched. The filter chips count each state. **Anime unknown**
and **No torrent matched** take **Set anime** (an AniList id, for the whole folder by default) and
**Name torrent** (a Nyaa id or address); **Not adopted** says why (qBittorrent can't see the folder,
the torrent is already in qBittorrent, the app has those episodes already) and has **Retry**.
**Forget** takes a file off the list and never touches it. Adopted files are never deleted by the
app while **Keep Found Files** is on (Config, Library).

### Blacklist (`/blacklist`)

Its own entry in the sidebar (in **More** on a phone). Lists the anime on the app's blacklist,
newest first, with when they were blacklisted, how many downloaded episodes the app still has and
how many downloads the blacklist paused. **Remove from blacklist** takes one off: the app checks and
downloads it again from the next check and resumes the downloads the blacklist paused. Anime in an
AniList list named in Excluded Lists are not listed here; that list is changed on AniList.

### Priorities (`/priorities`)

Reorderable lists that drive torrent ranking during search. **Every release** holds the shared lists: resolutions, the order of the source families (BD, WEB, DVD & TV) and the ignore list (**Block list**). **Family rankings** has a button per family; each family has its own criteria order, audio language list (dual, en, ja), sources, fansub groups, codecs and audio list, and ranks the releases of its family the same way for episodes, packs and movies. A release is compared by uncensored, then resolution, then its family's place, then its family's own ranking. See [Options](options.md#the-ranking-lists) and the [Config Reference](../agents/config.md#fields) for what each list does.

**Download queues** sit at the top. The app starts with one, Default, which holds every anime you
haven't put in another queue (those from your AniList and MyAnimeList lists included). Add a queue
by name: it starts with a copy of the default ranking. The order is the search order: each check
searches every anime of the first queue, then the second, and so on, so a later queue waits for
the earlier ones. Downloads don't wait: they share Max Concurrent Downloads and start as slots free
up, whatever their queue. Rename, move up or down, or delete a queue (its anime go back to
Default; Default can't be deleted). Click a queue to open its criteria below the list, and click
it again (or **Close**) to close them; with a single queue its criteria are open from the start.
Tick queues, or **Select all queues**, to change them together: a highlighted line says how many
queues each change reaches, a change to a list gives that list to every queue ticked, the lists you
leave alone stay each queue's own, and a list that isn't the same in all of them says so (the first
queue's is shown). A queue with changes not saved yet says **Unsaved**, and Save saves every queue
you changed. The ignore list (**Block list**) is one list shared by all queues: it shows only when
Default is being edited, always Default's own, and a change to it changes that one list. A preset
(**I prefer compatibility**, **I prefer smaller files**) reorders each ticked queue's own codec
list. With more than one queue, a closed **Nyaa categories** block in a queue's criteria says
which categories it searches: the global ones (set in Configuration under Torrent Search) until
**Its own Nyaa categories** is turned on, which gives the queues being edited their own set (a
"Raws" queue, say). Default always follows the global setting. Under it, **Airing episodes right
away** gives the queues being edited their own choice of taking a new airing episode from Nyaa's
RSS feed at once (on), waiting for the daily sweep (off), or following the global setting. **Its
own limits** gives them their own episode and pack ceilings and seeders floor: an empty field
follows the global value (shown in it), `0` turns that limit off for the queue. An anime is put in a queue on
RSS feed at once (on), waiting for the daily sweep (off), or following the global setting.
**Creditless openings and endings** does the same for taking a finished anime's NCOP/NCED videos
(on, off, or the global setting). An anime is put in a queue on
the Add screen or on its page (**Download queue**).

### Lists (`/lists`)

In **More**. The lists made in the app, which the filters apply to. Add a list by name; on its
card, add sources (an account's status list, an AniList custom list, or the anime added by hand),
anime picked one by one and exceptions (type an anime's name or its AniList id). A source whose
status is not in Download Statuses says it holds nothing, since the app never fetches it. **Holds
now** lists the anime the list holds as the last check read each account; every change saves at
once. Rename keeps the list's id; Delete asks first and touches no anime.

### Filters (`/filters`)

In **More**. Each filter is a card: its name, **On**, its **Priority** (higher wins), the lists it
applies to, its kinds (episodes, packs, movies; none ticked is all three), its "when the name
doesn't say" mode (the default is in Configuration, Torrent Search), and its fields in closed groups
— Quality, Audio and subtitles, Release, Limits — each with **Match** and **Except** (type a value and
press Enter; Except wins), and **any**/**all** for the fields a release holds several of. **Save**
saves the card; a card with changes says **Unsaved**. A filter on no list applies to nothing. In the
torrent pickers each release shows the filter that takes it (**Filter: …**) or, when the anime has
filters and none takes it, **No filter takes it (field)**, last and still selectable. An anime's page
says which lists hold it and which filters apply, best first.

### Notifications (`/notifications`)

Webhook configuration: add/edit/remove webhook presets (name, URL, method, headers, body template), pick which events trigger each one, grouped as Episodes (new episode, download failed, download completed, episode deleted), Library (an anime hit the episode limit, an episode has not downloaded for two days, a finished anime is all in the library, the next episode has waited 30 days to be watched, a weekly digest of watched files still on disk) and System (the library folder vanished, the daemon crashed, checks keep failing, a new version is out, the disk is almost full or full), narrow it to **which animes** (the animes on some accounts' lists, as the last check read them, and/or the standalone ones — nothing checked means every anime; an anime none of the lists holds still goes to every filtered webhook), and send a test request (the test ignores the anime filter). Presets include the usual notification services plus **Jellyfin** and **Plex** — those two fire a library scan on `download_completed` and `episode_deleted` instead of a message (fill in the URL, the token and, for Plex, the library section id). Template variables like `{{title}}`/`{{message}}` are documented in [Config Reference](../agents/config.md#webhook-template-variables).

### Logs (`/logs`)

Real-time daemon logs over WebSocket:

- **Log file**: the live log (`daemon.log`), or an older file the log rotated out (compressed on
  disk), each with when it ended and its size. An older file doesn't change, so its live reload is
  off. The same viewer sits in Configuration → Logs
- Line count and level filter (all/debug/info/warn/error), text search
- Autoscroll and live-tail toggles, copy-to-clipboard
- Manual reload button
- **Export**: downloads every log, redacted, as a zip (everything on disk, the last 24 hours or the
  last 7 days) to hand over when looking for a bug. Configuration → Logs has the same download.
  Debug lines come from Configuration → Logs → Log Level, which applies without a restart

### Backups (`/backups`)

Under More. The schedule (Configuration → General sets it), every backup with its date, why it was
made, its version and size, and what it holds. **Back up now** makes one; **Download** saves its zip
(to keep it elsewhere or move the app); **Restore settings** puts its settings back while the app
runs, after a backup of what is there. Restoring the login or the records needs the daemon stopped:
`nyaanchiver backup restore <name>` on its machine.

### When the settings file is broken

If `config.json` is empty or not valid JSON, the app doesn't start on default settings. It shows a
page that says where the file is broken (line and column) and lists the backups that hold the
settings: **Restore this one**, or **Start fresh** with the defaults (the loop then stays stopped
until you save the settings and start it). Either way the broken file is kept as
`config.json.broken-<time>`.

### Account (`/account`)

The login's settings: sign out, the password, the API key, who must sign in. See
[Signing in](#signing-in).

### Report (`/report`)

Builds a redacted diagnostics bundle (environment, config, log, optional crash file) to attach to
a GitHub issue. Consent is the act of attaching the file; there is no backend. The tray menu and
the crash banner on Status also land here. See [decisions/102](../agents/decisions/102-the-bug-report-has-no-backend-consent-is-the-act.md).

## Troubleshooting

**Blank page / WebUI not loading**
- Confirm the daemon is running and reachable at `http://localhost:8091/api/v1/status`
- Check the browser console for errors
- Hard refresh (`Ctrl/Cmd + Shift + R`) if styling looks broken — usually a stale cached bundle

**Status/logs not updating live**
- Check the WebSocket connection isn't blocked by a firewall or proxy
- The app reconnects on its own, trying at least every 30 seconds; **Reconnect** on the Downloads
  banner, opening Status, Downloads or the in-app browser, or refreshing the page tries at once

## See Also

- [CLI Guide](cli.md) — command-line equivalent for most of these actions
- [Options Guide](options.md) — every option with an example of using it, and what is planned
- [Config Reference](../agents/config.md) — full config field reference
