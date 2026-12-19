package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	"github.com/taurzon5/Nyaanchiver/src/internal/datadir"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const configFileName = "config.json"
const downloadedEpsFileName = "downloaded_episodes"
const blockedEpsFileName = "blocked_episodes"
const animeSettingsFileName = "anime_settings"
const standaloneAnimesFileName = "standalone_animes"

// anilistCacheFileName holds the snapshot of the anilist package's caches. Opaque bytes to files on
// purpose: the snapshot's schema belongs to anilist, and going through here as []byte is what keeps
// files from having to import anilist just to persist its cache.
const anilistCacheFileName = "anilist_cache"

// animeIDsFileName is the table of the mark that the saved anime ids are AniList media ids, written
// in the same transaction as the records it speaks of (decisions/263). No file of that name ever
// existed: the table imports nothing.
const animeIDsFileName = "anime_ids"

// animeIDMark is the anime_ids table's one record. MediaIDs: every saved anime id is a media id and
// no entry-id copy of a record is left (decisions/263, decisions/264).
type animeIDMark struct {
	MediaIDs bool `json:"media_ids"`
}

// EpisodeKey identifies an episode. It's (anime, episode number) and not the AniList airingSchedule
// node id, because that id doesn't exist for every episode: AniList keeps a schedule window per
// media and drops the old ones, so One Piece 1 to 1122 and every old anime had no id at all — and
// therefore couldn't be downloaded (see decisions/052).
type EpisodeKey struct {
	AnimeID int `json:"anime_id"`
	Episode int `json:"episode"`
}

func (e EpisodeStruct) Key() EpisodeKey {
	return EpisodeKey{AnimeID: e.AnimeID, Episode: e.EpisodeNumber}
}

type EpisodeStruct struct {
	AnimeID            int       `json:"anime_id"`
	AnimeTotalEpisodes int       `json:"anime_total_episodes,omitempty"`
	AnimeName          string    `json:"anime_name,omitempty"`
	EpisodeHash        string    `json:"episode_hash"`
	EpisodeName        string    `json:"episode_name"`
	EpisodeNumber      int       `json:"episode_number"`
	DownloadDate       time.Time `json:"download_date"`
	ManuallyManaged    bool      `json:"manually_managed,omitempty"`
	// IsBatch marks episodes that came from a batch/movie torrent (multiple episodes share
	// one EpisodeHash; library files keep raw names, never Jellyfin-renamed).
	IsBatch bool `json:"is_batch,omitempty"`
	// BatchStart/BatchEnd are the pack's REAL range at download time, in the entry's LOCAL numbering.
	// Without it the detail screen rebuilt the range from the min/max of the SAVED episodes, which are
	// only the pending ones: a 01-11 pack downloaded with 5 episodes already watched showed up as
	// "6-11".
	//
	// The range comes from the torrent NAME when the name carries it and, when it doesn't, from the
	// file list of the Nyaa detail page (decisions/084). Zero means UNKNOWN — an old record, or
	// neither source resolved it — and never "1..total": that guess was read as a declared range and
	// spread made-up coverage to the series' other cours. Whoever displays it falls back to the
	// min/max.
	BatchStart int `json:"batch_start,omitempty"`
	BatchEnd   int `json:"batch_end,omitempty"`
	// TorrentSize is the size Nyaa announced for the torrent, in bytes, 0 when unknown (an old record
	// or a hand-pasted magnet). The disk guard needs it for a torrent still waiting in the queue: the
	// client only learns BytesTotal from the metadata, which a queued torrent may not have fetched
	// (decisions/101).
	TorrentSize int64 `json:"torrent_size,omitempty"`
	// LibraryPaths are the episode's files in the library, recorded by JobOrganize (hardlinks
	// into a per-entry folder for a record from hardlink mode, before it was removed). Empty means "not yet organized" — the marker JobOrganize uses to fire
	// the completion webhook and write-back exactly once (idempotent across restarts).
	LibraryPaths []string `json:"library_paths,omitempty"`
	// TorrentReleased marks a record whose torrent left the client on purpose with its files kept:
	// disable_seeding right after organize, Shoko moving the files, or the first start without the
	// built-in client (daemon.RetireRain). The episode lives in the library, so the torrent missing
	// from qBittorrent is not a loss: without the flag the pass reads it as one and downloads the
	// episode again. Stays true if disable_seeding is turned off later.
	TorrentReleased bool `json:"torrent_released,omitempty"`
	// HandedToShoko marks a record whose files went to Shoko: its download root is one of Shoko's
	// import folders (ShokoPathMap), so Shoko imports (and may move) them while the torrent keeps
	// seeding; the app never deletes them. The episode stays downloaded for the app; the anime page says "Waiting
	// for Shoko" until Shoko has a file for it (decisions/152).
	HandedToShoko bool `json:"handed_to_shoko,omitempty"`
	// AnimeSeason is the season number extracted from the AniList titles at download/adopt
	// time. Organize does not call AniList; a restart pack uses the Sxx markers on the
	// files themselves, and this field is the matching entry identity.
	AnimeSeason *int `json:"anime_season,omitempty"`
	// SeriesOffset is anilist.Series.Offset for this entry at download/adopt time (PREQUEL
	// chain episode count). Organize slices a multi-season/cour pack with (offset, offset+total].
	// Zero is season/cour 1. Old records omit it and Organize keeps the whole torrent.
	SeriesOffset int `json:"series_offset,omitempty"`
	// DirectLibrary marks a record organized from a placement (every record since hardlink mode
	// went): its LibraryPaths are the torrent's own files under <Series>/Season NN/, not hardlinks
	// in a per-entry folder. The
	// series tvshow.nfo is written by organize, so BackfillShowNFOs leaves these records alone.
	DirectLibrary bool `json:"direct_library,omitempty"`
	// Found marks a record adopted from a file already on disk (decisions/215): the user's file,
	// matched to its Nyaa torrent, never downloaded by the app. With keep_found_files on, nothing
	// the app does deletes its files.
	Found bool `json:"found,omitempty"`
}

type WebhookPreset struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	Events  []string          `json:"events"`
	// AnimeSources narrows the webhook to the animes of some accounts and/or the standalone ones:
	// "anilist:<user>", "mal:<user>", "standalone". Empty = every anime (the behavior before the
	// field existed). An anime matches when ANY of its sources is listed; see
	// notifications.SourceResolver for what an anime's sources are.
	AnimeSources []string `json:"anime_sources,omitempty"`
}

type NotificationsConfig struct {
	Webhooks []WebhookPreset `json:"webhooks"`
	// BatchWindowSeconds groups the events of one window into a single webhook. 0 disables grouping
	// (one webhook per event, the original behavior). It exists because a library backfill fires one
	// `download_completed` per torrent and blows the quota of services like ntfy.sh — see
	// decisions/047.
	BatchWindowSeconds int `json:"batch_window_seconds"`
}

