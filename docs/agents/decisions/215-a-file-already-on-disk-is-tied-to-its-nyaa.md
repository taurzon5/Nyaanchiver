# 215. A file already on disk is tied to its Nyaa torrent by exact length and piece hashes, never by name, and adopted where it is

**Location:** `internal/daemon/found.go` — `StartFoundScan`, `scanFoundFolder`, `animeIdentifier`,
`foundStep`, `candidateScore`, `sizeTolerance`, `pairFoundFiles`, `adoptFound`, `foundEpisodes`;
`internal/daemon/searchqueue.go` — the two `foundStep` calls in `searchQueueStep`,
`spendSearchSlot`, `holdCheckLock`; `internal/torrents/metainfo.go` — `ParseMetainfo`,
`PiecesInside`, `VerifySample`; `internal/torrents/placement.go` — `PlacementRequest.Existing`,
`Found`, `Protected`, `SetKeepFoundFiles`, `existingMatcher`, the `Found` branches of `planFiles`
and `RemovePlacedFiles`; `internal/torrents/qbittorrent.go` — `AddMetafile`, `SeesFile`,
`ErrAlreadyInClient`, `Completed` set in `applyPlacement`, the `Protected` branch of `Remove`;
`internal/torrents/qbit_client.go` — `qbitUpload`, `callWith`; `internal/nyaa/torrentfile.go` —
`FetchTorrentMetafile`; `internal/files/found.go` — `FoundStore`; `internal/files/filemanager.go` —
`EpisodeStruct.Found`, `Config.KeepFoundFiles`, `ApplyNyaaSettings`; the `Found`/`Protected`
guards in `daemon/episodes.go` (`removeEpisodesAndLinks`), `daemon/file_selection.go`,
`daemon/shoko_packs.go` (`dropPackFiles`) and `daemon/placement.go` (`pruneOrphanPlacements`);
`internal/api/endpoint_found.go`; `cmd/cli/found.go`. Tests: `TestScanFoundFolder_GuessesTheAnimeFromTheNames`,
`TestFoundStep_AdoptsTheTorrentOverTheRenamedFile`, `TestFoundStep_SameSizeOtherBytesIsNoMatch`,
`TestFoundStep_FailsWhenQBittorrentDoesNotSeeTheFolder`, `TestCandidateScore_SingleFilesFirstThenPacksByCloseness`,
`TestQBit_FoundTorrentIsAddedOverTheFilesOnDisk`, `TestPlanFiles_FoundKeepsTheFilesOnDiskAndSkipsTheRest`,
`TestRemovePlacedFiles_KeepsFoundFilesWhileTheSettingIsOn`, `TestFakeRemove_KeepsFoundFiles`,
`TestParseMetainfo*`, `TestVerifySample`, `TestFoundFiles_ScanAnimeTorrentForget`, `TestFoundCommands`.

**What it looks like:**
- the app downloads the `.torrent` file of every candidate and hashes pieces of the user's files,
  when the names and Nyaa's listed sizes are right there;
- the anime guessed from a file's name only picks which anime's torrents to read, never the match;
- a scan runs on any folder, not a download root, and the placement's root is the files' own
  folder's parent, with no series id;
- the torrent is added from its `.torrent` file, not its magnet like every other add;
- a placement is complete before qBittorrent has checked a byte;
- the records are written before the torrent finishes, library paths and all;
- `files` pushes a setting into `torrents` (`ApplyNyaaSettings`), and `RemovePlacedFiles` and
  `Remove` refuse to delete some files;
- the online search of the found files waits for the search queue's slot.

**Why it's right:** the user asked on 2026-12-01 for "auto matching option for already downloaded
torrents, they could be renamed, the folders they are in could be renamed, should be able to find
the torrent it was downloaded from", and then chose: any folder they pick, nothing moved; adopt and
seed, with a setting to never delete the found files (off, the app manages them like its own);
a file nothing matches is listed and fixed by hand (its anime, or a torrent named by id or address).

- **Not by name, not by Nyaa's sizes.** The names were renamed by definition. Nyaa's listing and
  view page show sizes rounded to one decimal (`parseSize`: "1.4 GiB" is ±51 MiB, 3.5%), so a
  dozen episodes of one release all "match" each other's size. The `.torrent` file carries every
  file's exact length and the SHA-1 of every piece: the exact length narrows to one file, and
  three sampled pieces lying wholly inside it (first, middle, last) prove the bytes. A same-length
  file with other bytes (another encode of the same size) is never adopted: qBittorrent would
  "repair" it into the torrent's file. A file no whole piece lies inside proves nothing and is left
  out. The rounded sizes still order the candidates (`candidateScore`: a size within rounding of
  one file first, then the packs by how close they are to the files together), and a step reads at
  most `foundFetchesPerStep` `.torrent` files.
