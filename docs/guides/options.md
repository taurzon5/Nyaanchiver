# Options Guide

Every option in Nyaanchiver, each with an example of when you would change it. Options
are named the way the web UI labels them, followed by their `config.json` key and the CLI line
that sets them.

The guide has two parts:

- [In the app today](#in-the-app-today): what you can set now.
- [Planned (designed, not built)](#planned-designed-not-built): designed but not in the app yet.
  Don't look for these settings: they don't exist.

This guide is for using the app. For types, validation rules and the reasons behind them, see the
[Config Reference](../agents/config.md).

## How to change an option

All three ways write the same file:

- **Web UI.** The Config page (`#/config`), the Priorities page and the Notifications page. Each
  has its own Save button.
- **CLI.** `nyaanchiver config set <key> <value>`; `config get` prints every key. A list
  takes comma-separated values (`a,b`) or JSON (`'["a","b"]'`); a list of objects takes JSON. A
  dotted key changes one field inside an object and keeps the rest:
  `config set priorities.fansubs subsplease,erai-raws`. Full syntax: [CLI Guide](cli.md).
- **By hand.** `config.json` lives in the data folder: `~/.nyaanchiver/` on Linux and
  macOS, `%APPDATA%\.nyaanchiver\` on Windows, `/app/data/.nyaanchiver/` in
  Docker. Nothing checks a hand edit, so prefer the two above. A file that isn't valid JSON (a
  trailing comma, a missing quote) or is empty stops the app from starting, and the error in its
  log (`journalctl`, `docker logs`, `daemon.log`) names the line and column to fix. The app never
  writes over it.

A key missing from `config.json` takes its default.

### Two things to know first

**Downloads are kept forever by default.** Downloads are written straight into the
[library](#library-folder) with [Delete Downloads Automatically](#delete-downloads-automatically)
off. In that setup watched or dropped episodes are never deleted: the watched-episode cleanup, List
Statuses to Delete and the episode limit are dimmed and don't touch downloads. Turn on Delete
Downloads Automatically if you want watched episodes cleaned up.

**Downloads go through your own qBittorrent.** The app ships no torrent client: it drives a
qBittorrent 5.0 or later through its WebUI ([Torrent Client](#torrent-client)), which must see the
library at the same path as the app, or through [Folder Mapping](#folder-mapping).

## In the app today

The Config page groups its options like this part does: Library, Lists, Downloads, Torrent Client,
Shoko, General and Torrent Search (advanced). The Priorities page, the Notifications page, the
anime page, Docker and environment variables follow.

### Library

#### Library Folder

`completed_anime_path` · default `~/Animes` · the only required setting

Your media-server library. qBittorrent writes each torrent straight into it, in its final place,
and seeds it from there: no second copy and no hardlinks, so it also works on drives without
hardlink support (exFAT, some network shares).

| Torrent | Goes to |
|---|---|
| One episode | `<Library>/<Series>/Season 02/<file>` |
| A movie | `<Library>/<Series>/Specials/<file>` |
| A pack | `<Library>/<Series>/<the torrent's own folders>` |

`<Series>` is the first season's title, so every season of a show lands in one folder. With
[Download Folders](#download-folders) set, new torrents go to the library only if it is in that
list, and its path is then edited there.

Example: your library is on a second drive.

```bash
nyaanchiver config set completed_anime_path /mnt/media/Anime
```

Pick a folder inside the drive, not its mount point. If the drive isn't mounted, the app does not
create the library again on the system disk: checks stop until the folder is back, Status says so,
and the **Library folder is gone** notification goes out once. No anime downloads meanwhile: a
download you start (Download, Redownload, Replace, Find again, Get now, Download now, Accept,
Get OP/ED, Redownload missing files) is refused with the reason, before anything is deleted, and
the search queue waits without spending its searches (books, which have their own folders, go on).
The same goes for a library the app can't write to. Mount the drive and checks and downloads go on
as before. You can still change and save other settings while the drive is away: saving them
doesn't create the library. If the folder is gone for good, create it (the Library Folder's
**Browse…** picker: type a **New folder name**, then **Create**; `nyaanchiver folders create PATH`;
or by hand), or set
the Library Folder to another path: the app starts a new, empty library there, and the torrents
that wrote to the old one stop with their files missing. Saving the same Library Folder again
doesn't create it. On a first run the app creates the folder itself.

A file you delete by hand (from Jellyfin, a file manager) is not downloaded again on its own: its
row on the Downloads page says **File not found**. **Redownload missing files**, above that list,
fetches it again into the same place.

```bash
nyaanchiver torrents redownload-missing
```

#### Rename Files to a Standard Format (Useful for Plex/Jellyfin)

`rename_files_for_jellyfin` · default off

Names each downloaded episode `Series - S02E05.mkv` inside its series and season folders; packs
and movies keep the names they came with.

Example: Jellyfin keeps matching episodes to the wrong numbers.

```bash
nyaanchiver config set rename_files_for_jellyfin true
```

#### Number Split Seasons Continuously

`episode_numbering` · `season` (default, the switch on) or `entry`

Shown with renaming on. Some seasons come as two AniList entries (Part 1 and
Part 2), each numbered from 1. On, Part 2's first episode becomes `S02E13`, the way TVDB and TMDB
number it. Off keeps AniList's numbers and adds a part tag: `S02E01 (Part 2)`.

Example: your media server uses AniList's numbering, not TVDB's.

```bash
nyaanchiver config set episode_numbering entry
```

#### Delete Downloads Automatically

`auto_delete_downloads` · default off

**Off** keeps every download forever and keeps seeding it: watched or dropped episodes are never
deleted, and the [episode limit](#limit-episodes-per-anime) is ignored. **On** applies the three
settings below and the episode limit, and deleting a file also stops seeding it. Deleting by hand
works either way. An install upgraded from the old hardlink mode starts with it on, so it keeps the
deletion rules it had.

Example: your disk is small and you want watched episodes gone.

```bash
nyaanchiver config set auto_delete_downloads true
```

#### Keep Found Files

`keep_found_files` · default on

The files the app adopted from disk through **Found files** (anime you downloaded elsewhere,
matched to their Nyaa torrent) are yours: while this is on, nothing the app does deletes them — not
watched-episode cleanup, a removal, Find again or trimming a pack; removing their torrent only stops
seeding. Off, they follow the same rules as the app's own downloads.

Example: you want the app to clean up your old downloads like the rest.

```bash
nyaanchiver config set keep_found_files false
```

#### Delete Watched Episodes Automatically

`delete_watched_episodes` · default on

Deletes the episodes you've watched, keeping the last few (next option), and the episodes of
anime that left your lists. Dimmed, and without effect on new downloads, while downloads are kept
forever.

Example: you rewatch shows and want to keep everything.

```bash
nyaanchiver config set delete_watched_episodes false
```

#### Watched Episodes to Keep

`watched_episodes_to_keep` · default `2`

How many of your last watched episodes stay, in case you marked one by mistake or want to rewatch.
`0` deletes every watched episode.

Example: keep the last five.

```bash
nyaanchiver config set watched_episodes_to_keep 5
```

#### List Statuses to Delete

`delete_statuses` · default none · `CURRENT`, `REPEATING`, `PLANNING`, `PAUSED`, `DROPPED`,
`COMPLETED`

An anime moved to one of these list statuses has its downloaded episodes deleted. With several
accounts, **every** account that has the anime must have it in one of these statuses (not
necessarily the same one). This is the opposite of downloading, where one account is enough.

Example: dropping a show should free its space.

```bash
nyaanchiver config set delete_statuses DROPPED
```

#### Hide Unfinished Files

`incomplete_files` · `part` (default, the switch on) or `in_place`

On, a file is written as `name.part` while it downloads and gets its real name
when the torrent finishes, so the media server never picks up a half-downloaded episode. Off
writes the real name from the start. No effect while an
[Incomplete Downloads Folder](#incomplete-downloads-folder) is set.

Example: another tool watches the folder and needs the final names from the start.

```bash
nyaanchiver config set incomplete_files in_place
```

#### Incomplete Downloads Folder

`incomplete_path` · default empty (off)

Torrents download here and move into the library when they finish, so the library disk takes one
sequential write per file. Use a folder on an SSD or NVMe drive, especially with a USB or SMR hard
disk library. The folder must already exist, sit inside the drive (not its mount point) and be
outside the library. It is qBittorrent's download folder for the app's torrents, and qBittorrent
moves the finished files into the library itself.

Example: the library is on a slow USB disk and you have an NVMe drive.

```bash
nyaanchiver config set incomplete_path /mnt/nvme/aad-incomplete
```

#### Min Free Space for Incomplete Folder

`incomplete_min_free_disk_gb` · default `10` (GiB)

Like [Min Free Disk Space](#min-free-disk-space), for the incomplete folder's drive. Only checked
when that folder is on another drive than the library. `0` turns it off.

Example: the NVMe drive also holds your system and must keep 50 GiB free.

```bash
nyaanchiver config set incomplete_min_free_disk_gb 50
```

#### Download Folders

`download_roots` · default empty (the Library Folder alone)

Several folders to download into, each with a **Name**, a **Folder** and
**Keep Free (GiB)**. A new torrent goes to the anime's own folder (picked on its page,
[Download folder](#download-folder)), else the folder its series already lives in, else the first
folder in the list with room. Each folder fills until its drive would keep less than its Keep Free
(empty = Min Free Disk Space), then the next one takes over. The order only decides where new
torrents go: nothing already downloaded moves. Each folder must already exist.

Example: fill the SSD first, keeping 200 GiB free on it, then the hard disk.

```bash
nyaanchiver config set download_roots \
  '[{"name":"ssd","path":"/mnt/ssd/Anime","min_free_gb":200},{"name":"hdd","path":"/mnt/hdd/Anime"}]'
```

`config set download_roots` replaces the whole list, so name every folder, the library included if
it should stay one. With [Shoko](#shoko) on, each folder also says whether it is in Shoko.

#### Min Free Disk Space

`min_free_disk_gb` · default `10` (GiB)

Space kept free on the library drive, after what queued downloads still have to write. A new
torrent that would go below it is refused. `0` turns the floor off, but a torrent bigger than the
free space is still refused. It is also the Keep Free of every download folder that doesn't set
its own, and the disk alert warns at twice this value.

Example: the drive is shared with other media and must keep 100 GiB.

```bash
nyaanchiver config set min_free_disk_gb 100
```

#### Check Free Disk Space

`disk_check` · default `true`

The disk guard's switch. On, a new torrent must leave Min Free Disk Space (and each download
folder's Keep Free) after what queued downloads still have to write. Off, a download starts
whatever the free space: only a torrent bigger than all the free space is still refused, since it
would stall half-way. Independent of [Ask First](#ask-first-for-large-downloads): both, either or
neither can be on.

Example: the app shares a drive you manage yourself.

```bash
nyaanchiver config set disk_check false
```

### Lists

#### AniList Usernames

`anilist_usernames` · default none

The AniList accounts whose lists the app follows. Optional: you can also add anime one by one from
[Add anime](#adding-an-anime-by-hand). Several accounts work, for a household.

Example: you and your partner each have an account.

```bash
nyaanchiver config set anilist_usernames me,partner
```

#### MyAnimeList Usernames

`mal_usernames` · default none

MyAnimeList accounts to follow. The list must be public. The app reads only which anime, their
status and your progress; everything else still comes from AniList. Excluded Lists and Download
Custom Lists don't apply: MyAnimeList has no custom lists.

Example: your list is on MyAnimeList.

```bash
nyaanchiver config set mal_usernames mymaluser
```

#### Excluded Lists

`excluded_lists` · default none

AniList custom lists whose anime never download, whatever their status. It wins over everything
below. It is not the app's own [blacklist](#blacklist), which you manage in the app.

Example: you keep a custom list "Watching on Netflix" for shows you stream elsewhere.

```bash
nyaanchiver config set excluded_lists "Watching on Netflix"
```

#### Download Custom Lists

`download_custom_lists` · default none

Every anime in these AniList custom lists downloads, whatever its status on AniList: Planning,
Paused, Completed and Dropped too. Each entry is an account and a list name. An anime in an
Excluded List still stays out, and being in one of these lists keeps it safe from List Statuses
to Delete. Airing Statuses to Download still applies. AniList only.

Example: you collect finished shows in a custom list "To download" and keep them as Planning.

```bash
nyaanchiver config set download_custom_lists \
  '[{"account":"anilist:me","custom_list":"To download"}]'
```

#### List Statuses to Download

`download_statuses` · default `CURRENT`, `REPEATING` (Watching, Re-watching)

List statuses (AniList and MyAnimeList) whose anime download. The others are `PLANNING`, `PAUSED`,
`DROPPED` and `COMPLETED`. With several accounts, one account having the anime in one of these
statuses is enough.

Example: start downloading what you plan to watch.

```bash
nyaanchiver config set download_statuses CURRENT,REPEATING,PLANNING
```

#### Airing Statuses to Download

`download_media_statuses` · default `RELEASING`, `FINISHED` (Releasing, Finished)

The anime's own airing state, checked on top of the list status. The others are `CANCELLED` and
`HIATUS`. An empty list downloads nothing. An anime that already has a downloaded episode is
never hidden by this filter.

Example: you also want shows that were cancelled or are on hiatus.

```bash
nyaanchiver config set download_media_statuses RELEASING,FINISHED,CANCELLED,HIATUS
```

### Downloads

#### Check Interval

`check_interval` · default `10` (minutes)

Minutes between checks. Each check reads your lists and searches Nyaa for what's missing. **Check
now** on the Config page, or the CLI's `check`, runs one at once.

Example: check every half hour to make fewer requests.

```bash
nyaanchiver config set check_interval 30
```

#### Max Concurrent Downloads

`max_concurrent_downloads` · default `3`

How many unfinished torrents download at the same time; the others wait their turn in
qBittorrent's queue (shown as queued on the Downloads page). Seeding is never limited. `0` means no
limit. It applies only when
[the app manages qBittorrent's settings](#let-the-app-manage-this-qbittorrents-settings);
otherwise qBittorrent's own queue does.

Example: a slow connection, one torrent at a time.

```bash
nyaanchiver config set max_concurrent_downloads 1
```

#### Disable Seeding (No Upload)

`disable_seeding` · default off

Almost no upload: qBittorrent can't refuse uploads altogether, so each torrent is held to the
[upload limit](#upload-limit-with-qbittorrent) until its episode is in the library, then removed
from qBittorrent. Its files stay where they are: they are the library. Downloads may be slower,
since peers favor those who upload back.

Example: your network must not upload.

```bash
nyaanchiver config set disable_seeding true
```

#### Upload Limit with qBittorrent

`qbittorrent_disable_seeding_upload_kib` · default `16` (KiB/s)

Shown with Disable Seeding on. qBittorrent can't refuse uploads, so this is the
per-torrent upload limit while it downloads. The download's own requests go through it too: a
download runs at most a few hundred times this (16 KiB/s allows roughly 5 to 16 MB/s). At least
`1`.

Example: you can afford a little more upload for faster downloads.

```bash
nyaanchiver config set qbittorrent_disable_seeding_upload_kib 64
```

#### Limit Episodes per Anime

`max_episodes_per_anime` · default `0` (the switch off)

The switch, with **Max Episodes per Anime** under it. On, the app keeps at most that many
episodes of one anime at the same time, and a pack search covers only that many episodes ahead.
Off (`0`), every aired episode downloads, and a pack search covers all of them at once; the brakes
left are [Max Batch Torrent Size](#max-batch-torrent-size) and
[Min Free Disk Space](#min-free-disk-space). It never splits a pack: a pack is one torrent, so it
downloads whole. Greyed out while downloads are kept forever (Delete Downloads Automatically
off). The **Anime hit the episode limit** notification says when one is held back.

Example: a small disk, at most 6 episodes of each show (with Delete Downloads Automatically on).

```bash
nyaanchiver config set max_episodes_per_anime 6
```

### Books

Manga and light novels, followed apart from anime (`books_enabled`, off by default), with folders
of their own: **Books folders** at the top of this group (never the Library Folder or inside it).
Each folder can take **manga and light novels**, **manga only** or **light novels only**, and put
each series **in a Manga or Light Novels subfolder** (point the reader's library at that
subfolder) or, in a folder for one kind, **straight in the folder** (point it at the folder). New books go to the first folder
with room that takes their kind; a kind with no folder isn't downloaded, and the daily and past
scans say so. In `config.json` they are the `download_roots` of kind `books`, with `book_kinds` and
`layout`:

```bash
nyaanchiver config set download_roots '[{"name":"anime","path":"/mnt/anime"},{"name":"manga","path":"/mnt/manga","kind":"books","book_kinds":["manga"],"layout":"flat"},{"name":"novels","path":"/mnt/novels","kind":"books","book_kinds":["light_novel"],"layout":"flat"}]'
```

Changing a folder's kind or layout moves nothing, and the volumes already there still count as owned,
with one exception: volumes you put straight in a folder yourself as EPUB, PDF, MOBI or AZW3 may
download again once the folder no longer takes only their kind, since a manga and a light novel of
the same name can't always be told apart there. A series the app has already put in a folder keeps its
place, its next volumes too, while the folder still takes its kind; a new series goes where the
settings say.

There are two ways to get books, and each works without the other: **following** a title, which
searches Nyaa for its missing volumes and takes its new ones from every daily sweep, and the scans
([Daily scan](#daily-scan)), which take whatever passes their filters. Follow any series with **Add
book** or `books add`, by name if no site lists it. No reading list is needed: untick every status of
**Reading Lists Followed** to follow only what you add.

Turned on, the titles on your reading lists (**Reading Lists Followed**: the AniList and
MyAnimeList manga lists' statuses, Current and Planning by default) and those you add by hand get
their missing volumes, into the books folders, one folder per series as Komga reads them. Also in the
group: whether volumes already read download too, whether volumes already in a series folder count
as owned (whole volumes only: a chapter file such as `Vol.01 Ch.003.cbz` doesn't make volume 1 owned), what happens to a title that leaves your lists, the largest book release per kind (60 GiB
for manga, 2 GiB for light novels), and how missing volumes are searched (the shared search queue, a
books worker's own searches per day, and English Literature in the daily sweep). The CLI's
`books …` commands do the same: [CLI Guide](cli.md#books).

#### Daily scan

**Daily Scan On** (`book_daily_scan`, off by default) takes each day's new English Literature
uploads that pass the filters below, whatever title they are. It runs once per daily sweep, with
books on, and reads each new upload's file list (about ten a day). Each release goes into a folder
named after its title: **Look Titles Up on Kitsu** (on by default) takes the series' name from
Kitsu, so every group's release of a series lands in one folder, and Kitsu also says how many
volumes it has and whether it is a one-shot (a single file with no number is then volume 1). The
scan is independent of the titles you follow: it follows none, and leaves their releases to their own
downloads (it files one under the title only when those would miss it, as with **Read English
Literature in the daily sweep** off). **Match Releases on AniList** (off by default)
searches AniList for each new title and files a match under AniList's title; with it on, **Also Download Releases
AniList Doesn't Know** decides whether the others are taken. The same volumes are never taken twice, and a sweep is never judged twice, restarts
included. Its first run judges the newest sweep only. With no books folder there (an unmounted
drive), the day's uploads wait for it.

The filters: **Kinds It Takes** (manga, light novels, read from the files), **Formats It Takes**
(file extensions, empty for any), **Smallest** and **Largest Release** (MiB, 0 for no bound),
**Official Releases Only** (`(Digital)` or a publisher, not a fan translation or a scan), and
**Leave Out Names With** (words, such as `AVIF`). Bundles of several titles, audiobooks and releases
of chapters only are always left out. The Books section's **Daily scan** page and `books daily`
show the last verdicts.

The **Past scan** (Books → Past scan, or `books past-scan start`) uses the same filters for older
uploads still seeded: started by hand, it reads Nyaa's English Literature most seeded first (up to
7500 releases, Nyaa's limit), stops at a release with fewer seeders than asked, and never takes more
than its size budget (50 GiB by default). It works with the daily scan off.

```bash
nyaanchiver config set books_enabled true
nyaanchiver config set book_daily_scan true
nyaanchiver config set book_scan_exclude '["AVIF"]'
```

### Torrent Client

The app downloads through your own qBittorrent, 5.0 or later, which it drives through its WebUI:
it ships no torrent client and starts none. qBittorrent writes straight into the library, so it
must see the library at the same path as the app, or through [Folder Mapping](#folder-mapping).
Turn on its WebUI (Tools → Options → WebUI in the desktop app; `qbittorrent-nox` has it on by
default) and fill in the fields below. A change applies on the next check, with no restart. How to
run one: [You need qBittorrent](../../README.md#you-need-qbittorrent).

#### qBittorrent WebUI Address

`qbittorrent_url` · default `http://127.0.0.1:8080`

Where qBittorrent's WebUI answers; empty means the default, qBittorrent's own on this machine. A
base path behind a reverse proxy is kept. With qBittorrent in Docker, publish its WebUI on the same
port inside and outside the container (`-p 8080:8080`): qBittorrent answers a port mismatch with
401, which looks like a wrong password.

Example: qBittorrent runs on another machine of your network.

```bash
nyaanchiver config set qbittorrent_url http://192.168.1.20:8080
```

#### qBittorrent Username and qBittorrent Password

`qbittorrent_username`, `qbittorrent_password` · default `admin` and empty

The WebUI login, used when there is no API key. `admin` is qBittorrent's own default user. The password is kept by the app and never shown
again: `config get` shows `__saved__` in its place, and saving the rest of the settings keeps it.
Type it again when you change the address. Prefer the web UI field for the password: `config set`
prints the value it saved back to the terminal.

Example: the WebUI user is `anime`.

```bash
nyaanchiver config set qbittorrent_username anime
nyaanchiver config set qbittorrent_password "$QBIT_PASSWORD"
```

#### qBittorrent API Key

`qbittorrent_api_key` · default empty

Optional, used instead of the username and password. It needs Web API 2.14.1 or later; you make
the key in qBittorrent's WebUI settings. Kept secret like the password.

Example: you'd rather not store a password. Make a key in qBittorrent and paste it in this field,
or:

```bash
nyaanchiver config set qbittorrent_api_key "$QBIT_API_KEY"
```

#### qBittorrent Category

`qbittorrent_category` · default `autoanimedownloader`

Every torrent of the app gets this category. The app only touches torrents in it, so a qBittorrent
you also use for other things is left alone.

Example: your other tools already sort by category and you want `anime`.

```bash
nyaanchiver config set qbittorrent_category anime
```

#### Let the App Manage This qBittorrent's Settings

`qbittorrent_manage_settings` · default off

On, the app sets qBittorrent's download queue from
[Max Concurrent Downloads](#max-concurrent-downloads) with no cap on seeding, turns off its
`.!qB` extension, and switches its disk I/O to "Simple pread/pwrite" (after a qBittorrent
restart). Leave it off for a qBittorrent you also use for other things: the app then changes
nothing global in it.

Example: this qBittorrent exists only for the app.

```bash
nyaanchiver config set qbittorrent_manage_settings true
```

#### Folder Mapping

`qbittorrent_path_map` · default empty (same paths)

Only when qBittorrent sees the library at another path than the app, for example in Docker or on
another machine: each folder as the app sees it and as qBittorrent sees it.

Example: the app sees `/mnt/anime`, qBittorrent's container sees `/downloads`.

```bash
nyaanchiver config set qbittorrent_path_map '[{"app":"/mnt/anime","qbittorrent":"/downloads"}]'
```

One side may be Windows (`C:\Anime` for the app, `/downloads` for qBittorrent in a Linux
container): the rest of each path is written with the other side's separators.

**Test connection** tries the values before you save them: how it signed in, whether qBittorrent
sees the library (and the incomplete folder and each download folder), and its own download queue.
The CLI tests the saved values:

```bash
nyaanchiver torrents test
```

### Shoko

Shoko is optional. With it, episodes already in your Shoko library are never searched for or
downloaded, and the anime page marks them **In Shoko**. The app never deletes Shoko's files, except
the old release **Find again** replaced, once the new one is downloaded.

#### Signing in

`shoko_url`, `shoko_api_key` · set by the sign-in

Fill in **Shoko Address**, **Shoko Username** and **Shoko Password**, then **Sign in to Shoko**.
The password is sent once; the app keeps only the key Shoko returns, never the password.
**Sign out**, then Save, clears both. Don't set these two keys by hand.

Example: Shoko Server runs at `http://127.0.0.1:8111`.

```bash
echo -n "$SHOKO_PASSWORD" | nyaanchiver shoko login --url http://127.0.0.1:8111 --user admin
```

#### Use Shoko

`shoko_enabled` · default off

Turns the integration on. It can only be on once you are signed in.

Example: you already have most of your collection in Shoko.

```bash
nyaanchiver config set shoko_enabled true
```

#### Refresh Shoko Every

`shoko_refresh_hours` · default `24` (hours)

How often the app reads what is new in Shoko. The first sync reads everything; later ones only
what Shoko imported since. At least `1`.

Example: you import into Shoko several times a day and don't use the live follow.

```bash
nyaanchiver config set shoko_refresh_hours 6
```

#### Follow Shoko's Changes as They Happen

`shoko_watch` · default on

Listens to Shoko: a file added to an episode or deleted there shows up within seconds instead of
at the next refresh. A deleted episode is downloaded at the next check. Shoko 5 doesn't announce a
file unlinked from an episode (the next full resync catches it); Shoko 6 does.

Example: Shoko is on another network and you'd rather not keep a connection open to it.

```bash
nyaanchiver config set shoko_watch false
```

#### Read All of Shoko Again Every

`shoko_full_resync_days` · default `30` (days)

A full resync on its own, so a file unlinked from an episode stops counting. `0` = only when you
press **Full resync**.

Example: you reorganize Shoko often; resync weekly.

```bash
nyaanchiver config set shoko_full_resync_days 7
nyaanchiver shoko sync --full   # the Full resync button
```

#### Download Full Megapacks

`shoko_full_packs` · default on

A pack picked for your missing episodes downloads whole, so it also brings episodes you already
have in Shoko. On, the app keeps all of them as its own downloads. Off, it removes those:
qBittorrent never downloads them, and one already written is deleted once the pack finishes, while
the pack keeps seeding the rest. Each anime can choose for itself on its page
([Episodes in Shoko that a pack brings](#episodes-in-shoko-that-a-pack-brings)).

Example: you don't want two copies of episodes Shoko already has.

```bash
nyaanchiver config set shoko_full_packs false
```

#### Shoko's Import Folders and Shoko Path Map

`shoko_path_map` · default empty (same paths)

The group lists Shoko's import folders as Shoko reads them. To download into Shoko, add one of them as a [download folder](#download-folders): when a download there finishes, the
app asks Shoko to import it at once, and the torrent keeps seeding. The app never deletes a file
it handed to Shoko, except the old release **Find again** replaced: the app deletes it, also where
Shoko moved it, and removes just those files from Shoko's records. When Shoko or the app runs in Docker or on another machine, the Path Map lists
each folder as the app sees it and as Shoko sees it.

Example: the app sees `/mnt/shoko-drop`, Shoko sees `/import`.

```bash
nyaanchiver config set shoko_path_map '[{"app":"/mnt/shoko-drop","shoko":"/import"}]'
nyaanchiver shoko status   # Shoko's folders, and whether each download folder is in Shoko
```

### General

#### Check for Updates

`check_for_updates` · default on

Asks GitHub once a day whether a newer version is out, to show it next to the version and send
the **New version available** notification. Off, no request ever leaves.

Example: Docker or your package manager already tells you about updates.

```bash
nyaanchiver config set check_for_updates false
```

#### Update Channel

`update_channel` · default automatic (`""`)

Which releases the update check (and **Update now**) follows. Automatic follows the version you run:
release candidates (`v0.2.2-rc.1`) while you run one, stable releases otherwise. `stable` never
offers a release candidate; `pre-release` offers the newest release, candidate or not. Changing it
checks again at once. The app never offers an older version than the one it runs.

Example: you installed a release candidate to try a fix and want to go back to stable releases once
the fix ships.

```bash
nyaanchiver config set update_channel stable
nyaanchiver update settings --channel auto   # the same setting, back to automatic
```

#### Update Automatically

`auto_update` · default off

Installs the newest release on the channel as soon as the daily check finds it, through the
built-in updater: only on a Linux install made by `install.sh`, never while a check runs. The app
restarts on the new version (qBittorrent's downloads go on; it restarts only when the update upgraded
the qBittorrent `install-lxc.sh` set up) and backs up first. A release whose
install failed is not tried again on its own: **Update now** retries it.

Example: the app runs unattended in an LXC container on a home server.

```bash
nyaanchiver update settings --auto-update=true
```

The **Update now** button (Configuration → General, and the update badge's dialog) and
`nyaanchiver update install` install a release by hand; `nyaanchiver update` says whether this
install can, and what to do when it can't.

#### Keep Cards of Removed Torrents

`keep_removed_release_cards` · default on

The anime page lists the torrents that brought its episodes. On, a torrent that is gone (watched
and deleted, removed by hand) keeps its card, marked removed. Off hides those cards; turning it
back on brings them back.

Example: you only want to see what is on disk now.

```bash
nyaanchiver config set keep_removed_release_cards false
```

#### Recently Downloaded Shelf

`recent_shelf_days` · default `3` (days)

How many days a finished download stays on the Status page's Recently downloaded shelf while you
haven't watched it. `0` turns the shelf off; at most `30`.

Example: you watch on weekends; keep a week.

```bash
nyaanchiver config set recent_shelf_days 7
```

**First Steps** (Show again) brings back the intro card on the Status page. It is stored in your
browser, not in `config.json`.

### Torrent Search (advanced)

<a id="when-to-look"></a>

#### When to look

A check doesn't search Nyaa. Once a day the app reads every upload Nyaa listed since the last
read (about five requests across the three anime categories) and keeps them; every check matches
your anime against the last day's uploads without a request. What that leaves missing waits in the
**search queue**, which searches Nyaa one anime at a time on a budget. A release found by either one
downloads at once. Hand actions skip the queue: the picker, a manual episode download, `animes
debug` and **Download now** on the Add screen. The Status page shows the last read, the next one
and the queue.

| Option | Default | What it does |
|---|---|---|
| **Daily sweep hour** (`sweep_hour`) | `0` (midnight) | The local hour of the daily read of Nyaa's uploads. |
| **Catch-up after downtime** (`sweep_catch_up_days`) | `30` | After the app was off, the read goes back to the last upload it read, at most this many days (1–60). Older episodes go to the search queue. |
| **Keep sweeps** (`sweep_keep_days`) | `30` | How long the uploads read stay on disk (1–365). An anime you add, or that appears in your lists, is matched against all of them before it waits for a search. |
| **Search budget** (`search_queue_budget`, `search_queue_period`) | `200` per `day` | How many searches the queue runs per day, week, month or year, spread evenly (200 a day is one about every 7 minutes). One search is one anime's whole search. |
| **Search hours** (`search_queue_windows`) | any time | The hours the queue may search in, with the days they apply on; the budget spreads over them. A window ending before it starts runs past midnight. |
| **Queue a missing episode after** (`search_queue_after_hours`) | `24` | How long after airing an episode the daily read hasn't brought waits before its online search. An old episode with no airing date, and an anime just added, are searched in their turn at once. |
| **Airing episodes** (`airing_pick`, `airing_wait_hours`) | `upgrade` | When a new episode of an airing anime is picked: the first release, then an upgrade to an HEVC/AV1 encode (`upgrade`; the upgrade comes in a later version, until then it picks like `sweep`), whatever the daily read brings (`sweep`), or only once the app has read Nyaa some hours after airing (`wait`, 6 hours by default), from every release out by then, so the choice is made from the full first-day set. |
| **Download airing episodes right away** (`right_away_airing`) | off | Reads Nyaa's RSS feed on every check and takes a new airing episode at once instead of waiting for the daily read. A download queue can set its own on the Priorities page. |

An anime whose search leaves an episode missing waits 1 hour before its next search, then 2, 4,
8, 16 and at most 24 hours. With several [download queues](#download-queues), the first queue's
anime are searched first.

Example: at most 200 searches a day, only between 2 and 6 in the morning.

```bash
nyaanchiver config set search_queue_windows '[{"from":"02:00","to":"06:00"}]'
nyaanchiver search-queue
```

#### Minimum Seeders

`min_seeders` · default `3`

Torrents with fewer seeders are dropped from the search results. The default blocks dead torrents
(which otherwise get picked when they are the only result) and single-seeder ones, which stall
often. `0` = no floor.

Example: an old show where only one seeder is left is better than nothing.

```bash
nyaanchiver config set min_seeders 1
```

#### Max Search Pages

`max_search_pages` · default `5`

The most Nyaa result pages one search reads. A search only reads the next page while it has few
usable results, so most searches still read one page. `1` or less = page 1 only.

Example: a long-running show whose older packs sit deep in the results.

```bash
nyaanchiver config set max_search_pages 10
```

#### Wait Between Nyaa Requests

`nyaa_request_delay_seconds` · default `0` (seconds)

The minimum gap between two Nyaa page requests, across every anime searched at once. Raise it if
Nyaa answers with errors or Cloudflare checks; a check then takes longer.

Example: Nyaa keeps answering with errors during your checks.

```bash
nyaanchiver config set nyaa_request_delay_seconds 2
```

#### Episode Retry Limit

`episode_retry_limit` · default `5`

How many magnet links an episode tries, best first, before it waits for the next check. At least
`1`.

Example: episodes often fail to start; try more releases per check.

```bash
nyaanchiver config set episode_retry_limit 8
```

#### Max Batch Torrent Size

`max_batch_torrent_size_gb` · default `100` (GiB)

Packs above this size are dropped from the search results. It is the only ceiling on packs: about
40 GiB fits a 26-episode 1080p pack, and 100 GiB deliberately doesn't fit a full One Piece pack (a
partial one does). `0` = no limit.

Example: you want BD packs of long shows and have the space.

```bash
nyaanchiver config set max_batch_torrent_size_gb 300
```

A pack above the ceiling is not downloaded on its own, but the whole-title picker (**Choose
torrent**) lists it after the others, greyed out with **Above the size ceiling**, and picking it
says **Download anyway**. When the app took no pack because of it, the anime's page says how many it
found, with a link to the picker. A [download queue](#download-queues) can have its own value.

#### Filters: When the Name Doesn't Say

`filters_when_not_stated` · default `smart_and_groups` · `known_groups` · default SubsPlease

What a [filter](webui.md#filters-filters) does with a field the release name leaves out (SubsPlease
names no source, codec or audio). **Smart defaults, then known groups**: a missing source reads as
WEB-DL, missing audio as Japanese and, in English-translated, missing subtitles as English; then the
**Known groups** table fills in what a group's releases always are. **Smart defaults only**: the same
without the table. **Not stated passes**: a filter only refuses what the name contradicts. **Not
stated fails**: a missing field fails any filter that checks it. A filter can choose its own.

Known groups lists groups whose every release is the same: SubsPlease ships as Crunchyroll WEB-DL,
H.264, AAC 2.0, Japanese audio, English subtitles. Leave out a group whose output varies.

```bash
nyaanchiver config set filters_when_not_stated not_stated_passes
```

#### Ask First for Large Downloads

`ask_first` · default `true` · `ask_first_above_gb` · default `50` (GiB)

A download over this size doesn't start on its own: it waits for your OK in **To review** and on
the anime's page, and the [`approval_needed`](#webhooks) notification goes out once. Its episodes
wait for your answer; they don't take a smaller release meanwhile. **Download** starts it; **Skip**
leaves it out for good and lets the next release for those episodes go. A torrent you pick yourself
never asks. Normal season packs start on their own at the default; big BD packs and megapacks wait.

Example: ask only above 100 GiB.

```bash
nyaanchiver config set ask_first_above_gb 100
```

#### Max Episode Torrent Size

`max_episode_torrent_size_gb` · default `5` (GiB)

Single-episode torrents above this size are dropped from the search results. `5` passes a WEB-DL
(about 1.4 GB) and a good BD encode (about 2 GB) and blocks a BDRemux. `0` = no limit.

Example: you only want small WEB releases.

```bash
nyaanchiver config set max_episode_torrent_size_gb 2
```

An episode you download by hand (its **Download** button, or **Choose torrent**) skips Max Episode
Torrent Size and Minimum Seeders: a click is your choice. The whole-title picker still applies the
limits, except that it offers the packs above the pack ceiling for **Download anyway**, and Min Free
Disk Space applies to everything while Check Free Disk Space is on.

#### Nyaa Categories

`nyaa_sections` · default `{"categories": ["english"], "trusted_only": false}`

Where on Nyaa the search looks. Closed by default at the bottom of Torrent Search, with the current
choice beside its name. The default searches Nyaa's English-translated category, every uploader.

The categories are a **fallback, in a fixed order**: English-translated, then Non-English-translated,
then Raw. A later one is searched only when the earlier ones found nothing for that search (that
episode, that pack search, that movie). Releases below [Minimum Seeders](#minimum-seeders) or
above the size limits count as nothing, so an old show whose English releases have died moves on to
the next category. So with English on, an anime that has live English releases picks exactly as
with English alone, and the extra searches only run for what English doesn't have. The daily
match against the uploads already read looks at the first category only: a day without an English
release doesn't mean there is none on Nyaa, so the later categories wait for the search queue's
online search. If Nyaa doesn't answer for a category, the later ones wait for the next check rather than
stand in for a release that may exist. **Found files** walk the same order but go on until a
torrent holds one of the files: when none of a category's torrents does, the next category is
searched (another search of the search queue's budget), since a file from a raw release is never
in the English category. A found file scanned later, of an episode the search didn't look for, gets
that episode looked for in each category already searched, one search of the budget each.

| Option | What it brings | What it costs |
|---|---|---|
| **English-translated** (`english`) | Releases with English subtitles or an English dub: almost all of them. | Nothing. The default. |
| **Non-English-translated** (`non-english`) | Releases subtitled in another language, for anime no one released in English. On Nyaa these are mostly French and Chinese, then Spanish, Italian, Portuguese and others. | Any language can come. The app reads the language from the name and shows it on the release card, but it can't pick by language yet. About one name in ten doesn't say its language. |
| **Raw** (`raw`) | Japanese releases with no subtitles, for old or niche anime no one translated, or to add subtitles of your own. | You need subtitles from somewhere else. Raws also have about a tenth of the seeders of English releases. |
| **Trusted uploaders only** (`trusted_only`) | Only the uploaders Nyaa marked trusted (its green rows), in every category that is on: mostly SubsPlease and Erai-raws. | Drops good groups Nyaa never marked: ToonsHub, Judas, ASW, EMBER, VARYG, Anime Time, and with them most BD encodes and packs. Some anime then find nothing at all. |

At least one category stays on. Nyaa's fourth anime category, Anime Music Video, isn't offered: it
holds openings, endings and trailers, which will get a section of their own.

Example: you also watch old shows no one subbed in English, and are fine with raws for those.

```bash
nyaanchiver config set nyaa_sections.categories english,raw
nyaanchiver config set nyaa_sections.trusted_only true
```

### Priorities page

#### Download queues

Stored in the app's database (`state.db`) next to `config.json`, not in `config.json`, so `config
set` doesn't reach them; the CLI has its own `queues` commands.

The app starts with one queue, **Default**, which holds every anime you haven't put in another
queue (the ones from your AniList and MyAnimeList lists included). A queue you add starts with a
copy of the default ranking. The order is the **search** order: each check searches every anime of
the first queue, then the second, so a later queue waits for the earlier ones. Downloads don't
wait: they share [Max Concurrent Downloads](#max-concurrent-downloads), whatever their queue. Each
queue ranks releases with its own lists (below); the Block list is shared by all queues. Deleting
a queue sends its anime back to Default, which can't be deleted.

A queue searches the global [Nyaa Categories](#nyaa-categories) until it gets its own: in its
criteria, open **Nyaa categories** and turn on **Its own Nyaa categories** (a "Raws" queue, say).
Default always follows the global setting.

A queue also follows the global [Max Batch Torrent Size](#max-batch-torrent-size), [Max Episode
Torrent Size](#max-episode-torrent-size) and [Minimum Seeders](#minimum-seeders) until it gets its own:
under **Its own limits**, type a value (`0` turns that limit off for the queue) or leave a field
empty to follow the global one (`nyaanchiver queues limits set <id> --pack-gb 300`,
`queues limits global <id>`).

An anime is put in a queue on the Add anime screen (**Queue**) or on its page
([Download queue](#download-queue)).

Example: the shows you watch the day they air should be searched first, and in 720p to save space.

```bash
nyaanchiver queues add "Watch first"
nyaanchiver queues order watch-first default
nyaanchiver queues priorities get watch-first --json > top.json   # edit resolutions
nyaanchiver queues priorities set watch-first top.json
nyaanchiver animes queue 154587 watch-first
nyaanchiver queues categories set watch-first english,raw
```

#### The ranking lists

`priorities.resolutions`, `priorities.families`, `priorities.ignore_list`, and for each source
family (`bd`, `web`, `dvd_tv`) `priorities.<family>.criteria_order`, `.languages`, `.sources`,
`.fansubs`, `.codecs`, `.audio`

The Priorities page ranks Nyaa releases. Each list is an order: higher in the list is better, and
an item not in the list ranks last. The page lists the queues first: click one to edit its lists
(with a single queue they are open from the start), or tick several (**Select all queues** ticks
every one) to change them together: a change to a list goes to each queue ticked (a preset reorders
each queue's own list, and the Block list, shared by every queue, stays one list), the lists left
alone stay each queue's own, and a highlighted line says how many queues a change reaches
(`nyaanchiver queues priorities set <id>... <file>` or `--all`). **Reset this list** and
**Reset all** bring back the defaults for the queues being edited
(`nyaanchiver priorities defaults` prints them).

**How releases are compared**, the same way for loose episodes, packs and movies:

1. **Uncensored** first: an uncensored release beats one that isn't.
2. **Resolution**, by the shared Resolutions list.
3. **Source family**, by the Families list: BD (BD, BDRip, BDRemux), WEB (WEB-DL, WEBRip, and every
   release whose name names no source) and DVD & TV (DVD, TV, HDTV).
4. Two releases of the same family: **that family's own ranking**, its criteria in its own order.

Under **Every release** the page shows the shared lists:

| List | Default | What it does |
|---|---|---|
| **Resolutions** (`resolutions`) | `1080p`, `720p`, `1440p`, `2160p`, `480p` | step 2, for every release (`4k` reads as `2160p`) |
| **Source families** (`families`) | BD, WEB, DVD & TV | step 3 |
| **Block list** (`ignore_list`) | `[dub]`, `[raw]`, `[hardcoded]`, `[hc]`, `re-encode` | a release whose name contains one is dropped, never ranked; Found files still match files on disk to it, since that downloads nothing |

Under **Family rankings**, the BD, WEB and DVD & TV buttons pick whose own lists show:

| List | BD default | WEB default | DVD & TV default |
|---|---|---|---|
| **Criteria order** (`criteria_order`) | `language`, `health`, `source`, `codec`, `fansub`, `audio`, `size` | the same without `audio` | the same without `audio` |
| **Audio language** (`languages`) | `dual`, `en`, `ja` | the same | the same |
| **Source** (`sources`) | `bd`, `bdrip`, `bdremux` | `web-dl`, `webrip` | `tv`, `dvd`, `hdtv` |
| **Fansubs** (`fansubs`) | `subsplease`, `erai-raws`, `judas`, `toonshub`, `asw`, `ember`, `hd-zone`, `kamig`, `remix`, `aniverse`, `dub`, `raw` | the same | the same |
| **Codec** (`codecs`) | `h.264`, `hevc`, `av1`, `xvid` | the same | the same |
| **Audio** (`audio`) | `flac`, `dts-hd`, `truehd`, `ddp`, `dts`, `aac`, `ac3`, `mp3` | the same, not in its criteria | the same, not in its criteria |

The criteria: **language** compares the audio language by the Audio language list: `dual` is a
release with Japanese and English audio (Dual Audio, DUAL, MULTi, or a dub tag that lists both,
like `[Dub - Japanese , English]`), `en` an English dub alone, and `ja` every other release, the
many names that don't mention audio included. A tag that lists other languages is read for them:
`[DUAL JPN PT-BR]` is Japanese and Portuguese, so it counts as `ja`. It comes first, so a
dual-audio release wins in its family even with fewer seeders: untick it, or move it down, to let
health decide first. **health** compares seeders in three bands (under 10, 10 to 49, 50 and more),
**source** orders the family's own sources, **fansub** finds a group's name anywhere in the release
name, **codec** follows the codec list (a name with no codec ranks as the list's first), **audio**
compares the audio codec, and **size**
prefers the smaller of two releases (a size that couldn't be read comes last). A criterion left unticked doesn't count; tick **audio** in WEB
to rank WEB releases by it too.

The Codec list has two one-click presets: **I prefer compatibility** (H.264 first: plays in any
player with no transcode, subtitles stay soft) and **I prefer smaller files** (AV1 and HEVC first:
up to half the size, but a browser has to transcode them).

An install from before the families (2026-11-29) keeps what it had: its one criteria order goes to
every family (audio only to BD), its Source list is split into the families' own and sets their
order, and its other lists are copied to every family. A ranking saved before the audio language
(2026-12-06), the default queue's and every other queue's, gets **language** first in each family
once; untick it and it stays unticked.

The Block list still drops `[dub]` by default, so an English-dub release with that tag never
reaches the ranking: take it out of the Block list to let `en` count.

Example: you want the Japanese original over dual audio in WEB releases.

```bash
nyaanchiver config set priorities.web.languages ja,dual,en
```

Example: you'd rather have smaller BD encodes.

```bash
nyaanchiver config set priorities.bd.codecs av1,hevc,h.264,xvid
```

Example: WEB releases before BD ones.

```bash
nyaanchiver config set priorities.families web,bd,dvd_tv
```

Example: you never want releases from one group.

```bash
nyaanchiver config set priorities.ignore_list "[dub],[raw],[hardcoded],[hc],re-encode,[somegroup]"
```

**How two releases get ranked.** Episode 5 of a show still airing, with the default lists:

| | A | B |
|---|---|---|
| Name | `[SubsPlease] Show - 05 (1080p) [A1B2C3D4].mkv` | `[Erai-raws] Show - 05 [1080p][HEVC][Multiple Subtitle]` |
| Seeders | 40 | 300 |

1. Uncensored: neither says so, a tie.
2. Resolution: both 1080p, a tie.
3. Family: neither names a source, so both are WEB, a tie.
4. WEB's ranking. Health: A is in the 10 to 49 band, B in the 50-and-more band. **B wins**, and the
   comparison stops there.

With 120 seeders on A instead, both are in the same band. Source: both count as WEB-DL. Codec: A's
name has no codec, so it ranks as the list's first, H.264, ahead of B's HEVC. **A wins**.

A BD release of the same episode at 1080p would beat both at step 3, whatever its seeders: health
is compared only inside a family.

### Notifications page

#### Webhooks

`notifications.webhooks` · default none

Each webhook is an HTTP request the app sends when an event happens:

| Field | Key | What it holds |
|---|---|---|
| **Name** | `name` | how you refer to it (`notifications test <name>`) |
| **Method** | `method` | `POST`, `GET` or `PUT` |
| **URL** | `url` | the address; takes template variables |
| **Headers** | `headers` | name and value pairs; values take template variables |
| **Body** | `body` | the request body; takes template variables |
| **Events** | `events` | which events send it (table below); with none it never fires |
| **Which animes** | `anime_sources` | `anilist:<user>`, `mal:<user>`, `standalone`; nothing checked = every anime |

**Use preset** fills the form for ntfy, Gotify, Discord, Telegram, Pushover, Slack, Apprise,
Jellyfin or Plex. The Jellyfin and Plex presets don't send a message: they start a library scan on
**Download completed** and **Episode deleted**. **Which animes** only sends a webhook for the anime
on the checked accounts' lists (any list status) or added by hand; the system events always go
through. **Test** sends a sample (it ignores Which animes); **Preview** shows what would be sent
and sends nothing.

Example: a Discord channel for downloads and problems. Pick the Discord preset and paste your
Discord webhook URL. In `config.json` it looks like this:

```json
{
  "name": "Discord",
  "url": "https://discord.com/api/webhooks/123/abc",
  "method": "POST",
  "headers": {"Content-Type": "application/json"},
  "body": "{\"content\":\"**{{title}}**\\n{{message}}\"}",
  "events": ["new_episode", "download_failed", "download_completed", "episode_deleted",
             "episode_stuck", "library_missing", "daemon_crashed", "check_failing",
             "update_available", "disk_low"]
}
```

Example: Jellyfin scans its library as soon as an episode lands. Pick the Jellyfin preset, put in
Jellyfin's address and an API key (Jellyfin's Dashboard, API Keys):

```json
{
  "name": "Jellyfin",
  "url": "http://192.168.1.10:8096/Library/Refresh",
  "method": "POST",
  "headers": {"X-Emby-Token": "your-jellyfin-api-key"},
  "body": "",
  "events": ["download_completed", "episode_deleted"]
}
```

From the CLI, edit the webhooks as a file. `get` prints their URLs and headers, which can hold
tokens:

```bash
nyaanchiver notifications get --json > notifications.json
nyaanchiver notifications set notifications.json
nyaanchiver notifications preview Discord   # shows the request, sends nothing
nyaanchiver notifications test Discord      # sends a sample
```

#### Events

A new webhook starts with the Episodes events, **Episode not downloading for 2 days** and the
System events; the Jellyfin and Plex presets start with Download completed and Episode deleted
only. The other Library events are reminders you opt into.

| Label | Event | Sent when |
|---|---|---|
| **Episodes** | | |
| New episode detected | `new_episode` | a torrent for a new episode was found and is being added |
| Download failed | `download_failed` | the torrent client refused every release, or a torrent failed or stalled |
| Download completed | `download_completed` | an episode reached the library |
| Episode deleted | `episode_deleted` | episodes were removed from the library |
| **Library** | | |
| Anime hit the episode limit | `episode_limit_reached` | an anime reached [the episode limit](#limit-episodes-per-anime) |
| Episode not downloading for 2 days | `episode_stuck` | an episode has had a problem (no torrent found, too big, no seeders, disk full…) for 48 hours |
| Finished anime fully in the library | `season_complete` | every episode you haven't watched of a finished anime is in the library |
| Next episode unwatched for 30 days | `unwatched_backlog` | the next episode to watch has waited 30 days |
| Weekly digest of watched files still on disk | `leftover_files` | weekly, while files you are done with are still on disk |
| A large download waits for your OK | `approval_needed` | a download over [Ask Above](#ask-first-for-large-downloads) is held in To review; once per torrent |
| **System** | | |
| Library folder is gone | `library_missing` | the library folder is missing (an unmounted drive; once, while checks wait for it) or was replaced |
| Daemon crashed | `daemon_crashed` | at start, when the previous run crashed |
| Checks are failing (and back to normal) | `check_failing` | checks have failed for 30 minutes and twice in a row, and again when they recover |
| New version available | `update_available` | a newer release is out ([Check for Updates](#check-for-updates)) |
| Disk almost full / downloads stopped | `disk_low` | free space is under twice Min Free Disk Space, or downloads were refused for lack of space |

The full rules (when each one repeats, what it says) are in the
[Config Reference](../agents/config.md#webhook-events).

#### Template variables

Usable in the URL, header values and body. In the URL each value is percent-encoded (a space is
`%20`), so `?text={{message}}` arrives whole; in a JSON body it is JSON-escaped.

| Variable | Value |
|---|---|
| `{{title}}` | a short label, like "New episode detected" |
| `{{message}}` | a full sentence with the anime and episode; with several events, one line each |
| `{{anime_name}}` | the anime's title |
| `{{episode}}` | the episode number; empty for a pack |
| `{{reason}}` | why a download failed; for some alerts, their level or cause |
| `{{anime_id}}` | the AniList id |
| `{{torrent_hash}}` | the torrent's info hash |
| `{{count}}` | how many episodes the message covers |
| `{{timestamp}}` | the time, like `2026-11-27 18:30` |
| `{{version}}`, `{{url}}` | the new version and its release page (New version available only) |

#### Batch window (seconds)

`notifications.batch_window_seconds` · default `60`

Groups the events of the same window into one webhook. `0` sends one per event. Useful with
rate-limited services like ntfy.sh: filling a new library can fire dozens of events at once.

Example: you'd rather get one message every two minutes.

```bash
nyaanchiver config set notifications.batch_window_seconds 120
```

### Per anime

These live on the anime page and the Add anime page. None of them is in `config.json`: the app
keeps them in its database in the data folder, `state.db`.

#### Adding an anime by hand

The **Add anime** page searches AniList and adds a title as a standalone anime, tracked without
any list. **Include unreleased** shows titles that haven't aired yet. With two queues or more,
**Queue** picks its [download queue](#download-queues). Add first looks for whole-title torrents
and opens the [torrent picker](#replace-torrent-and-choose-torrent) when it finds some.

Example: a movie that isn't on any of your lists.

```bash
nyaanchiver animes search "kimi no na wa"
nyaanchiver animes add 21519
nyaanchiver animes add 21519 --queue watch-first   # straight into a queue
```

#### Watched episodes

`progress` · standalone anime only

A standalone anime has no list to say what you've watched, so you set it: **Watched episodes**,
or **Watched up to here** on an episode. Raising it lets the usual deletion rules remove what is
behind it, unless downloads are kept forever. A list anime always takes its progress from the list.

Example: you've watched the first 12 episodes of a show you added by hand.

```bash
nyaanchiver animes settings 154587 progress 12
```

#### Download queue

Shown with two queues or more. The queue this anime searches in and ranks with; changing it saves
at once.

```bash
nyaanchiver animes queue 154587 watch-first
nyaanchiver animes queue 154587 default     # back to Default
```

#### Download folder

`root` · shown with two download folders or more

The [download folder](#download-folders) this anime's new torrents go to first; when it is full
they go to the next one. **Fill order (default)** removes the choice.

Example: keep a big long-runner on the hard disk.

```bash
nyaanchiver animes settings 21 root hdd
nyaanchiver animes settings 21 root none    # back to the fill order
```

#### Shoko match

`shoko` · shown with Shoko on

The **Shoko** panel says which Shoko series the anime matched. A partial match, where the series
shares the MyAnimeList id but the episodes don't line up, is confirmed by hand with the series id
and an offset (the Shoko episode number of this anime's episode 1, minus 1). **Not in Shoko**
overrides a wrong match; **Back to automatic** undoes your choice.

Example: Shoko lists the whole show as one series (id 3), and this AniList entry's episode 1 is
that series' episode 13.

```bash
nyaanchiver animes settings 154587 shoko 3 12
nyaanchiver animes settings 154587 shoko none   # not in Shoko
nyaanchiver animes settings 154587 shoko auto   # back to automatic
```

#### Episodes in Shoko that a pack brings

`shoko_pack_episodes` · shown with Shoko on

This anime's own [Download Full Megapacks](#download-full-megapacks): **Default**, **Download
them** or **Remove them**.

```bash
nyaanchiver animes settings 154587 shoko-packs remove
nyaanchiver animes settings 154587 shoko-packs default
```

#### Replace torrent and Choose torrent

**Replace torrent** (the page header) opens the torrent picker with the whole-title releases,
best first. A row whose name holds several seasons or the movies carries a **Megapack** chip, and
its **What goes where** table shows which season, movie or OVA each file belongs to, with a box
on each entry and file: what you untick is never downloaded. Picking one deletes the anime's downloaded episodes and downloads it in
their place. **Choose torrent** (an episode's menu) does the same for one episode, with all its
releases, the ones above the size and seeder limits included.

Example: the app picked a 720p release and you want the 1080p BD pack.

```bash
nyaanchiver animes candidates 154587            # the picker's list
nyaanchiver animes candidate 154587 1790123     # one row's files and What goes where
nyaanchiver animes episode-candidates 154587 3  # one episode's releases
```

#### A manual magnet

**Replace** on an episode takes a magnet link you paste; the picker's magnet strip does the same for
the whole anime.

Example: a friend sent you the magnet of a release that isn't on Nyaa.

```bash
nyaanchiver animes replace-episode 154587 3 --magnet "magnet:?xt=urn:btih:..." --yes
nyaanchiver animes replace 154587 --magnet "magnet:?xt=urn:btih:..." --yes
```

#### Blocking an episode

**Delete** on an episode removes it and blocks it: it is marked **Blocked** and won't be
downloaded again. **Back to automatic** lifts the block.

Example: episode 7 is a recap you never want.

```bash
nyaanchiver animes delete 154587 7 --yes
nyaanchiver animes release 154587 7     # back to automatic
```

#### Blacklist

The page header's **Delete**. An anime you added by hand is removed from the app (its files too,
unless you untick **Delete downloaded files**). An anime from a list can't be removed, since the
list would bring it back: the dialog offers **Delete downloaded files** and **Blacklist it**. A
blacklisted anime is no longer checked or downloaded, its unfinished downloads are paused, and its
files stay. The **Blacklist** page lists them with **Remove from blacklist**.

Example: your partner's list has a show you never want on your disk.

```bash
nyaanchiver blacklist add 154587
nyaanchiver animes remove 154587 --yes --blacklist --delete-episodes   # files too
nyaanchiver blacklist remove 154587
```

### Docker

The image is the app alone: it ships no qBittorrent and the compose file starts none. Point it at
yours with `NYAANCHIVER_QBITTORRENT_URL` before the first start, or the container stops with an error
saying so.

#### First-start variables

Read only by the container's entrypoint, which writes the first `config.json`. Once that file
exists they do nothing, unless `FORCE_CONFIG_UPDATE` is set, which rewrites the **whole** file and
loses everything set in the web UI or the CLI. One exception: an existing `config.json` with no
qBittorrent address (from a version with the built-in client) gets `QBITTORRENT_URL` filled in.

| Variable | Default | Writes |
|---|---|---|
| `COMPLETED_ANIME_PATH` | `/app/downloads/completed` | `completed_anime_path` |
| `ANILIST_USERNAMES` | empty | `anilist_usernames` (comma-separated) |
| `MAL_USERNAMES` | empty | `mal_usernames` (comma-separated) |
| `EXCLUDED_LISTS` | empty | `excluded_lists` (comma-separated) |
| `CHECK_INTERVAL` | `10` | `check_interval` |
| `MAX_EPISODES_PER_ANIME` | `0` (no limit) | `max_episodes_per_anime` |
| `EPISODE_RETRY_LIMIT` | `5` | `episode_retry_limit` |
| `DELETE_WATCHED_EPISODES` | `true` | `delete_watched_episodes` |
| `QBITTORRENT_URL` | empty, **required** on the first start | `qbittorrent_url`: your qBittorrent's WebUI as the container reaches it |
| `QBITTORRENT_USERNAME`, `QBITTORRENT_PASSWORD` | empty | `qbittorrent_username`, `qbittorrent_password`; or type them, or an API key, in Settings → Torrent Client |
| `FORCE_CONFIG_UPDATE` | unset | rewrites an existing `config.json` |

`MAX_EPISODES_PER_ANIME` defaults to `0` (no limit), like the app. A limit only acts once Delete
Downloads Automatically is on. [Let the App Manage This qBittorrent's
Settings](#let-the-app-manage-this-qbittorrents-settings) stays off: it is your qBittorrent. `ANILIST_USERNAME` and `EXCLUDED_LIST`
(singular) are still read as fallbacks. The compose file already sets `COMPLETED_ANIME_PATH` to
`/library`, its mounted library.

Example: the first start should already follow your AniList account. Add it to the daemon's
environment in `docker/docker-compose.yml`:

```yaml
services:
  daemon:
    environment:
      ANILIST_USERNAMES: me
```

#### The compose file

`docker/docker-compose.yml` reads these from `docker/.env` or the shell:

| Variable | Default | What it sets |
|---|---|---|
| `NYAANCHIVER_DOCKER_DIR` | `../runtime/docker` | the host folder holding `data/` and `library/`; both must exist |
| `NYAANCHIVER_WEB_PORT` | `8091` | the host port of the web UI, on `127.0.0.1` only |
| `NYAANCHIVER_UID`, `NYAANCHIVER_GID` | `1000` | the user the app runs as; it must own both folders |
| `TZ` | `UTC` | the timezone of the log timestamps |
| `NYAANCHIVER_QBITTORRENT_URL` | empty | passed as `QBITTORRENT_URL`: required on the first start |
| `NYAANCHIVER_QBITTORRENT_USERNAME`, `NYAANCHIVER_QBITTORRENT_PASSWORD` | empty | passed as `QBITTORRENT_USERNAME`, `QBITTORRENT_PASSWORD` |

`host.docker.internal` is the machine Docker runs on, so a qBittorrent installed there is
`http://host.docker.internal:8080`.

Example: run on port 8100 with the data on a big drive, with the qBittorrent of this machine.

```bash
# docker/.env
NYAANCHIVER_DOCKER_DIR=/mnt/big/aad
NYAANCHIVER_WEB_PORT=8100
NYAANCHIVER_QBITTORRENT_URL=http://host.docker.internal:8080
```

#### qBittorrent next to it

qBittorrent writes into the library, so it must see the folder the app sees as `/library`. Either
mount the same host folder at `/library` in qBittorrent's container too, or tell the app where
qBittorrent sees it with [Folder Mapping](#folder-mapping) (app `/library`, qBittorrent the path
it uses, for example the host path for a qBittorrent installed on this machine).

Example: the official image (`qbittorrentofficial/qbittorrent-nox`), on a network the app's
container joins, with the library at the same path:

```bash
docker network create aad
docker run -d --name qbittorrent --network aad -p 127.0.0.1:8080:8080 \
  -e QBT_LEGAL_NOTICE=confirm -e QBT_WEBUI_PORT=8080 -e PUID=1000 -e PGID=1000 \
  -v /mnt/big/aad/qbittorrent:/config -v /mnt/big/aad/library:/library \
  qbittorrentofficial/qbittorrent-nox:5.3.0-2
docker logs qbittorrent 2>&1 | grep -i password   # its temporary WebUI password
```

Then `NYAANCHIVER_QBITTORRENT_URL=http://qbittorrent:8080`, and add the network to the daemon service in
`docker/docker-compose.yml` (`networks: [aad]`, with `aad` declared `external: true`). Sign in at
`http://localhost:8080` with the temporary password and set your own (Tools → Options → WebUI),
then type it in the app's Settings → Torrent Client. Keep qBittorrent's WebUI port the same inside
and outside its container: it answers a port mismatch with 401.

Details: [Environment Variables](../agents/environment.md).

### Advanced: environment variables

Read by the app itself, inside or outside Docker:

| Variable | Default | What it does |
|---|---|---|
| `PORT` | `:8091` | the address the web UI and API listen on: a port (`9000` or `:9000`) listens on every address of the machine, a host and port (`127.0.0.1:9000`) on that one only |
| `ENVIRONMENT` | `dev` | `dev` writes readable console logs; any other value writes JSON logs |
| `NYAA_URL` | `https://nyaa.si` | another Nyaa address, such as a mirror |
| `ANILIST_API_URL` | `https://graphql.anilist.co` | another AniList API address |
| `GITHUB_API_URL` | `https://api.github.com` | where the update check asks for the latest release, or the release list on the pre-release channel |
| `NYAANCHIVER_API_ENDPOINT` | `http://localhost:8091` | the CLI's daemon address (same as `--endpoint`) |

Example: the app should listen on port 9000.

```bash
PORT=:9000 nyaanchiver-daemon
nyaanchiver --endpoint http://localhost:9000 status
```

### Not in config.json

- **Theme** (Light, Dark, System) and **First Steps** are kept in your browser.
- **Download queues**, per-anime settings and the rest of the app's state are in `state.db` in the
  data folder.
- Old keys move on their own: `anilist_username` and `excluded_list` (singular) become
  `anilist_usernames` and `excluded_lists` when the config loads. `anime_ids_are_media_ids` is an
  internal marker: don't edit it. `save_path`, `min_free_disk_percent`, `torrent_client` and
  `library_mode` no longer exist and are ignored.

## Planned (designed, not built)

<!-- Move an option up to "In the app today" in the change that ships it. -->

> **Nothing in this part is in the app yet.** It comes from two designs:
> [release filters](../superpowers/specs/2026-11-23-release-filters-design.md) and
> [megapack downloads](../superpowers/specs/2026-11-23-megapack-downloads-design.md). Names,
> defaults and keys can change before they ship. Values marked *proposed* are not decided yet.

### Lists made in the app

A **Lists** page to make your own lists, separate from AniList's and MyAnimeList's but built from
them. A list mixes anime picked one by one, whole account lists (an AniList status or custom list,
a MyAnimeList status list), "added by hand" anime, and exceptions it leaves out. Filters (next)
apply to lists.

Example: a list "Kids — dubbed" made of your second account's custom list "Kids".

### Filters

A **Filters** page next to Priorities, modeled on autobrr. Where Priorities only ranks, a filter
can refuse: a release that matches no filter of its anime is not downloaded. Each filter has a
name, an on/off switch, the lists it covers, a priority, the kinds it takes (episode, pack, movie)
and any of these fields, each with **match** and **except** (except wins):

| Field | Values |
|---|---|
| resolutions | `1080p`, `720p`, `2160p`… |
| sources, services | `web-dl`, `bd`, `bdremux`…; `cr`, `nf`, `amzn`… |
| video codecs, bit depths | `h.264`, `hevc`, `av1`…; `8`, `10` |
| audio codecs, channels, languages | `aac`, `flac`, `opus`…; `2.0`, `5.1`; `ja`, `en`, `multi` |
| subtitle languages, subtitles | `en`, `pt-br`…; `hardsub`, `softsub` |
| containers, release groups, releases | `mkv`, `mp4`; group names; the whole name, with wildcards or a regex |
| other | `uncensored`, `repack`, `batch`, `trusted`, `remake` |
| ranges | bitrate (estimated from size and episode length), size per episode, seeders |

Example: Japanese audio and English subtitles in 1080p, never a hardsub, for everything you watch.

- **Priorities become tiers.** A release's tier is the priority of the best filter it matches.
  Tiers rank first; today's Criteria order breaks ties inside a tier.
- **When the name doesn't say.** Many names don't state audio or subtitles. Four modes, a default
  in Settings and a choice per filter: smart defaults plus known groups (the default), smart
  defaults only, "not stated passes", "not stated fails". Smart defaults: Japanese audio, English
  subtitles, WEB-DL when no source is named. A name that says "Multi-Subs" without naming the
  languages (most weekly WEB releases), or a Non-English one naming none, is read from its Nyaa
  description when a filter asks for subtitle languages: the app opens a few of those pages per
  search, best first, and remembers them, so a PT-BR filter can take a ToonsHub or Judas release
  whose description lists Portuguese (Brazil).
- **Known groups.** An editable table of groups whose releases always look the same. It ships with
  SubsPlease only (Crunchyroll WEB-DL, H.264, AAC 2.0, Japanese audio, English softsubs).
- **Only accept after.** Per filter, off by default: since airing (the episode aired that long
  ago) and since upload (the release has been on Nyaa that long), in hours or days.

Example: you prefer the dual-audio BD, but not forever. A filter for dual-audio BD at priority 20,
and a catch-all at priority 0 that accepts anything 14 days after airing.

### Following a release

**Follow this release**, when you pick one by hand: later episodes come from the same release line,
meaning the same group and key tags (resolution, source and service, audio languages). An advanced
option picks exactly which tags must match. If the line hasn't brought an episode 7 days
(*proposed*) after it aired, the normal filters take over for that episode.

Example: you picked `[ToonsHub] … 1080p NF WEB-DL DUAL`; every next episode comes from ToonsHub,
1080p, Netflix WEB-DL, dual audio.

### Upgrades

- **Always upgrade.** An episode whose release sits below the best tier its filters can give keeps
  being looked for, until it holds a release from its top filter (the cutoff) or a followed line.
  An episode with no filters never upgrades.
- **Replace, Keep both or Off**, with a per-anime choice. Keep both downloads the better release
  as well and keeps the old one.
- **Pins.** Pin an episode or a whole torrent on the anime page, and it is never upgraded
  (`torrents pin|unpin` in the CLI). A torrent you pick by hand starts pinned (*proposed*).
- **The Replaced page.** What replaced what, and when the old files go: kept **3 days** by
  default, settable in hours or days. Remove now, keep, or undo.
- **Approval**: automatic (*proposed* default), approve before downloading, or approve before
  removing.

Example: you have the WEB release of a finished show and a BD appears that your top filter wants.
It downloads, the WEB release moves to Replaced, and it is removed three days later.

### What the torrents section reads from the file

The anime page's torrent cards are built; the file reading isn't. Planned: each downloaded video's
real audio and subtitle tracks, read from the `.mkv`, with a warning when the file contradicts the
name ("Dual-Audio" with one audio track).

### Megapacks

A megapack is one torrent holding several seasons, often with the movies and OVAs. Today the
picker shows **What goes where** and the whole torrent downloads. Planned:

- **File selection**: tick and untick files and whole entries before and after
  the download. Everything the mapping places is ticked by default; creditless openings and
  unplaced files are not. Ticking more later downloads only the new files.
- **Download related seasons**, on by default: off, only the entries you track are ticked.
- **Search order**: a megapack a filter accepts, then a season pack, then single episodes.
- **The megapack queue**: a megapack above 100 GiB (*proposed*) waits in a queue of its own, with
  its own budget and time windows, starting at one a week (*proposed*). Only anime on your
  app-made lists can use it.
- **Franchise groups** on the anime page: every season, movie and OVA of the franchise, each with
  a **Track** switch (on by default), and **Download the whole series**.
- **Season folder names**: a megapack's folders kept as the torrent lays them out, or renamed
  `S01`, `S02`… (a planned `rename_pack_season_folders`).

Example: you track Kimetsu no Yaiba season 3 and the best release is a `S01-05` pack. You tick
seasons 3 to 5 and only those download.

## See Also

- [WebUI Guide](webui.md) — every page and action
- [CLI Guide](cli.md) — every command
- [Config Reference](../agents/config.md) — types, validation and decisions behind each key
- [Environment Variables](../agents/environment.md) — Docker and development variables