type Config struct {
	CompletedAnimePath string   `json:"completed_anime_path"`
	AnilistUsername    string   `json:"anilist_username,omitempty"`
	AnilistUsernames   []string `json:"anilist_usernames"`
	// MALUsernames are MyAnimeList accounts used as LIST sources only (status + progress);
	// everything else still comes from AniList — see decisions/095.
	MALUsernames  []string `json:"mal_usernames"`
	CheckInterval int      `json:"check_interval"`
	// RecentShelfDays is how long a downloaded, still-unwatched episode stays on the Status page's
	// Recents shelf (GET /animes' "recent"). 0 turns the shelf off; at most 30.
	RecentShelfDays int `json:"recent_shelf_days"`
	// MaxEpisodesPerAnime limits how many episodes of an anime exist at the same time, and applies
	// ONLY on the episode-by-episode path: a batch is a single torrent, so limiting records wouldn't
	// limit bytes or files in the library (decisions/048). 0 means NO CEILING (see
	// effectiveMax/windowEnd in daemon/episodes.go).
	MaxEpisodesPerAnime int `json:"max_episodes_per_anime"`
	// MaxBatchTorrentSizeGB / MaxEpisodeTorrentSizeGB drop torrents above the ceiling from the search,
	// in GiB. 0 disables. The pack one is the ONLY pack guard since eligibility stopped being an
	// episode count: 100 fits a complete pack of a seasonal series in 1080p and doesn't fit a complete
	// One Piece pack — for a long series what passes is a partial pack.
	MaxBatchTorrentSizeGB   float64 `json:"max_batch_torrent_size_gb"`
	MaxEpisodeTorrentSizeGB float64 `json:"max_episode_torrent_size_gb"`
	// MinSeeders drops from the search any torrent with fewer seeders than this. 0 disables. The
	// default is 3, not 1: 1 only bars the literally dead torrent (which without a floor is a valid
	// candidate and even gets picked when it's the episode's only result), and a single seeder
	// stalls often.
	MinSeeders int `json:"min_seeders"`
	// MaxSearchPages is the ceiling of Nyaa pages per search. The search only goes down to the next
	// page while it has few accepted candidates, so the ceiling is a limit, not a fixed cost. <= 1
	// means searching only page 1.
	MaxSearchPages int `json:"max_search_pages"`
	// NyaaRequestDelaySeconds is the minimum gap between two Nyaa page requests (search pages and
	// torrent detail pages), across every search of the pass. 0 disables the wait.
	NyaaRequestDelaySeconds float64 `json:"nyaa_request_delay_seconds"`
	// NyaaSections is which of Nyaa's anime categories the search reads (english, non-english, raw)
	// and whether it keeps trusted uploaders only. The categories are a fallback, in that fixed order:
	// a later one is searched only when the earlier ones found nothing. A download queue can have its
	// own (DownloadQueue.NyaaSections); the others follow this one (decisions/180).
	NyaaSections nyaa.Sections `json:"nyaa_sections"`
	// TypedAliases lets the anime page (and `animes aliases add`) take extra names to match an anime
	// by. Off by default: aliases then come only from accepted reviews (decisions/173).
	TypedAliases bool `json:"typed_aliases"`
	// KeepFoundFiles keeps the files adopted from disk (decisions/215) out of every delete: the app
	// seeds them and records their episodes, but no watched-episode cleanup, removal, find again or
	// pack trimming deletes them. Off, they are the app's like its own downloads. On by default.
	KeepFoundFiles bool `json:"keep_found_files"`
	// LogLevel is the lowest level daemon.log and the console keep: debug, info, warn, error, or
	// empty for the default (info; debug in a dev run). Applied at once on every config read, so a
	// save takes effect without a restart (decisions/222).
	LogLevel string `json:"log_level"`
	// LogMaxSizeMB, LogMaxFiles and LogMaxAgeDays bound what is kept of daemon.log: it rotates at
	// LogMaxSizeMB, and the gzipped rotated files are kept up to LogMaxFiles of them and LogMaxAgeDays
	// old. 0 is the default (20 MB, 10 files, 90 days).
	LogMaxSizeMB  int `json:"log_max_size_mb"`
	LogMaxFiles   int `json:"log_max_files"`
	LogMaxAgeDays int `json:"log_max_age_days"`
	// SweepHour is the local hour of the daily sweep, which reads the uploads Nyaa listed since the
	// last one (decisions/190). 0 = midnight.
	SweepHour int `json:"sweep_hour"`
	// SweepCatchUpDays is how far back a sweep reads at most: after downtime it reads back to the
	// last upload it read, never past this. Older episodes are left to the search queue.
	SweepCatchUpDays int `json:"sweep_catch_up_days"`
	// SweepKeepDays is how long the sweeps stay stored (the sweeps table), for the local look of
	// an anime just added (decisions/194).
	SweepKeepDays int `json:"sweep_keep_days"`
	// SearchQueueBudget is how many anime searches the search queue runs per SearchQueuePeriod,
	// spread evenly over the open hours (decisions/191). One search is one anime's whole online
	// search, every title variant, category and page it takes.
	SearchQueueBudget int `json:"search_queue_budget"`
	// SearchQueuePeriod is the budget's period: day, week, month or year.
	SearchQueuePeriod string `json:"search_queue_period"`
	// SearchQueueWindows are the hours the search queue may search in. Empty = any time.
	SearchQueueWindows []SearchWindow `json:"search_queue_windows"`
	// SearchQueueAfterHours is how long after it aired an episode the sweep hasn't brought joins the
	// search queue.
	SearchQueueAfterHours int `json:"search_queue_after_hours"`
	// AiringPick is when an airing episode is picked (decisions/192): "upgrade" (the first release,
	// then an HEVC/AV1 encode once one is out; until the upgrades are built it picks like "sweep"),
	// "sweep" (whatever the sweep brings) or "wait" (only once Nyaa was read AiringWaitHours after it
	// aired, then from every release stored since).
	AiringPick      string `json:"airing_pick"`
	AiringWaitHours int    `json:"airing_wait_hours"`
	// RightAwayAiring reads Nyaa's RSS feed on every check and picks an airing episode at once
	// instead of waiting for the sweep (decisions/193). A download queue can override it
	// (DownloadQueue.RightAway).
	RightAwayAiring bool `json:"right_away_airing"`
	// DownloadOPED takes a finished anime's creditless openings and endings on their own, into its
	// series' Extras folder, once its episodes are downloaded (decisions/211). A download queue
	// (DownloadQueue.OPED) and the anime itself (AnimeSettings.OPED) can override it. Off by default.
	DownloadOPED bool `json:"download_op_ed"`
	// MinFreeDiskGB is the slack the disk guard keeps on the library volume, in GiB (2^30).
	// Adding a torrent is refused when free - reserved would fall below this. 0 disables the
	// policy; a torrent bigger than free - reserved is still refused (decisions/093).
	MinFreeDiskGB int `json:"min_free_disk_gb"`
	// DiskCheck is the disk guard's switch (decisions/198): off, no free-space floor and no counting of
	// what the queued torrents still have to write; a torrent bigger than all the free space is still
	// refused. Independent of AskFirst. A pointer so a Config built in code (tests, nil field) keeps
	// the guard on: only a saved false turns it off (DiskCheckOn).
	DiskCheck *bool `json:"disk_check"`
	// AskFirst holds a download over AskFirstAboveGB GiB for the user's OK instead of starting it
	// (decisions/196): the episodes wait for it, listed in To review and on the anime's page.
	// A hand pick never asks.
	AskFirst        bool    `json:"ask_first"`
	AskFirstAboveGB float64 `json:"ask_first_above_gb"`
	// FiltersWhenNotStated is the filters' default for a field the release name leaves out
	// (NotStatedModes, decisions/201); a filter can pick its own.
	FiltersWhenNotStated string `json:"filters_when_not_stated"`
	// KnownGroups are the groups with one fixed pipeline the default mode reads unstated fields from
	// (decisions/201).
	KnownGroups       []KnownGroup `json:"known_groups"`
	EpisodeRetryLimit int          `json:"episode_retry_limit"`
	// MaxConcurrentDownloads limits how many INCOMPLETE torrents download at the same time; the excess
	// waits in qBittorrent's queue, which the app sets only with qbittorrent_manage_settings
	// (decisions/144). 0 disables the limit. Seeding never counts.
	//
	// No migration needed: LoadConfigs deserializes ON TOP of DefaultConfig(), so a config.json
	// older than this field already loads with the default.
	MaxConcurrentDownloads int `json:"max_concurrent_downloads"`
	// DisableSeeding is "almost no upload": every torrent is held at
	// QBittorrentDisableSeedingUploadKiB while it downloads (qBittorrent can't refuse uploads,
	// decisions/144), and leaves qBittorrent as soon as it is organized, its files kept: they are
	// the library. See decisions/119.
	DisableSeeding bool `json:"disable_seeding"`
	// Backups (decisions/261): config.json, auth.json and state.db in one zip, every
	// BackupIntervalHours while something changed, before a new version first runs, before a
	// restore, and by hand. BackupKeep newest are kept (0 keeps all). BackupFolder empty is
	// <data folder>/backups; another disk gives a copy that survives the data folder's.
	BackupEnabled       bool   `json:"backup_enabled"`
	BackupIntervalHours int    `json:"backup_interval_hours"`
	BackupKeep          int    `json:"backup_keep"`
	BackupFolder        string `json:"backup_folder"`
	// CheckForUpdates lets the daemon ask GitHub once a day for the latest release (the update badge
	// and update_available). false = no request ever leaves; whoever installs from a container image
	// already hears about updates from there.
	CheckForUpdates bool `json:"check_for_updates"`
	// UpdateChannel is which releases the update check and the built-in updater follow: "" is
	// automatic (pre-release while the running version is one, else stable), or "stable" or
	// "pre-release", which reads the release list (decisions/282).
	UpdateChannel string `json:"update_channel"`
	// AutoUpdate requests the newest release on the channel as soon as the check finds it, once no
	// verification check runs, where the built-in updater is installed (decisions/280,
	// decisions/282). Off by default.
	AutoUpdate            bool     `json:"auto_update"`
	DeleteWatchedEpisodes bool     `json:"delete_watched_episodes"`
	WatchedEpisodesToKeep int      `json:"watched_episodes_to_keep"`
	ExcludedList          string   `json:"excluded_list,omitempty"`
	ExcludedLists         []string `json:"excluded_lists"`
	// DownloadCustomLists makes every anime in these AniList custom lists download, whatever its list
	// status: Planning, Paused, Completed and Dropped too (the user's choice, 2026-11-26). An
	// excluded list still wins, and being in the list keeps the anime out of status deletion.
	// AniList only: MyAnimeList has no custom lists (decisions/162).
	DownloadCustomLists    []CustomListSource `json:"download_custom_lists"`
	RenameFilesForJellyfin bool               `json:"rename_files_for_jellyfin"`
	DownloadStatuses       []string           `json:"download_statuses"`
	DownloadMediaStatuses  []string           `json:"download_media_statuses"`
	DeleteStatuses         []string           `json:"delete_statuses"`
	// AnimeIDsAreMediaIDs marks that daemon.MigrateAnimeIDsToMedia already converted the saved
	// AnimeIDs from ENTRY id (MediaList, per account) to MEDIA id (see decisions/043). A copy for
	// older versions: the migration reads state.db's anime_ids mark, written with the records, which
	// a fresh config.json can't lose (decisions/263). The default is false on purpose: a config.json
	// older than this field deserializes on top of the default and needs to migrate. On a new install
	// the migration runs with nothing to do and turns the field on in the first pass.
	AnimeIDsAreMediaIDs bool                `json:"anime_ids_are_media_ids"`
	Notifications       NotificationsConfig `json:"notifications"`
	Priorities          nyaa.Priorities     `json:"priorities"`
	// AutoDeleteDownloads governs the torrents the app places in the library (every torrent it adds:
	// qBittorrent writes each one straight to its <Series>/Season NN/ path and seeds from there):
	// false = keep forever, no automatic path deletes them, and max_episodes_per_anime is ignored
	// (LiftsEpisodeLimit). true = the usual deletion rules apply, and deleting also stops the seed
	// (the library file is the torrent's data). There is no library_mode any more: an old config's
	// "hardlink" turns this on once, on load (decisions/159).
	AutoDeleteDownloads bool `json:"auto_delete_downloads"`
	// IncompleteFiles: "part" (default) writes "<name>.part" and renames on
	// completion, so the media server never scans a half-written episode; "in_place" writes the
	// final name from the start.
	IncompleteFiles string `json:"incomplete_files"`
	// EpisodeNumbering (with RenameFilesForJellyfin): how a split cour sharing one
	// Season NN folder is named. "season" (default) continues the season's numbering (Part 2
	// episode 1 = S02E13); "entry" keeps the AniList entry's own numbers plus a part tag.
	EpisodeNumbering string `json:"episode_numbering"`
	// IncompletePath: an existing folder on a fast drive where torrents download
	// before their files move into the library, so a library on a slow or SMR disk only ever takes
	// one sequential write per file (decisions/141). Empty = off: torrents write straight to the
	// library. The app never creates this folder (ProbeIncompleteFolder).
	IncompletePath string `json:"incomplete_path"`
	// DownloadRoots are the folders torrents download into, in fill order (the direct-library-mode
	// spec, PR 2). Empty = one root, completed_anime_path, named "library". See Config.Roots and
	// decisions/154.
	DownloadRoots []DownloadRoot `json:"download_roots"`
	// BooksEnabled turns books on (the books spec, section 11): the reading lists are read, the titles
	// checked and their volumes downloaded. Off by default. Titles can be added by hand either way, and
	// nothing downloads on its own while it is off; a release picked by hand or a title's search now
	// still does, unless BooksHandDownloads is off too (decisions/240).
	BooksEnabled bool `json:"books_enabled"`
	// BooksHandDownloads lets a book release picked by hand, and a title's search now, download while
	// books are off. On by default; off with books off, no book downloads at all (decisions/240). With
	// books on it changes nothing.
	BooksHandDownloads bool `json:"books_hand_downloads"`
	// BookStatuses are the reading-list statuses whose titles are followed, on AniList's MANGA list
	// and MAL's manga list, as download_statuses for anime. Empty reads no reading list: only the
	// titles added by hand are followed.
	BookStatuses []string `json:"book_statuses"`
	// BookFormats are the formats wanted per kind ("manga", "light_novel"), preferred first: a release
	// with a volume in several formats takes the first one listed (the books spec, section 2). A kind
	// it doesn't list takes nyaa.DefaultBookFormats'; case doesn't matter.
	BookFormats map[string][]string `json:"book_formats,omitempty"`
	// BookReadVolumes downloads the volumes already read too (the default: it's a library); false
	// takes only those past the reading progress (the lowest across the lists the title is on).
	BookReadVolumes bool `json:"book_read_volumes"`
	// BookLeftList is what happens to a title that leaves the reading lists while the app runs:
	// BookLeftKeep (its files stay, it isn't followed), BookLeftDelete (its book torrents and files
	// go) or BookLeftFollow (it stays followed, as if added by hand).
	BookLeftList string `json:"book_left_list"`
	// BookCountExisting counts the volumes already in a title's series folder as owned, read from the
	// file names: an existing Komga library isn't downloaded again.
	BookCountExisting bool `json:"book_count_existing"`
	// BookMaxPackGB is the size ceiling of a book release per kind ("manga", "light_novel"), in GiB:
	// the only size gate books have (no ask-first). Missing kinds take the defaults (60, 2).
	BookMaxPackGB map[string]float64 `json:"book_max_pack_gb,omitempty"`
	// BookSearchQueue puts the book titles' searches in the shared search queue, after the anime
	// entries and from its budget.
	BookSearchQueue bool `json:"book_search_queue"`
	// BookSearchBudget is a books worker's own searches per day, apart from the shared queue's; 0
	// runs no books worker.
	BookSearchBudget int `json:"book_search_budget"`
	// BookSweepLiterature makes the daily sweep read English Literature too, which each book check
	// matches offline: new volumes arrive with no search.
	BookSweepLiterature bool `json:"book_sweep_literature"`
	// BookDailyScan downloads the new English Literature uploads of each daily sweep that pass the
	// BookScan* filters, whatever title they are (the books spec, section 9, "the firehose"). Off by
	// default. It makes the sweep read English Literature even with BookSweepLiterature off.
	BookDailyScan bool `json:"book_daily_scan"`
	// BookScanKinds are the kinds the daily scan takes, read from each release's files: "manga",
	// "light_novel". Empty takes none.
	BookScanKinds []string `json:"book_scan_kinds"`
	// BookScanFormats keeps only the releases whose taken files are in one of these formats ("cbz",
	// "epub"…); empty takes any format book_formats ticks.
	BookScanFormats []string `json:"book_scan_formats"`
	// BookScanMinMB and BookScanMaxMB are the release sizes the daily scan takes, in MiB; 0 is no
	// bound. book_max_pack_gb still caps every book release.
	BookScanMinMB int `json:"book_scan_min_mb"`
	BookScanMaxMB int `json:"book_scan_max_mb"`
	// BookScanOfficialOnly takes only official releases: a name that says "(Digital)" or a
	// publisher, and isn't a fan translation or a scan.
	BookScanOfficialOnly bool `json:"book_scan_official_only"`
	// BookScanExclude are words that keep a release out when its name holds one, case ignored.
	BookScanExclude []string `json:"book_scan_exclude"`
	// BookScanAniList makes the daily and past scans search AniList for each new title: a match is
	// filed under AniList's title and followed. Off by default: the scans make no AniList request,
	// and a release is filed by its details site's title or its own (decisions/291).
	BookScanAniList bool `json:"book_scan_anilist"`
	// BookScanDetails looks each new title up on Kitsu (decisions/294) for the name to file it under,
	// its volume count and whether it is a one-shot, so every group's release of a series lands in
	// one folder. On by default; a failed lookup files by the release's own title.
	BookScanDetails bool `json:"book_scan_details"`
	// BookScanUnmatched, with BookScanAniList on, takes a release AniList doesn't know too, filed as
	// with AniList off; off, only AniList's matches are taken. It changes nothing with AniList off.
	BookScanUnmatched bool `json:"book_scan_unmatched"`
	// IncompleteMinFreeDiskGB is MinFreeDiskGB for the IncompletePath volume, in GiB. Only checked
	// when that folder is on another filesystem than the library.
	IncompleteMinFreeDiskGB int `json:"incomplete_min_free_disk_gb"`
	// QBittorrentURL is the WebUI address of the user's own qBittorrent 5.0+ ("http://127.0.0.1:8080"),
	// the app's only torrent client: it ships none (decisions/021).
	QBittorrentURL string `json:"qbittorrent_url"`
	// QBittorrentUsername and QBittorrentPassword sign in when there is no API key. The password is
	// a secret: GET /config answers SecretPlaceholder instead of it (MaskSecrets).
	QBittorrentUsername string `json:"qbittorrent_username"`
	QBittorrentPassword string `json:"qbittorrent_password"`
	// QBittorrentAPIKey is used instead of the user and password when set (Web API 2.14.1+, made in
	// qBittorrent's WebUI). A secret, like the password.
	QBittorrentAPIKey string `json:"qbittorrent_api_key"`
	// QBittorrentCategory is the category every torrent of the app gets in qBittorrent. The app only
	// lists, controls and deletes torrents in it, so a qBittorrent shared with other uses is left
	// alone.
	QBittorrentCategory string `json:"qbittorrent_category"`
	// QBittorrentPathMap translates paths between the app and qBittorrent when they see the library
	// at different paths (Docker, a share mounted on two machines). Empty = identical paths.
	QBittorrentPathMap []PathMapping `json:"qbittorrent_path_map"`
	// QBittorrentManageSettings lets the app set the qBittorrent settings that are global, not per
	// torrent: for now its download queue, from MaxConcurrentDownloads. Off (the default, for a
	// qBittorrent also used for other things), qBittorrent's own queue applies (decisions/144).
	QBittorrentManageSettings bool `json:"qbittorrent_manage_settings"`
	// QBittorrentDisableSeedingUploadKiB is disable_seeding's upload limit per torrent with
	// qBittorrent, in KiB/s. qBittorrent can't refuse uploads (0 is unlimited there), and the limit
	// also carries the download's own requests, so a download runs at most a few hundred times it.
	// At least 1 (decisions/144).
	QBittorrentDisableSeedingUploadKiB int `json:"qbittorrent_disable_seeding_upload_kib"`
	// ShokoEnabled turns on the Shoko integration (the Shoko spec): episodes already in the user's
	// Shoko library are never searched or downloaded, and the anime page shows them as In Shoko.
	ShokoEnabled bool `json:"shoko_enabled"`
	// ShokoURL is the Shoko Server's address, e.g. http://127.0.0.1:8111.
	ShokoURL string `json:"shoko_url"`
	// ShokoAPIKey is the key Shoko gave the app at sign-in (POST /shoko/login); the password is
	// never saved. A secret, like the qBittorrent password: masked by GET /config, kept by a PUT
	// that sends the placeholder only for the same address (decisions/143).
	ShokoAPIKey string `json:"shoko_api_key"`
	// ShokoRefreshHours is how often the app reads what is new in Shoko. The first sync reads
	// everything, later ones only the files imported since.
	ShokoRefreshHours int `json:"shoko_refresh_hours"`
	// ShokoWatch follows Shoko's changes as they happen (its SignalR events): a file linked to an
	// episode or deleted refreshes that series within seconds, instead of at the next refresh.
	// ShokoRefreshHours stays, newer-only; a reconnection catches up on deletions and unlinks
	// (decisions/148).
	ShokoWatch bool `json:"shoko_watch"`
	// ShokoFullResyncDays reads all of Shoko again every that many days, on the pass that finds it
	// due: the newer-only refresh never sees a file deleted or unlinked in Shoko, and the live
	// events miss an unlink (decisions/148). 0 = never on its own (the Full resync button stays).
	ShokoFullResyncDays int `json:"shoko_full_resync_days"`
	// ShokoFullPacks ("Download Full Megapacks"): a pack chosen for the missing episodes downloads
	// whole, so it also brings the episodes the user has in Shoko. On (the default), the app records
	// every episode of the pack as its own (decisions/149); off, it removes those unneeded episodes:
	// skipped with qBittorrent, deleted once downloaded otherwise (decisions/153). An anime
	// overrides it (AnimeSettings.ShokoPackEpisodes, Config.KeepsShokoPackEpisodes).
	ShokoFullPacks bool `json:"shoko_full_packs"`
	// ShokoPathMap is each folder as the app and Shoko see it, when one of them runs in Docker or on
	// another machine. A download folder is one of Shoko's import folders when its path, translated
	// through the longest matching prefix, is one or lies inside one; the app reads those folders
	// from Shoko and never manages them (decisions/152). Empty = identical paths.
	ShokoPathMap []ShokoPathMapping `json:"shoko_path_map"`
	// KeepRemovedReleaseCards keeps the anime page's card of a torrent that is gone (watched and
	// pruned, deleted), marked removed, from what the releases table recorded. Off, a card goes with its
	// torrent (the release-filters spec §9, decisions/150).
	KeepRemovedReleaseCards bool `json:"keep_removed_release_cards"`
	// The in-app browser (internal/browser; the in-app browser spec). BrowserIdleStopMinutes stops
	// it that long after its last viewer left; 0 keeps it running until stopped.
	BrowserIdleStopMinutes int `json:"browser_idle_stop_minutes"`
	// BrowserGatheredDays keeps a gathered title or link that long after it was last seen; 0 keeps
	// everything until cleared. A starred or sent release stays until removed.
	BrowserGatheredDays int `json:"browser_gathered_days"`
	// BrowserAccess is how KasmVNC is reached: "random" (a password made at each start, known only
	// to the app's proxy; the default), "password" (BrowserPassword) or "none".
	BrowserAccess string `json:"browser_access"`
	// BrowserPassword is the user's own KasmVNC password, with BrowserAccess "password". A secret,
	// like the qBittorrent password.
	BrowserPassword string `json:"browser_password"`
	// BrowserLAN also opens KasmVNC on the machine's other addresses, at BrowserLANPort over TLS
	// with a self-signed certificate. Needs BrowserAccess "password": a random password can't be
	// typed, and none would leave the browser open to the whole LAN.
	BrowserLAN     bool `json:"browser_lan"`
	BrowserLANPort int  `json:"browser_lan_port"`
	// BrowserQuality is the picture KasmVNC's web client asks for: "medium" (KasmVNC's own default,
	// which shrinks to 960x540 while the page moves), "high" (the default), "extreme" or
	// "lossless". The Browser page passes it in the frame's address; read at each page load.
	BrowserQuality string `json:"browser_quality"`
}