- **The anime only picks the search.** Nyaa can't be searched by size, so a file's anime is guessed
  from its name, then each folder's up to the scanned one: the last check's anime first, then
  AniList's answers for the name's title part (`nyaa.ReleaseTitle`), the most specific title
  winning, a tie leaving it unknown. A wrong guess costs a search and finds nothing; the user can
  set the anime by hand (for the whole folder at once).
- **Adopted where it is.** The user said "no moving". A folder right inside the library keeps the
  library implicit (`RootPath` empty), like every library placement
  ([#154](154-several-download-roots-each-placement-records-its.md)). A placement's paths are relative to a root,
  so the root is the parent of the deepest folder holding all the torrent's matched files, and that
  folder is the `SeriesDir`: pruning stops at its parent, never at the scanned folder's. No
  `SeriesID`: the user's folder name must not name the series' next downloads (`pinSeriesDir`) nor
  pick their root (`rootOrder`). `PlacementRequest.Existing` maps each matched torrent path to the
  file's current path; `planFiles` keeps those and skips every other file of the torrent (an extra,
  an episode the user deleted): only what is on disk is adopted, nothing downloads.
- **Added from its `.torrent` file.** The torrent may be years old with nobody seeding it: a magnet
  would never get its file list. Uploaded, qBittorrent has it at once and seeds it back to life. A
  torrent qBittorrent already has, in any category, is refused (`ErrAlreadyInClient`): taking it
  over would point its own data elsewhere.
- **qBittorrent must see the file first.** `SeesFile` lists the folder as qBittorrent sees it
  through the path map, read only: a qBittorrent in Docker that doesn't see it would recheck 0% and
  download the whole torrent again into its own view of the path. The file fails with the reason.
- **Complete from the start, records up front.** The files are whole, so the placement is
  `Completed` once planned: a file deleted later stops the torrent with the missing-file warning
  ([#139](139-a-direct-mode-file-deleted-outside-the-app-is.md)) instead of fetching it. The records
  carry `LibraryPaths` (the matched videos) and `DirectLibrary`, so organize finalizes and returns
  before the NFO and the `download_completed` webhook: adopting 200 files notifies nothing. An
  episode the app already has is not recorded again; a torrent with no new episode is not adopted.
  Episode numbers come from the torrent's own file names, which no rename touched. The release is
  recorded with origin `found` ([#150](150-what-a-torrent-was-is-recorded-once-per-info-hash.md)).
- **The torrent's other files are skipped, and read as unticked.** `planFiles` sets `Skipped` on
  every file the user doesn't have, so coverage adoption never claims those episodes and a re-add
  of the torrent for one answers `EPISODE_FILE_UNTICKED`
  ([#165](165-a-torrents-files-are-chosen-with-qbittorrents-file.md)): they download from another
  release, or the user ticks the file on the torrent.
- **The records are ordinary, only the files are kept.** A found record is `Found`, not
  `ManuallyManaged` ([#121](121-the-blacklist-deletes-what-the-daemon-downloaded.md)): the user
  asked to keep the found *files*, and otherwise let the app manage them. So with
  `auto_delete_downloads` on, a watched or dropped anime's found records and torrent go like any
  other's; `keep_found_files` keeps the files on disk, and the Found files list still shows what was
  adopted then.
- **keep_found_files.** Deleting is spread over many paths (watched cleanup, list status, a manual
  delete, find again, a failed or stalled torrent, the orphan sweep, Shoko pack trimming, unticking
  a file). Rather than a check in each caller, the two primitives refuse: `RemovePlacedFiles` and
  `QBitBackend.Remove` (which forgets the placement and keeps the data) for a `Protected` placement,
  plus the three paths that delete by other means: the record loop of `removeEpisodesAndLinks`
  (its placement may be gone, hence `EpisodeStruct.Found`), `dropPackFiles` and
  `ChooseTorrentFiles`. The setting is read live: off, the files are the app's like its own
  downloads, as the user asked. `torrents` can't import `files`, so `ApplyNyaaSettings` pushes it on
  every `LoadConfigs`, like the nyaa settings. On by default: the safer side.
- **The search queue's budget** ([#191](191-the-search-queue-runs-the-online-searches-on-its.md)).
  A big folder is dozens of anime. One anime's online search is one search of the budget, taken
  only when no episode's search is due, with the same spacing and windows. The stored rows are
  judged with the anime's `TitleSet`, not the scrapers' predicates
  ([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)): they only pick which `.torrent`
  files to read, and the hashes decide. What costs no search
  runs at once: a torrent the user named, the stored daily sweeps
  ([#190](190-a-check-matches-the-stored-daily-sweep-not-nyaa.md)), the candidates of a search
  made in the last 12 hours. The `.torrent` files are kept in `nyaa-files/` forever, like the file lists (rows of the
  `nyaa_files` table since [#218](218-app-state-lives-in-one-sqlite-database-one-row-per.md))
  ([#163](163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)): a torrent never changes. The
  worker takes `verificationMu` only for the adoption itself (records, placement, add).

**Don't "fix" by:**
- matching by name or by Nyaa's rounded size alone: renamed files and one-decimal sizes match the
  wrong release, and qBittorrent then overwrites the user's file with it;
- adding the found torrent by magnet: an unseeded torrent never gets its file list;
- moving the files into the library, or setting the placement's root to a download root: the user
  said no moving;
- giving the placement the series id: the user's folder would name the series' later downloads;
- leaving the placement incomplete until qBittorrent finishes: a file deleted later would be
  fetched again, and a restart during the recheck loses the completion event;
- letting organize fill the library paths: every adopted file would fire `download_completed`;
- guarding deletes in each caller instead of the primitives: a new delete path would miss it;
- running the found files' online searches outside the search queue's slot, or before the
  episodes' searches: the budget is the user's, and their episodes come first;
- adopting a torrent qBittorrent already has under another category.

**Amendment (2026-12-07, the review's P7):** a Nyaa outage is no answer about the files. While Nyaa
answered the `.torrent` files with errors, `foundStep` reported work done on every step and read
the same candidate again: the worker looked again a second later, forever, and the queued episode
searches never got their turn. A torrent the user named was marked unmatched ("holds no file of
exactly this size") and an online search Nyaa didn't answer marked the anime's files unmatched for
lack of candidates. Now a found-files request Nyaa doesn't answer (`matchFoundCandidates`'
`nyaaDown`, or `categoryFallback.unanswered` for the online search) stops the found files for
`queueErrorWait`, as a queued search that could not run (`foundNyaaDownUntil`, in memory: a
restart costs one more try), leaves the step to the search queue, and marks nothing; the online
search runs again after the wait. Tests: `TestFoundStep_BacksOffWhileNyaaIsDown`,
`TestFoundStep_NamedTorrentStaysWaitingWhileNyaaIsDown`,
`TestFoundStep_UnansweredSearchMarksNothingUnmatched`. Don't "fix" by retrying at once (it starves
the queue) or by reading an empty unanswered search as "no torrent".

**Amendment (2026-12-07, see [#269](269-the-found-files-search-ignores-the-download-limits.md)):**
the online search judges no release by the download limits: a pack over the ceiling, a dead one
or one the anime's filters refuse ends the category walk like any release, so it becomes a
candidate. Adopting one needs no `ask_first` OK: nothing of it downloads. The ignore list doesn't
apply either ([#288](288-the-found-files-online-search-skips-the-release.md)): a `[Raw]` or `[Dub]`
release holding the user's file is a candidate like any other.

**Amendment (2026-12-07, see [#271](271-an-animes-found-file-candidates-live-in-the-found.md)):**
"the candidates of a search made in the last 12 hours" are kept in the `found_candidates` table,
not only in memory: a restart within the 12 hours doesn't search Nyaa again.

**Amendment (2026-12-07, see [#270](270-a-found-file-shoko-recognized-takes-its-anime-from.md)):**
with Shoko on, a file Shoko recognized takes its anime from Shoko before any name is read: the
Shoko file by its path in an import folder and its size, its regular episode, and the series mapped
to AniList by the Shoko match's own rules read backwards. What doesn't add up to one anime is left to
the names.

**Amendment (2026-12-09, see [#278](278-the-found-files-online-search-keeps-the-singles-of.md)):**
the online search keeps the single-episode releases of the episodes the unmatched files' names
give, in the same one anime search, where it used to offer packs alone; only its packs count, toward
the pagination floor and the category walk, so it reads the pages and categories it read before.
The names still only pick candidates: the length and the hashes decide.

**Amendment (2026-12-09, see [#279](279-the-found-files-category-walk-goes-on-while-a.md)):**
"one anime's online search is one search of the budget" holds while its files match in the
categories searched so far. When none of their torrents holds a file, the next Nyaa category is
searched in a later slot, each category once per set, until one matches a file or none is left; a
file left over is unmatched with the categories searched as the reason.

**Amendment (2026-12-09, see [#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)):**
what was read is kept per file: a file that joins its anime while the set is fresh (a scan of
another folder, Set anime, a new scan of its own folder) is read against every candidate, and a
walked category that never asked for its episode is searched again for it, in a slot of its own.
"Each category once per set" holds for the walk itself.

**Amendment (see [#284](284-every-path-that-adds-a-torrent-into-the-library.md)):** the found
files' steps, the ones that cost no search included, wait while the library fails the check's gate
(on record and missing, or not writable), even for files outside the library: an adoption writes
records only the check follows, and the check is stopped. They run on the first look that finds the
library back; their files' state is left as it was.