// In-app browser access modes (config.json's browser_access); internal/browser has the same.
const (
	BrowserAccessRandom   = "random"
	BrowserAccessPassword = "password"
	BrowserAccessNone     = "none"
)

// BrowserQualities are browser_quality's values, in KasmVNC's preset order.
var BrowserQualities = []string{"medium", "high", "extreme", "lossless"}

// ShokoPathMapping is one folder as each side sees it: the app at App, Shoko at Shoko.
type ShokoPathMapping struct {
	App   string `json:"app"`
	Shoko string `json:"shoko"`
}

// PathMapping is one folder as each side sees it: the app at App, qBittorrent at QBittorrent.
type PathMapping struct {
	App         string `json:"app"`
	QBittorrent string `json:"qbittorrent"`
}

// The option values of incomplete_files and episode_numbering.
const (
	IncompleteFilesPart    = "part"
	IncompleteFilesInPlace = "in_place"
	EpisodeNumberingSeason = "season"
	EpisodeNumberingEntry  = "entry"
)

// DefaultQBittorrentURL is qBittorrent's own default WebUI address, on this machine. An empty
// qbittorrent_url means it, on load and on save (decisions/159).
const DefaultQBittorrentURL = "http://127.0.0.1:8080"

// SecretPlaceholder stands in for a saved secret (the qBittorrent password and API key) in what
// GET /config returns. A PUT that sends it back keeps the saved value (KeepSecrets), so the web UI
// and `config set` never need the secret itself to save the rest of the config.
const SecretPlaceholder = "__saved__"

// DiskCheckOn reports the disk guard's switch: on unless disk_check is saved as false
// (decisions/198).
func (c *Config) DiskCheckOn() bool { return c.DiskCheck == nil || *c.DiskCheck }

// BackupSettings are the backup_* fields, as the backup package reads them (decisions/261).
func (c *Config) BackupSettings() backup.Settings {
	return backup.Settings{Enabled: c.BackupEnabled, IntervalHours: c.BackupIntervalHours, Keep: c.BackupKeep, Folder: c.BackupFolder}
}

// CustomListSource is one AniList custom list whose anime download: the account as
// "anilist:<username>" (the key the webhook sources and the dashboard filter use) and the list's
// name. The name belongs to one account, so a bare name would match a list of the same name on
// every account.
type CustomListSource struct {
	Account    string `json:"account"`
	CustomList string `json:"custom_list"`
}

// CustomListsOf returns the names of the custom lists included for an AniList username.
func (c *Config) CustomListsOf(username string) []string {
	var lists []string
	for _, s := range c.DownloadCustomLists {
		if s.Account == "anilist:"+username && strings.TrimSpace(s.CustomList) != "" {
			lists = append(lists, strings.TrimSpace(s.CustomList))
		}
	}
	return lists
}

// DownloadRoot is one folder direct mode downloads into: a name the user picks (what an anime's
// override and the status page show), an absolute path, and how far its drive fills.
type DownloadRoot struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// MinFreeGB is how many GiB this folder's drive keeps free: it takes new torrents until a
	// torrent would leave less, then the next folder in the list does. nil = min_free_disk_gb
	// (decisions/154).
	MinFreeGB *int `json:"min_free_gb,omitempty"`
	// Kind is what the folder takes: RootKindAnime ("" for every folder from before the field) or
	// RootKindBooks, manga and light novels in the Komga layout. A torrent never goes to a folder of
	// the other kind (decisions/228).
	Kind string `json:"kind,omitempty"`
	// BookKinds narrows a books folder to some kinds of book: "manga", "light_novel". Absent (every
	// folder from before the field) takes both (decisions/295).
	BookKinds []string `json:"book_kinds,omitempty"`
	// Layout is where a books folder puts a series: RootLayoutKindFolders ("", the default) in
	// Manga/<Series> or Light Novels/<Series>, or RootLayoutFlat straight in the folder,
	// <folder>/<Series> (decisions/295).
	Layout string `json:"layout,omitempty"`
}

// The layouts of a books folder.
const (
	RootLayoutKindFolders = ""
	RootLayoutFlat        = "flat"
)

// TakesBook says whether a folder takes a book of this kind ("manga", "light_novel"): a books folder
// with no book_kinds takes both.
func (r DownloadRoot) TakesBook(kind string) bool {
	return r.IsBooks() && (len(r.BookKinds) == 0 || slices.Contains(r.BookKinds, kind))
}

// The kinds of download folder (the books spec, section 8).
const (
	RootKindAnime = "anime"
	RootKindBooks = "books"
)

// IsBooks says whether the folder takes books.
func (r DownloadRoot) IsBooks() bool { return r.Kind == RootKindBooks }

// LibraryRootName is the name of the one root a config without download_roots has.
const LibraryRootName = "library"

// Roots returns the folders new ANIME torrents can go to, in fill order: download_roots of kind
// anime, else the library (completed_anime_path) alone, named LibraryRootName (decisions/154). A
// list holding only books folders leaves the library to anime, as an empty list does
// (decisions/228).
func (c *Config) Roots() []DownloadRoot {
	var out []DownloadRoot
	for _, r := range c.DownloadRoots {
		if !r.IsBooks() {
			out = append(out, r)
		}
	}
	if len(out) > 0 {
		return out
	}
	return []DownloadRoot{{Name: LibraryRootName, Path: c.CompletedAnimePath}}
}

// HasAnimeRoots says whether download_roots lists anime folders, so the library is no root by
// itself.
func (c *Config) HasAnimeRoots() bool {
	for _, r := range c.DownloadRoots {
		if !r.IsBooks() {
			return true
		}
	}
	return false
}

// BookRoots returns the folders new book torrents can go to, in fill order: download_roots of kind
// books. None means books have nowhere to go (decisions/228).
func (c *Config) BookRoots() []DownloadRoot {
	var out []DownloadRoot
	for _, r := range c.DownloadRoots {
		if r.IsBooks() {
			out = append(out, r)
		}
	}
	return out
}

// BookRootsFor is the books folders that take this kind of book, in fill order (decisions/295).
func (c *Config) BookRootsFor(kind string) []DownloadRoot {
	var out []DownloadRoot
	for _, r := range c.DownloadRoots {
		if r.TakesBook(kind) {
			out = append(out, r)
		}
	}
	return out
}

// AllRoots is Roots then BookRoots: every folder the app downloads into, for what must see them all
// (the disk status, qBittorrent's folder test and path map, the incomplete folder's probe).
func (c *Config) AllRoots() []DownloadRoot {
	return append(c.Roots(), c.BookRoots()...)
}

// RootMinFreeGB is how many GiB the root at path keeps free: its own min_free_gb, else
// min_free_disk_gb (the library's, and any path that is no root).
func (c *Config) RootMinFreeGB(path string) int {
	for _, r := range c.AllRoots() {
		if r.Path == path && r.MinFreeGB != nil {
			return *r.MinFreeGB
		}
	}
	return c.MinFreeDiskGB
}

// RootNamed is the root called name, of either kind, if there is one.
func (c *Config) RootNamed(name string) (DownloadRoot, bool) {
	for _, r := range c.AllRoots() {
		if r.Name == name {
			return r, true
		}
	}
	return DownloadRoot{}, false
}

// SecretConfigKeys are the config.json keys MaskSecrets hides: what `config set` must not print
// back either (decisions/143). TestSecretConfigKeysMatchMaskSecrets fails when MaskSecrets masks a
// key this list doesn't name.
var SecretConfigKeys = []string{"qbittorrent_password", "qbittorrent_api_key", "shoko_api_key", "browser_password"}

// MaskSecrets returns a copy of the config with every saved secret replaced by SecretPlaceholder.
func (c *Config) MaskSecrets() *Config {
	out := *c
	if out.QBittorrentPassword != "" {
		out.QBittorrentPassword = SecretPlaceholder
	}
	if out.QBittorrentAPIKey != "" {
		out.QBittorrentAPIKey = SecretPlaceholder
	}
	if out.ShokoAPIKey != "" {
		out.ShokoAPIKey = SecretPlaceholder
	}
	if out.BrowserPassword != "" {
		out.BrowserPassword = SecretPlaceholder
	}
	return &out
}

// ErrShokoNeedsSignIn is KeepSecrets refusing to reuse the saved Shoko key for another address.
var ErrShokoNeedsSignIn = errors.New("the Shoko address changed: sign in to Shoko again")

// ErrSecretNeedsRetyping is KeepSecrets refusing to reuse a saved secret for another address.
var ErrSecretNeedsRetyping = errors.New("the qBittorrent address changed: type the password (and the API key) again")

// KeepSecrets puts back, from saved, every secret that c still carries as SecretPlaceholder — but
// only for the saved qBittorrent address. With another address it refuses (ErrSecretNeedsRetyping):
// otherwise anyone who can reach the web UI could point the address at their own server and have
// the daemon sign in there with the saved password (decisions/143).
func (c *Config) KeepSecrets(saved *Config) error {
	if saved == nil {
		return nil
	}
	sameURL := sameQBittorrentURL(c.QBittorrentURL, saved.QBittorrentURL)
	for _, pair := range []struct{ field, saved *string }{
		{&c.QBittorrentPassword, &saved.QBittorrentPassword},
		{&c.QBittorrentAPIKey, &saved.QBittorrentAPIKey},
	} {
		if *pair.field != SecretPlaceholder {
			continue
		}
		if !sameURL && *pair.saved != "" {
			return ErrSecretNeedsRetyping
		}
		*pair.field = *pair.saved
	}
	if c.ShokoAPIKey == SecretPlaceholder && strings.TrimSpace(c.ShokoURL) == "" {
		// The address cleared: that is signing out of Shoko, so the key goes too.
		c.ShokoAPIKey = ""
	}
	if c.ShokoAPIKey == SecretPlaceholder {
		if !sameQBittorrentURL(c.ShokoURL, saved.ShokoURL) && saved.ShokoAPIKey != "" {
			return ErrShokoNeedsSignIn
		}
		c.ShokoAPIKey = saved.ShokoAPIKey
	}
	// The browser's password guards only the browser on this machine: no address to tie it to.
	if c.BrowserPassword == SecretPlaceholder {
		c.BrowserPassword = saved.BrowserPassword
	}
	return nil
}

// sameQBittorrentURL compares two server addresses (qBittorrent or Shoko) loosely: case, spaces and a
// trailing slash aside.
func sameQBittorrentURL(a, b string) bool {
	norm := func(u string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(u), "/")) }
	return norm(a) == norm(b)
}

// LiftsEpisodeLimit reports whether max_episodes_per_anime is ignored: keep forever
// (auto_delete_downloads off), which downloads every aired episode and deletes none. A former
// hardlink install loads with auto_delete_downloads on, so it keeps its limit (decisions/137,
// decisions/159).
func (c *Config) LiftsEpisodeLimit() bool {
	return !c.AutoDeleteDownloads
}

// KeepsShokoPackEpisodes reports whether a pack chosen for this anime keeps the episodes the user
// has in Shoko (records them, decisions/149) rather than removing them (decisions/153): the
// anime's own setting, else shoko_full_packs.
func (c *Config) KeepsShokoPackEpisodes(s AnimeSettings) bool {
	switch s.ShokoPackEpisodes {
	case ShokoPackDownload:
		return true
	case ShokoPackRemove:
		return false
	}
	return c.ShokoFullPacks
}

// ShokoPath is appPath as Shoko sees it, through the longest matching prefix of shoko_path_map.
// No match, or no map, leaves it as it is.
func (c *Config) ShokoPath(appPath string) string {
	return mapShokoPath(appPath, c.ShokoPathMap, true)
}

// AppPathFromShoko is a path Shoko reports, as the app sees it: the map the other way.
func (c *Config) AppPathFromShoko(shokoPath string) string {
	return mapShokoPath(shokoPath, c.ShokoPathMap, false)
}

func mapShokoPath(path string, maps []ShokoPathMapping, toShoko bool) string {
	best, bestLen := -1, -1
	for i, m := range maps {
		from := m.App
		if !toShoko {
			from = m.Shoko
		}
		from = strings.TrimRight(from, `/\`)
		if from != "" && UnderFolder(path, from) && len(from) > bestLen {
			best, bestLen = i, len(from)
		}
	}
	if best < 0 {
		return path
	}
	from, to := maps[best].App, maps[best].Shoko
	if !toShoko {
		from, to = to, from
	}
	// The rest of the path takes to's separators: Shoko may run on Windows (decisions/248).
	return torrents.SwapPathPrefix(path, from, to)
}

// UnderFolder reports whether path is folder or lies inside it. Either separator counts (Shoko may
// run on Windows), and a trailing one is ignored: Shoko reports "/import/".
func UnderFolder(path, folder string) bool {
	path, folder = strings.TrimRight(path, `/\`), strings.TrimRight(folder, `/\`)
	if path == "" || folder == "" {
		return false
	}
	return path == folder || strings.HasPrefix(path, folder+"/") || strings.HasPrefix(path, folder+`\`)
}

// StagingPath is where new torrents download before moving into the library: IncompletePath, ""
// for none (decisions/145).
func (c *Config) StagingPath() string {
	return c.IncompletePath
}

// UsePartFiles reports whether incomplete files are written under a .part name.
func (c *Config) UsePartFiles() bool {
	return c.IncompleteFiles != IncompleteFilesInPlace
}

// LegacyDownloadDirName is the folder inside the library where hardlink mode downloaded and seeded,
// until it was removed with the built-in client (decisions/031). The app never creates it any more.
// The first start without that client removes from it only the files the library holds under
// another name (daemon.RetireRain); what is left there (a pack's other seasons, extras) is the
// user's, and the library sweep skips it.
const LegacyDownloadDirName = ".torrents"

type AnimeSettings struct {
	// Progress is the MANUAL progress, and exists for the standalone anime: GetMediaByID returns a
	// fixed Progress: 0, and without progress nothing is ever "watched", the pruning never runs and
	// the rotation of successive packs has nothing to move it. Absent reads as 0, which is the earlier
	// behavior. A list anime never uses this field: there its list (AniList or MyAnimeList) rules.
	Progress int `json:"progress,omitempty"`
	// Shoko is a Shoko match set by hand on the anime page, in place of the one worked out from the
	// MAL id (decisions/146); nil = automatic.
	Shoko *ShokoMatch `json:"shoko,omitempty"`
	// ShokoPackEpisodes overrides shoko_full_packs for this anime: ShokoPackDownload keeps the
	// episodes in Shoko a pack brings, ShokoPackRemove removes them; empty = the global setting
	// (decisions/153).
	ShokoPackEpisodes string `json:"shoko_pack_episodes,omitempty"`
	// Root is the name of the download root this anime's new torrents go to, ahead of the fill
	// order (decisions/154); nil = no override. A root with no space falls through to the others.
	Root *string `json:"root,omitempty"`
	// Blacklisted is set while the user has the anime on the app's blacklist (decisions/155); nil =
	// not blacklisted. Separate from excluded_lists, which is an AniList custom list.
	Blacklisted *Blacklisting `json:"blacklisted,omitempty"`
	// Aliases are more names the anime is searched and matched by (decisions/173): learned when a
	// held release is accepted, or typed while typed_aliases is on.
	Aliases []Alias `json:"aliases,omitempty"`
	// OPED overrides the anime's queue and download_op_ed: take its creditless openings and
	// endings (true) or not (false); nil follows the queue (decisions/211).
	OPED *bool `json:"op_ed,omitempty"`
}

// Alias is one more name of an anime. Typed ones count only while typed_aliases is on; learned
// ones always do.
type Alias struct {
	Name  string    `json:"name"`
	Typed bool      `json:"typed,omitempty"`
	At    time.Time `json:"at"`
}

// MatchAliases are the alias names the search and the matcher use now.
func (s AnimeSettings) MatchAliases(typedOn bool) []string {
	var out []string
	for _, a := range s.Aliases {
		if !a.Typed || typedOn {
			out = append(out, a.Name)
		}
	}
	return out
}

// AddAlias adds a name unless the anime already has it (same letters, any case); false when it did.
func (s *AnimeSettings) AddAlias(name string, typed bool, at time.Time) bool {
	name = strings.TrimSpace(name)
	if name == "" || slices.ContainsFunc(s.Aliases, func(a Alias) bool { return strings.EqualFold(a.Name, name) }) {
		return false
	}
	s.Aliases = append(s.Aliases, Alias{Name: name, Typed: typed, At: at})
	return true
}

// RemoveAlias drops a name (any case); false when the anime has no such alias.
func (s *AnimeSettings) RemoveAlias(name string) bool {
	n := len(s.Aliases)
	s.Aliases = slices.DeleteFunc(s.Aliases, func(a Alias) bool { return strings.EqualFold(a.Name, strings.TrimSpace(name)) })
	return len(s.Aliases) != n
}

// Blacklisting is an anime on the app's blacklist: the pass skips it whole (no AniList lookup, no
// search, no download, no automatic delete) and its files stay where they are (decisions/155).
type Blacklisting struct {
	At time.Time `json:"at"`
	// Name, Cover and Format are kept for the Blacklist page: an anime deleted and blacklisted has
	// no record left to read them from.
	Name   string `json:"name,omitempty"`
	Cover  string `json:"cover,omitempty"`
	Format string `json:"format,omitempty"`
	// Paused holds the unfinished torrents the blacklist paused, and only those: lifting it resumes
	// them, and a torrent the user had paused before stays paused.
	Paused []string `json:"paused,omitempty"`
}

// BlacklistedIDs is the set of anime on the app's blacklist, out of every anime's settings.
func BlacklistedIDs(all map[int]AnimeSettings) map[int]bool {
	ids := make(map[int]bool)
	for id, s := range all {
		if s.Blacklisted != nil {
			ids[id] = true
		}
	}
	return ids
}

// The values of AnimeSettings.ShokoPackEpisodes.
const (
	ShokoPackDownload = "download"
	ShokoPackRemove   = "remove"
)

// ShokoMatch is a Shoko match set by hand: the series and the offset (the anime's episode N is the
// series' episode N+Offset), or None for "this anime is not in Shoko".
type ShokoMatch struct {
	SeriesID int  `json:"series_id,omitempty"`
	Offset   int  `json:"offset,omitempty"`
	None     bool `json:"none,omitempty"`
}

// FileManager keeps config.json, a file the user can read and edit, and the state tables of the data
// folder's database: downloaded_episodes, blocked_episodes, anime_settings, standalone_animes and
// anilist_cache, each imported once from the file of the same name (decisions/218).
type FileManager struct {
	fs               FileSystem
	configPath       string
	episodes         *state.Table
	blockedEpisodes  *state.Table
	animeSettings    *state.Table
	standaloneAnimes *state.Table
	anilistCache     *state.Table
	animeIDs         *state.Table
	mu               sync.Mutex
	// readOnly is a manager made in a run that promised to write nothing to the data folder
	// (state.SetReadOnly, the --debug-anime run): config.json is read and never written.
	readOnly bool
	// lastConfig is config.json as this manager last read or wrote it; nil until the first. A file
	// gone after that is not a first run: it is written back from here (decisions/262).
	lastConfig []byte
}

// ApplyNyaaSettings pushes to the nyaa package the config fields it consumes, and to torrents
// keep_found_files (decisions/215). Called on EVERY
// return of LoadConfigs — nyaa can't import files (cycle), so the config reaches it by push, never
// by read. restore puts the previous values back; the golden set (daemon/golden_test.go) uses it,
// so it replays with exactly what LoadConfigs pushes.
func ApplyNyaaSettings(config *Config) (restore func()) {
	restores := []func(){
		nyaa.SetPriorities(config.Priorities),
		nyaa.SetMaxSearchPages(config.MaxSearchPages),
		nyaa.SetMaxBatchTorrentSizeGB(config.MaxBatchTorrentSizeGB),
		nyaa.SetRequestDelay(config.NyaaRequestDelaySeconds),
		torrents.SetKeepFoundFiles(config.KeepFoundFiles),
	}
	return func() {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
	}
}

// applyPushed pushes what LoadConfigs read to the packages that can't read the config: the nyaa and
// torrents settings, and the log level and rotation (decisions/222).
func applyPushed(config *Config) {
	ApplyNyaaSettings(config)
	ApplyLogSettings(config)
}

// ApplyLogSettings applies log_level and the log_* rotation fields to the running logger. An
// unknown level is logged and leaves the level as it was; PUT /config refuses one.
func ApplyLogSettings(config *Config) {
	err := logger.Configure(config.LogLevel, logger.Rotation{
		MaxSizeMB: config.LogMaxSizeMB, MaxFiles: config.LogMaxFiles, MaxAgeDays: config.LogMaxAgeDays,
	})
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Ignoring log_level in config.json")
	}
}

// DefaultConfig is what a fresh install starts with, and what LoadConfigs deserializes on top of.
// The golden set (daemon/golden_test.go) also runs on it, so its outcomes never depend on whoever
// recorded them.
func DefaultConfig() *Config {
	// Library default: ~/Animes. If home doesn't exist (container without HOME), it stays "" and the
	// config remains "incomplete" as before, requiring the user to fill it in.
	completedPath := ""
	if home, err := os.UserHomeDir(); err == nil {
		completedPath = filepath.Join(home, "Animes")
	}

	return &Config{
		CompletedAnimePath: completedPath,
		AnilistUsernames:   []string{},
		MALUsernames:       []string{},
		CheckInterval:      10,
		RecentShelfDays:    3,
		// Off for a new install: every aired episode downloads. A saved value stays (LoadConfigs
		// unmarshals over these defaults), so an existing install keeps its limit (decisions/158).
		MaxEpisodesPerAnime:   0,
		MaxBatchTorrentSizeGB: 100,
		// Passes a WEB-DL (~1.4 GB) and a BD encode (~2 GB), bars a BDRemux (~6-8 GB).
		MaxEpisodeTorrentSizeGB: 5,
		MinSeeders:              3,
		MaxSearchPages:          5,
		NyaaSections:            nyaa.DefaultSections(),
		SweepHour:               0,
		SweepCatchUpDays:        30,
		SweepKeepDays:           30,
		SearchQueueBudget:       200,
		SearchQueuePeriod:       SearchPeriodDay,
		SearchQueueWindows:      []SearchWindow{},
		SearchQueueAfterHours:   24,
		AiringPick:              AiringPickUpgrade,
		AiringWaitHours:         6,
		MinFreeDiskGB:           10,
		DiskCheck:               new(true),
		// Normal season packs start on their own; big BD packs and megapacks wait (the procurement
		// spec, step 5).
		AskFirst:               true,
		AskFirstAboveGB:        50,
		FiltersWhenNotStated:   NotStatedSmartAndGroups,
		KnownGroups:            DefaultKnownGroups(),
		EpisodeRetryLimit:      5,
		MaxConcurrentDownloads: 3,
		DeleteWatchedEpisodes:  true,
		CheckForUpdates:        true,
		KeepFoundFiles:         true,
		BooksHandDownloads:     true,
		BackupEnabled:          true,
		BackupIntervalHours:    24,
		BackupKeep:             10,
		LogMaxSizeMB:           logger.DefaultRotation.MaxSizeMB,
		LogMaxFiles:            logger.DefaultRotation.MaxFiles,
		LogMaxAgeDays:          logger.DefaultRotation.MaxAgeDays,
		// DeleteWatchedEpisodes comes on by default: with no slack the episode disappears as soon as it's
		// marked watched. Two forgive "I marked it by mistake" and "I wanted to rewatch".
		WatchedEpisodesToKeep:   2,
		ExcludedLists:           []string{},
		DownloadCustomLists:     []CustomListSource{},
		DownloadStatuses:        []string{"CURRENT", "REPEATING"},
		BookStatuses:            []string{"CURRENT", "PLANNING"},
		BookReadVolumes:         true,
		BookLeftList:            BookLeftKeep,
		BookCountExisting:       true,
		BookSearchQueue:         true,
		BookSweepLiterature:     true,
		BookScanKinds:           []string{"manga", "light_novel"},
		BookScanFormats:         []string{},
		BookScanExclude:         []string{},
		BookScanUnmatched:       true,
		BookScanDetails:         true,
		DownloadMediaStatuses:   []string{"RELEASING", "FINISHED"},
		DeleteStatuses:          []string{},
		Notifications:           NotificationsConfig{Webhooks: []WebhookPreset{}, BatchWindowSeconds: 60},
		Priorities:              nyaa.DefaultPriorities(),
		DownloadRoots:           []DownloadRoot{},
		IncompleteFiles:         IncompleteFilesPart,
		IncompleteMinFreeDiskGB: 10,
		EpisodeNumbering:        EpisodeNumberingSeason,
		// The name from before the rename to Nyaanchiver, kept: the category is how the app finds
		// its torrents in qBittorrent (decisions/227).
		QBittorrentCategory: "autoanimedownloader",
		QBittorrentPathMap:  []PathMapping{},
		ShokoPathMap:        []ShokoPathMapping{},
		// qBittorrent's own defaults: its WebUI on this machine, user admin. Only the password
		// (or an API key) is the user's to type.
		QBittorrentURL:                     DefaultQBittorrentURL,
		QBittorrentUsername:                "admin",
		QBittorrentDisableSeedingUploadKiB: 16,
		ShokoRefreshHours:                  24,
		ShokoWatch:                         true,
		ShokoFullResyncDays:                30,
		ShokoFullPacks:                     true,
		KeepRemovedReleaseCards:            true,
		BrowserIdleStopMinutes:             15,
		BrowserGatheredDays:                30,
		BrowserAccess:                      BrowserAccessRandom,
		BrowserLANPort:                     6901,
		BrowserQuality:                     "high",
	}
}

// NewManager builds the manager of config.json at configPath. Each state path names the table (in
// the database of its folder) and the old file that table imports once, read and renamed through fs.
func NewManager(fs FileSystem, configPath, episodesPath, blockedEpisodesPath, animeSettingsPath, standaloneAnimesPath string) *FileManager {
	table := func(path string, kind state.Kind, parse state.ParseFunc) *state.Table {
		return state.ForFile(path, kind, parse).ReadingWith(fs.ReadFile, fs.Rename)
	}
	return &FileManager{
		fs:               fs,
		configPath:       configPath,
		episodes:         table(episodesPath, state.List, parseEpisodeRows),
		blockedEpisodes:  table(blockedEpisodesPath, state.List, parseBlockedRows),
		animeSettings:    table(animeSettingsPath, state.Map, state.ParseMap[int, AnimeSettings](state.IntKey)),
		standaloneAnimes: table(standaloneAnimesPath, state.List, state.ParseList(standaloneKey)),
		// Derived, not one more parameter: no caller needs to choose where the AniList cache lives, and
		// the constructor already has six positional ones.
		anilistCache: table(filepath.Join(filepath.Dir(configPath), anilistCacheFileName), state.Doc, parseAnilistCacheRow),
		animeIDs:     table(filepath.Join(filepath.Dir(configPath), animeIDsFileName), state.Doc, state.ParseDoc[animeIDMark]()),
		readOnly:     state.ReadOnly(),
	}
}

func episodeKeyString(k EpisodeKey) string { return fmt.Sprintf("%d:%d", k.AnimeID, k.Episode) }

func episodeRowKey(_ int, ep EpisodeStruct) string { return episodeKeyString(ep.Key()) }

func blockedRowKey(_ int, k EpisodeKey) string { return episodeKeyString(k) }

func standaloneKey(_ int, id int) string { return strconv.Itoa(id) }

// parseEpisodeRows imports downloaded_episodes, JSONL.
func parseEpisodeRows(data []byte) ([]state.Row, error) {
	episodes, err := ParseEpisodes(string(data))
	if err != nil {
		return nil, err
	}
	return state.Encode(episodes, episodeRowKey)
}

// parseBlockedRows imports blocked_episodes. The old format, an array of AniList node ids, imports
// as no rows, with the warning loading it always gave (decisions/052).
func parseBlockedRows(data []byte) ([]state.Row, error) {
	var keys []EpisodeKey
	if err := json.Unmarshal(data, &keys); err != nil {
		var legacyIDs []int
		if json.Unmarshal(data, &legacyIDs) == nil {
			logger.Logger.Warn().
				Int("count", len(legacyIDs)).
				Msg("Discarding legacy blocked_episodes file: AniList airing-node ids can no longer be resolved to episodes")
			return nil, nil
		}
		return nil, err
	}
	return state.Encode(keys, blockedRowKey)
}

// parseAnilistCacheRow imports anilist_cache as it is: its bytes are opaque to files.
func parseAnilistCacheRow(data []byte) ([]state.Row, error) {
	return []state.Row{{Key: "", Body: data}}, nil
}

func NewDefaultFileManager() (*FileManager, error) {
	fs := NewOSFileSystem()
	configsFolderPath, err := datadir.Path()
	if err != nil {
		return nil, err
	}

	configPath := filepath.Join(configsFolderPath, configFileName)
	episodesPath := filepath.Join(configsFolderPath, downloadedEpsFileName)
	blockedEpisodesPath := filepath.Join(configsFolderPath, blockedEpsFileName)
	animeSettingsPath := filepath.Join(configsFolderPath, animeSettingsFileName)
	standaloneAnimesPath := filepath.Join(configsFolderPath, standaloneAnimesFileName)

	return NewManager(fs, configPath, episodesPath, blockedEpisodesPath, animeSettingsPath, standaloneAnimesPath), nil
}

// ConfigExists says whether a config.json already exists on disk. It's used to detect the first
// run, so it must be checked BEFORE the first LoadConfigs — which creates the file with the
// defaults when it doesn't exist.
func (m *FileManager) ConfigExists() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, err := m.fs.Stat(m.configPath)
	return err == nil
}

// LegacyTorrentClient is the torrent_client key config.json still carries from before rain was
// dropped: "builtin", "qbittorrent", or "" when the file or the key is missing (a config written
// before the key existed ran rain too). Read once at boot, before anything rewrites the file,
// for daemon.RetireRain.
func (m *FileManager) LegacyTorrentClient() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := m.fs.ReadFile(m.configPath)
	if err != nil {
		return ""
	}
	var raw struct {
		TorrentClient string `json:"torrent_client"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return ""
	}
	return raw.TorrentClient
}

func (m *FileManager) LoadConfigs() (*Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	config := DefaultConfig()

	_, err := m.fs.Stat(m.configPath)
	missing := os.IsNotExist(err)
	if missing && m.lastConfig == nil {
		if !m.readOnly {
			if err := m.saveConfigsLocked(config); err != nil {
				return nil, fmt.Errorf("failed to save default config: %w", err)
			}
		}
		applyPushed(config)
		return config, nil
	} else if err != nil && !missing {
		return nil, fmt.Errorf("failed to stat config file: %w", err)
	}

	var file []byte
	if missing {
		file, err = m.writeBackVanishedConfigLocked()
	} else {
		file, err = m.fs.ReadFile(m.configPath)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	// An unreadable config.json is the user's settings, refused and left as it is: the defaults
	// written over it would lose them, and their library path would wipe every record's library
	// paths (decisions/254, decisions/034). An empty one is most likely a save cut short.
	if len(strings.TrimSpace(string(file))) == 0 {
		return nil, &UnreadableConfigError{Path: m.configPath, Empty: true}
	}
	if err := json.Unmarshal(file, config); err != nil {
		return nil, configParseError(m.configPath, file, err)
	}
	m.lastConfig = file

	// Migrate deprecated excluded_list (string) → excluded_lists ([]string)
	if config.ExcludedList != "" && len(config.ExcludedLists) == 0 {
		for _, item := range strings.Split(config.ExcludedList, ",") {
			trimmed := strings.TrimSpace(item)
			if trimmed != "" {
				config.ExcludedLists = append(config.ExcludedLists, trimmed)
			}
		}
		config.ExcludedList = ""
		m.saveMigratedLocked(config)
	}

	if config.DownloadCustomLists == nil {
		config.DownloadCustomLists = []CustomListSource{}
	}
	if config.ExcludedLists == nil {
		config.ExcludedLists = []string{}
	}

	// Migrate deprecated anilist_username (string) → anilist_usernames ([]string)
	if config.AnilistUsername != "" && len(config.AnilistUsernames) == 0 {
		config.AnilistUsernames = []string{config.AnilistUsername}
		config.AnilistUsername = ""
		m.saveMigratedLocked(config)
	}

	if config.AnilistUsernames == nil {
		config.AnilistUsernames = []string{}
	}
	if config.MALUsernames == nil {
		config.MALUsernames = []string{}
	}

	// A range made stricter: episode_retry_limit 0 tried no magnet, so no episode downloaded one by
	// one, and saving it is refused now. Left on disk it would make every later save fail, so it
	// becomes 1, the nearest value that downloads (decisions/090).
	if config.EpisodeRetryLimit < 1 {
		config.EpisodeRetryLimit = 1
		m.saveMigratedLocked(config)
	}
	// library_mode is gone: direct is the only mode (decisions/159). A hardlink install had the usual
	// deletions and the per-anime episode limit, which in direct mode is auto_delete_downloads on
	// (LiftsEpisodeLimit), so its "hardlink" turns it on. Detected by shape and saved once, which
	// drops the key (decisions/090).
	var legacy struct {
		LibraryMode string `json:"library_mode"`
	}
	if json.Unmarshal(file, &legacy) == nil && legacy.LibraryMode == "hardlink" {
		config.AutoDeleteDownloads = true
		m.saveMigratedLocked(config)
	}
	// rc.4's daily scan matched on AniList always, and book_scan_unmatched false meant "only AniList's
	// matches". AniList matching is its own setting now, off by default (decisions/294): a config
	// from before it, with unmatched off, turns it on so it keeps meaning that. Detected by shape and
	// saved once, which writes book_scan_anilist (decisions/090).
	var scanShape struct {
		AniList   *bool `json:"book_scan_anilist"`
		Unmatched *bool `json:"book_scan_unmatched"`
	}
	if json.Unmarshal(file, &scanShape) == nil && scanShape.AniList == nil && scanShape.Unmatched != nil && !*scanShape.Unmatched {
		config.BookScanAniList = true
		m.saveMigratedLocked(config)
	}
	// A ranking saved before the audio-language criterion gets it at the front of each family, once:
	// the save writes "languages", which tells the next load it's done (decisions/233).
	var stored struct {
		Priorities json.RawMessage `json:"priorities"`
	}
	if json.Unmarshal(file, &stored) == nil && nyaa.UpgradeLanguage(&config.Priorities, stored.Priorities) {
		m.saveMigratedLocked(config)
	}
	if strings.TrimSpace(config.QBittorrentURL) == "" {
		config.QBittorrentURL = DefaultQBittorrentURL
	}
	// An address written by hand without its scheme reads with one; the next save writes it
	// (decisions/223).
	config.NormalizeURLs()

	applyPushed(config)
	return config, nil
}

// writeBackVanishedConfigLocked puts back the config.json this manager last read or wrote, gone
// since: a file deleted while the daemon runs is not a first run. The defaults in its place would
// drop every setting and name the default library, which the next connection reads as a swapped
// library, clearing every record's library paths (decisions/262, decisions/034). A read-only run
// keeps it in memory. A failed write is an error, never the defaults: every reader fails until the
// folder can be written again.
func (m *FileManager) writeBackVanishedConfigLocked() ([]byte, error) {
	logger.Logger.Warn().Str("path", m.configPath).
		Msg("config.json is gone while the daemon runs: writing back the settings it was running on")
	if m.readOnly {
		return m.lastConfig, nil
	}
	if err := m.writeAtomic(m.configPath, m.lastConfig); err != nil {
		return nil, fmt.Errorf("%s is gone and the settings in memory couldn't be written back: %w", m.configPath, err)
	}
	return m.lastConfig, nil
}

// configParseError names the file and, when the decoder says where, the line and column: the user
// fixes config.json in an editor.
func configParseError(path string, data []byte, err error) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	offset := int64(-1)
	switch {
	case errors.As(err, &syntaxErr):
		offset = syntaxErr.Offset
	case errors.As(err, &typeErr):
		offset = typeErr.Offset
	}
	bad := &UnreadableConfigError{Path: path, Err: err}
	if offset >= 1 && offset <= int64(len(data)) {
		// Offset counts the bytes read up to and including the one in error.
		before := data[:offset-1]
		bad.Line = 1 + strings.Count(string(before), "\n")
		bad.Column = len(before) - strings.LastIndex(string(before), "\n")
	}
	return bad
}

// UnreadableConfigError is a config.json that exists but can't be read: empty, or not JSON the
// Config takes. The daemon doesn't run on the defaults in its place (decisions/254): it opens the
// recovery page, where the user restores a backup or starts fresh (decisions/261).
type UnreadableConfigError struct {
	Path string
	// Empty: the file is empty or only spaces, most likely a save cut short.
	Empty bool
	// Missing: there is no config.json, but the data folder holds the app's records: deleted while
	// the daemon was stopped, not a first run (decisions/261).
	Missing bool
	// Line and Column of the error, 0 when the decoder doesn't say.
	Line, Column int
	Err          error
}

func (e *UnreadableConfigError) Error() string {
	switch {
	case e.Missing:
		return fmt.Sprintf("%s is missing, but the data folder holds the app's records: restore it from a backup, or start fresh", e.Path)
	case e.Empty:
		return fmt.Sprintf("%s is empty: restore it from a backup, or start fresh", e.Path)
	case e.Line > 0:
		return fmt.Sprintf("%s can't be read at line %d, column %d, fix or restore it: %v", e.Path, e.Line, e.Column, e.Err)
	default:
		return fmt.Sprintf("%s can't be read, fix or restore it: %v", e.Path, e.Err)
	}
}

func (e *UnreadableConfigError) Unwrap() error { return e.Err }

// saveMigratedLocked writes a config LoadConfigs migrated, once. A read-only run keeps the migration
// in memory: config.json may belong to a daemon of another version (decisions/218).
func (m *FileManager) saveMigratedLocked(config *Config) {
	if m.readOnly {
		return
	}
	if err := m.saveConfigsLocked(config); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save migrated config")
	}
}

func (m *FileManager) SaveConfigs(config *Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saveConfigsLocked(config)
}

// writeAtomic writes through a temp file + rename, so a reader (or a power loss mid-write) never
// sees the file truncated. config.json is rewritten whole on every save, so a direct WriteFile
// leaves a window where the file is half-written — that's how the old episodes file got corrupted.
// 0600: config.json holds the qBittorrent password and API keys, and other accounts on the machine
// have no business reading it (decisions/234); the rename keeps the temp file's mode. The temp file
// is flushed to the disk before the rename, and the folder after it: without that a power loss can
// leave the new name on an empty file (decisions/254).
func (m *FileManager) writeAtomic(path string, data []byte) error {
	tmpPath := path + ".tmp"
	_ = m.fs.Remove(tmpPath) // a leftover from a crash keeps its old mode: WriteFile sets it only on create
	durable, flushes := m.fs.(durableFS)
	write := m.fs.WriteFile
	if flushes {
		write = durable.WriteFileSynced
	}
	if err := write(tmpPath, data, 0600); err != nil {
		_ = m.fs.Remove(tmpPath)
		return fmt.Errorf("failed to write temp file %s: %w", tmpPath, err)
	}

	if err := m.fs.Rename(tmpPath, path); err != nil {
		_ = m.fs.Remove(tmpPath)
		return fmt.Errorf("failed to rename temp file %s: %w", tmpPath, err)
	}

	if flushes {
		// The file is in place either way; a folder that can't be flushed (Windows, some network
		// file systems) only leaves the rename to the file system's own journal.
		_ = durable.SyncDir(filepath.Dir(path))
	}
	return nil
}

// saveConfigsLocked performs an atomic write of config. Must be called with m.mu held.
func (m *FileManager) saveConfigsLocked(config *Config) error {
	if config == nil {
		return fmt.Errorf("config cannot be nil")
	}
	if m.readOnly {
		return fmt.Errorf("%s is read-only in this run", m.configPath)
	}

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := m.writeAtomic(m.configPath, data); err != nil {
		return err
	}
	m.lastConfig = data
	return nil
}

// The episode routines below do read-modify-write on the same table. The UI fires several of them in
// parallel (releasing/deleting several episodes at once) while the daemon organizes torrents, so
// all of them must hold m.mu — otherwise updates get lost and concurrent writes corrupt the file.
func (m *FileManager) LoadSavedEpisodes() ([]EpisodeStruct, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadSavedEpisodesLocked()
}

// loadSavedEpisodesLocked must be called with m.mu held.
func (m *FileManager) loadSavedEpisodesLocked() ([]EpisodeStruct, error) {
	rows, err := m.episodes.Rows()
	if err != nil {
		return nil, fmt.Errorf("failed to read episodes: %w", err)
	}

	episodes, err := state.Decode[EpisodeStruct](rows)
	if err != nil {
		return nil, fmt.Errorf("failed to parse episodes: %w", err)
	}

	if len(episodes) > 0 && episodes[0].DownloadDate.IsZero() {
		needsMigration := false
		for _, ep := range episodes {
			if ep.DownloadDate.IsZero() {
				needsMigration = true
				break
			}
		}
		if needsMigration {
			for i := range episodes {
				if episodes[i].DownloadDate.IsZero() {
					episodes[i].DownloadDate = time.Now()
				}
			}
			// The debug run reads without writing (decisions/218): the dates stay stamped in memory.
			if !state.ReadOnly() {
				if err := m.saveEpisodesLocked(episodes); err != nil {
					return nil, fmt.Errorf("failed to stamp the download date of old episodes: %w", err)
				}
			}
		}
	}

	return episodes, nil
}

func (m *FileManager) SaveEpisodesToFile(episodes []EpisodeStruct) error {
	if len(episodes) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	existingEpisodes, err := m.loadSavedEpisodesLocked()
	if err != nil {
		return fmt.Errorf("failed to load existing episodes: %w", err)
	}

	existingMap := make(map[EpisodeKey]bool)
	for _, ep := range existingEpisodes {
		existingMap[ep.Key()] = true
	}

	var newEpisodes []EpisodeStruct
	for _, ep := range episodes {
		if !existingMap[ep.Key()] {
			newEpisodes = append(newEpisodes, ep)
		}
	}

	if len(newEpisodes) == 0 {
		return nil
	}

	allEpisodes := append(existingEpisodes, newEpisodes...)

	return m.saveEpisodesLocked(allEpisodes)
}

// UpsertEpisodes updates existing saved episodes (matched by EpisodeKey) in place and
// appends any that are new. Unlike SaveEpisodesToFile, it overwrites existing records —
// used to write back LibraryPaths after a torrent is organized into the library.
func (m *FileManager) UpsertEpisodes(episodes []EpisodeStruct) error {
	if len(episodes) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	existing, err := m.loadSavedEpisodesLocked()
	if err != nil {
		return fmt.Errorf("failed to load existing episodes: %w", err)
	}

	updates := make(map[EpisodeKey]EpisodeStruct, len(episodes))
	for _, ep := range episodes {
		updates[ep.Key()] = ep
	}

	result := make([]EpisodeStruct, 0, len(existing)+len(episodes))
	seen := make(map[EpisodeKey]bool, len(existing))
	for _, ep := range existing {
		if updated, ok := updates[ep.Key()]; ok {
			result = append(result, updated)
			seen[ep.Key()] = true
		} else {
			result = append(result, ep)
		}
	}
	for _, ep := range episodes {
		if !seen[ep.Key()] {
			result = append(result, ep)
			seen[ep.Key()] = true
		}
	}

	return m.saveEpisodesLocked(result)
}

// RekeyAnimeIDs is the anime-id migration's write (daemon.MigrateAnimeIDsToMedia, decisions/043):
// every record whose AnimeID is a key of mediaByEntry moves to the media id it maps to, that entry's
// settings are copied to the media id, and the anime ids are marked as media ids, all in one
// transaction (decisions/263). A failure leaves nothing moved or copied; with nothing to move, it
// only marks. Returns how many records moved.
//
// A moved record keeps every other field and no copy stays under the old id: the id is part of a
// record's key, so UpsertEpisodes would add the moved record beside the old one. The settings'
// old keys stay: an orphan settings entry gets in no one's way.
func (m *FileManager) RekeyAnimeIDs(mediaByEntry map[int]int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	episodes, err := m.loadSavedEpisodesLocked()
	if err != nil {
		return 0, fmt.Errorf("failed to load existing episodes: %w", err)
	}
	settings, err := m.loadAllAnimeSettings()
	if err != nil {
		return 0, err
	}
	moved := 0
	for i := range episodes {
		if id, ok := mediaByEntry[episodes[i].AnimeID]; ok && id != episodes[i].AnimeID {
			episodes[i].AnimeID = id
			moved++
		}
	}
	// From the settings as loaded, so a copy never feeds another (an id that is an entry and a
	// media id), and in order, so two entries of one media copy the same way every run: the last
	// one wins.
	loaded := maps.Clone(settings)
	for _, entryID := range slices.Sorted(maps.Keys(loaded)) {
		if mediaID, ok := mediaByEntry[entryID]; ok && mediaID != entryID {
			settings[mediaID] = loaded[entryID]
		}
	}
	if err := m.saveMarkedLocked(episodes, settings); err != nil {
		return 0, err
	}
	return moved, nil
}

// DropMigrationCopies deletes the records the anime-id migration of the versions before 2026-12-07
// copied to the media id instead of moving (decisions/264): a record of a torrent under an entry id
// of mediaByEntry whose copy under the media id is there and alike in every other field
// (SameRecordButAnimeID). Records only: no file is touched, and the copy that stays points at the
// same files and torrent. A chain (an id that is both an entry and a media id of mediaByEntry) is
// left alone: the copy kept could be dropped too. The save marks the anime ids as media ids in the
// same transaction; with nothing to drop, it only marks. Returns how many went.
func (m *FileManager) DropMigrationCopies(mediaByEntry map[int]int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	episodes, err := m.loadSavedEpisodesLocked()
	if err != nil {
		return 0, fmt.Errorf("failed to load existing episodes: %w", err)
	}
	byKey := make(map[EpisodeKey]EpisodeStruct, len(episodes))
	for _, ep := range episodes {
		byKey[ep.Key()] = ep
	}
	isMedia := make(map[int]bool, len(mediaByEntry))
	for _, media := range mediaByEntry {
		isMedia[media] = true
	}
	kept := make([]EpisodeStruct, 0, len(episodes))
	for _, ep := range episodes {
		media, isEntry := mediaByEntry[ep.AnimeID]
		_, mediaIsEntry := mediaByEntry[media]
		inChain := isMedia[ep.AnimeID] || mediaIsEntry
		if isEntry && media != ep.AnimeID && !inChain && ep.EpisodeHash != "" {
			copied, found := byKey[EpisodeKey{AnimeID: media, Episode: ep.EpisodeNumber}]
			if found && SameRecordButAnimeID(ep, copied) {
				continue
			}
		}
		kept = append(kept, ep)
	}
	if err := m.saveMarkedLocked(kept, nil); err != nil {
		return 0, err
	}
	return len(episodes) - len(kept), nil
}

// SameRecordButAnimeID reports whether a and b are one record copied under two anime ids: every
// other field alike, as saved (decisions/264).
func SameRecordButAnimeID(a, b EpisodeStruct) bool {
	a.AnimeID, b.AnimeID = 0, 0
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ja) == string(jb)
}

// AnimeIDsAreMediaIDs reports the mark RekeyAnimeIDs and DropMigrationCopies save with the records:
// every saved anime id is a media id. It is what the migration trusts, not config.json's
// anime_ids_are_media_ids, which a fresh start or a hand edit can lose (decisions/263).
func (m *FileManager) AnimeIDsAreMediaIDs() (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mark, err := state.LoadDoc[animeIDMark](m.animeIDs)
	if err != nil {
		return false, fmt.Errorf("failed to read the anime id mark: %w", err)
	}
	return mark.MediaIDs, nil
}

// saveMarkedLocked saves episodes, settings when not nil, and the mark that their anime ids are
// media ids, in one transaction: none is ever read without the others (decisions/263). Must be
// called with m.mu held.
func (m *FileManager) saveMarkedLocked(episodes []EpisodeStruct, settings map[int]AnimeSettings) error {
	rows, err := state.Encode(episodes, episodeRowKey)
	if err != nil {
		return fmt.Errorf("failed to serialize episodes: %w", err)
	}
	mark, err := json.Marshal(animeIDMark{MediaIDs: true})
	if err != nil {
		return fmt.Errorf("failed to serialize the anime id mark: %w", err)
	}
	saves := []state.TableRows{
		{Table: m.episodes, Rows: rows},
		{Table: m.animeIDs, Rows: []state.Row{{Key: "", Body: mark}}},
	}
	if settings != nil {
		settingsRows, err := state.EncodeMap(settings, state.IntKey)
		if err != nil {
			return fmt.Errorf("failed to marshal anime settings: %w", err)
		}
		saves = append(saves, state.TableRows{Table: m.animeSettings, Rows: settingsRows})
	}
	if err := state.SaveTogether(saves...); err != nil {
		return fmt.Errorf("failed to write episodes: %w", err)
	}
	return nil
}

// saveEpisodesLocked saves episodes, one row each. Must be called with m.mu held.
func (m *FileManager) saveEpisodesLocked(episodes []EpisodeStruct) error {
	rows, err := state.Encode(episodes, episodeRowKey)
	if err != nil {
		return fmt.Errorf("failed to serialize episodes: %w", err)
	}

	if err := m.episodes.Save(rows); err != nil {
		return fmt.Errorf("failed to write episodes: %w", err)
	}

	return nil
}

func (m *FileManager) DeleteEpisodesFromFile(keys []EpisodeKey) error {
	if len(keys) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	savedEpisodes, err := m.loadSavedEpisodesLocked()
	if err != nil {
		return fmt.Errorf("failed to load saved episodes: %w", err)
	}

	if len(savedEpisodes) == 0 {
		return nil
	}

	toDelete := make(map[EpisodeKey]struct{}, len(keys))
	for _, k := range keys {
		toDelete[k] = struct{}{}
	}

	var newSaved []EpisodeStruct
	for _, ep := range savedEpisodes {
		if _, found := toDelete[ep.Key()]; !found {
			newSaved = append(newSaved, ep)
		}
	}

	if len(newSaved) == len(savedEpisodes) {
		return nil
	}

	return m.saveEpisodesLocked(newSaved)
}

// DeleteEmptyFolders removes leftover anime directories from the library: empty ones, and
// ones that only contain Jellyfin leftover metadata (`.nfo` files and a `.chapters` dir).
// A poster, a video, or any other subdirectory keeps the folder. The download directory
// hardlink mode used, inside the library (LegacyDownloadDirName), may hold what that mode seeded
// from — that's why the sweep skips it explicitly.
func (m *FileManager) DeleteEmptyFolders(completedAnimeSaveFolder string) error {
	if completedAnimeSaveFolder == "" {
		return fmt.Errorf("completed anime path cannot be empty")
	}

	if err := m.deleteEmptyFolders(completedAnimeSaveFolder); err != nil {
		return fmt.Errorf("failed to delete empty folders in completed anime save folder: %w", err)
	}

	return nil
}

func (m *FileManager) LoadBlockedEpisodes() ([]EpisodeKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadBlockedEpisodesLocked()
}

// loadIntListLocked reads a table that is just a list of ids (standalone_animes). Must be called
// with m.mu held.
func (m *FileManager) loadIntListLocked(table *state.Table, what string) ([]int, error) {
	rows, err := table.Rows()
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", what, err)
	}
	ids, err := state.Decode[int](rows)
	if err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", what, err)
	}
	return ids, nil
}

// saveIntListLocked must be called with m.mu held.
func (m *FileManager) saveIntListLocked(table *state.Table, ids []int, what string) error {
	rows, err := state.Encode(ids, standaloneKey)
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", what, err)
	}
	if err := table.Save(rows); err != nil {
		return fmt.Errorf("failed to write %s: %w", what, err)
	}
	return nil
}

// loadBlockedEpisodesLocked reads the blocked_episodes table, one EpisodeKey per row. Must be called
// with m.mu held.
//
// The file in the old format was an array of AniList node ids (`[416348, ...]`). Those ids no
// longer exist anywhere in the code, so there's no way to convert them: the import DISCARDS that
// file with a warning (parseBlockedRows), and the user loses the manual blocks they had. Blocking
// is one click per episode on the detail screen; migrating by guesswork would be worse than redoing
// it.
func (m *FileManager) loadBlockedEpisodesLocked() ([]EpisodeKey, error) {
	rows, err := m.blockedEpisodes.Rows()
	if err != nil {
		return nil, fmt.Errorf("failed to read blocked episodes: %w", err)
	}
	keys, err := state.Decode[EpisodeKey](rows)
	if err != nil {
		return nil, fmt.Errorf("failed to parse blocked episodes: %w", err)
	}
	return keys, nil
}

func (m *FileManager) BlockEpisode(key EpisodeKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	keys, err := m.loadBlockedEpisodesLocked()
	if err != nil {
		return err
	}

	for _, k := range keys {
		if k == key {
			return nil // already blocked
		}
	}

	return m.saveBlockedEpisodesLocked(append(keys, key))
}

func (m *FileManager) UnmanageEpisode(key EpisodeKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	episodes, err := m.loadSavedEpisodesLocked()
	if err != nil {
		return err
	}

	found := false
	for i, ep := range episodes {
		if ep.Key() == key {
			episodes[i].ManuallyManaged = false
			found = true
			break
		}
	}

	if !found {
		return nil
	}

	return m.saveEpisodesLocked(episodes)
}

func (m *FileManager) UnblockEpisode(key EpisodeKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	keys, err := m.loadBlockedEpisodesLocked()
	if err != nil {
		return err
	}

	filtered := make([]EpisodeKey, 0, len(keys))
	for _, k := range keys {
		if k != key {
			filtered = append(filtered, k)
		}
	}

	if len(filtered) == len(keys) {
		return nil // not found, nothing to do
	}

	return m.saveBlockedEpisodesLocked(filtered)
}

// saveBlockedEpisodesLocked must be called with m.mu held.
func (m *FileManager) saveBlockedEpisodesLocked(keys []EpisodeKey) error {
	rows, err := state.Encode(keys, blockedRowKey)
	if err != nil {
		return fmt.Errorf("failed to marshal blocked episodes: %w", err)
	}
	if err := m.blockedEpisodes.Save(rows); err != nil {
		return fmt.Errorf("failed to write blocked episodes: %w", err)
	}
	return nil
}

func (m *FileManager) loadAllAnimeSettings() (map[int]AnimeSettings, error) {
	rows, err := m.animeSettings.Rows()
	if err != nil {
		return nil, fmt.Errorf("failed to read anime settings: %w", err)
	}
	settings, err := state.DecodeMap[int, AnimeSettings](rows, state.ParseIntKey)
	if err != nil {
		return nil, fmt.Errorf("failed to parse anime settings: %w", err)
	}
	return settings, nil
}

func (m *FileManager) saveAllAnimeSettings(settings map[int]AnimeSettings) error {
	rows, err := state.EncodeMap(settings, state.IntKey)
	if err != nil {
		return fmt.Errorf("failed to marshal anime settings: %w", err)
	}
	if err := m.animeSettings.Save(rows); err != nil {
		return fmt.Errorf("failed to write anime settings: %w", err)
	}
	return nil
}

func (m *FileManager) LoadAnimeSettings(animeID int) (*AnimeSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	all, err := m.loadAllAnimeSettings()
	if err != nil {
		return nil, err
	}

	s, ok := all[animeID]
	if !ok {
		return &AnimeSettings{}, nil
	}
	return &s, nil
}

// UpdateAnimeSettings changes one anime's settings in a single read-modify-write under the lock, so
// two changes to the same anime (a blacklist and an alias, a settings save) never undo each other,
// as a load then a separate save of the whole struct could. It is the only way to write one anime's
// settings. change returns false to write nothing (no change, or a refusal); the settings come back
// as they are after.
func (m *FileManager) UpdateAnimeSettings(animeID int, change func(*AnimeSettings) bool) (AnimeSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	all, err := m.loadAllAnimeSettings()
	if err != nil {
		return AnimeSettings{}, err
	}
	settings := all[animeID]
	if !change(&settings) {
		return settings, nil
	}
	all[animeID] = settings
	if err := m.saveAllAnimeSettings(all); err != nil {
		return AnimeSettings{}, err
	}
	return settings, nil
}

func (m *FileManager) LoadAllAnimeSettings() (map[int]AnimeSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadAllAnimeSettings()
}

func (m *FileManager) deleteEmptyFolders(path string) error {
	entries, err := m.fs.ReadDir(path)
	if err != nil {
		return fmt.Errorf("failed to read save path: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		if entry.Name() == LegacyDownloadDirName {
			continue
		}

		folderPath := filepath.Join(path, entry.Name())
		subEntries, err := m.fs.ReadDir(folderPath)
		if err != nil {
			logger.Logger.Warn().
				Err(err).
				Str("folder_path", folderPath).
				Msg("Failed to read folder while deleting empty folders")
			continue
		}

		if !nfoOnlyFolder(subEntries) {
			continue
		}

		failed := false
		for _, sub := range subEntries {
			filePath := filepath.Join(folderPath, sub.Name())
			if err := m.removeLeftover(filePath, sub.IsDir()); err != nil {
				logger.Logger.Warn().
					Err(err).
					Str("path", filePath).
					Msg("Failed to delete leftover library file")
				failed = true
			}
		}
		if failed {
			continue
		}

		if err := m.fs.Remove(folderPath); err != nil {
			logger.Logger.Warn().
				Err(err).
				Str("folder_path", folderPath).
				Msg("Failed to delete leftover library folder")
		} else {
			logger.Logger.Info().
				Str("folder_path", folderPath).
				Msg("Deleted leftover library folder")
		}
	}

	return nil
}

// nfoOnlyFolder reports whether every remaining entry is leftover Jellyfin metadata:
// `.nfo` files (tvshow.nfo plus episode sidecars) and a `.chapters` directory of
// extracted chapter XML. Zero entries is the same rule: the folder is leftover.
// A poster, a video, or any other subdirectory keeps the folder.
//
// The rule itself is nyaa.IsLeftoverMetadataOnly: a deleted direct-mode torrent prunes its folders
// with it too (torrents/placement.go), and the two must never disagree.
func nfoOnlyFolder(entries []os.DirEntry) bool {
	return nyaa.IsLeftoverMetadataOnly(entries)
}

// removeLeftover deletes path. Directories are emptied first because FileSystem.Remove
// is os.Remove, which refuses a non-empty dir — `.chapters` always has XML in it.
func (m *FileManager) removeLeftover(path string, isDir bool) error {
	if !isDir {
		return m.fs.Remove(path)
	}
	entries, err := m.fs.ReadDir(path)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := m.removeLeftover(filepath.Join(path, e.Name()), e.IsDir()); err != nil {
			return err
		}
	}
	return m.fs.Remove(path)
}

// LoadAnilistCache reads the snapshot of the AniList caches, the anilist_cache table's one row. None
// saved returns (nil, nil): a first run isn't a failure, and anilist treats nil as "start without
// a cache".
//
// It doesn't validate the content. A corrupt snapshot is the problem of whoever knows the schema —
// anilist discards it and goes on without a cache, which is an acceptable degradation for a
// snapshot that exists only to survive the restart.
func (m *FileManager) LoadAnilistCache() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	b, err := m.anilistCache.Doc()
	if err != nil {
		return nil, fmt.Errorf("failed to read anilist cache: %w", err)
	}
	return b, nil
}

func (m *FileManager) SaveAnilistCache(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.anilistCache.SaveDoc(data); err != nil {
		return fmt.Errorf("failed to write anilist cache: %w", err)
	}
	return nil
}
