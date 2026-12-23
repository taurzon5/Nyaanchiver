import type { NyaaCategory, NyaaSections } from '../domain/nyaaSections.js'
import { toast } from '../stores/toast.js'
import { animeIdFromEndpoint, isUnexpectedFailure, reportHref, type ReportContext } from '../report.js'
import { backendHealth } from '../stores/backendHealth.js'
import * as m from '../i18n/messages.js'

// Uses the page's current host when no environment variable is set
// This lets the frontend work both locally and when accessed remotely
const getApiBaseUrl = (): string => {
  if (import.meta.env.VITE_API_BASE_URL) {
    return import.meta.env.VITE_API_BASE_URL
  }

  if (typeof window === 'undefined') {
    // Fallback for non-browser environments (build time, SSR, etc.)
    return 'http://localhost:8091/api/v1'
  }

  // Uses a relative path since the frontend is served by the backend itself
  // This works both locally and through Cloudflare Tunnel/a reverse proxy
  return `${window.location.origin}/api/v1`
}

export const API_BASE_URL = getApiBaseUrl()

/**
 * Fired when the daemon answers "sign in first" (a session that expired, a password changed in
 * another browser): the app goes back to the sign-in page (decisions/234, lib/stores/auth.ts).
 */
export const AUTH_REQUIRED_EVENT = 'nyaanchiver:auth-required'

/** The daemon's answers that mean "sign in first", not "something broke". */
const isSignInRequired = (status: number, code: string | undefined) =>
  status === 401 && (code === 'AUTH_REQUIRED' || code === 'SETUP_REQUIRED')

/** Error toasts with a Report link stay longer: 4s isn't enough to read one and decide to click. */
const REPORT_TOAST_MS = 10000

interface ApiResponse<T> {
  success: boolean
  data: T
  error?: {
    code: string
    message: string
  }
}

/**
 * API error that keeps the envelope's `code`. The message is still the server's (nothing changes
 * for whoever only displays it), but whoever needs to DECIDE by the reason — the 409 of the
 * standalone POST, whose five codes become five different toasts — doesn't need to parse text for
 * it.
 */
export class ApiError extends Error {
  constructor(
    message: string,
    readonly code: string,
    readonly status: number,
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

interface ApiRequestOptions {
  /** Cancels the request. The add screen's search aborts the previous one on every submit. */
  signal?: AbortSignal
  /**
   * Suppresses the automatic error toast on failure. For endpoints polled on a short interval
   * (e.g. getTorrents(), hit every 2-15s by Downloads/Status/AnimeDetail) a transient failure
   * must not spam a toast on every tick — the caller degrades silently and shows nothing instead.
   * The error is still logged and still rethrown, so callers that DO want to surface it (their
   * own try/catch + toast.error) keep working exactly as before.
   */
  silent?: boolean
  /** Sees the response of a successful request — for what the server sends in headers. */
  onResponse?: (response: Response) => void
}

async function apiRequest<T>(
  method: string,
  endpoint: string,
  body: unknown = null,
  opts: ApiRequestOptions = {},
): Promise<T> {
  const url = `${API_BASE_URL}${endpoint}`
  const options: RequestInit = {
    method,
    headers: {
      'Content-Type': 'application/json',
    },
    signal: opts.signal,
  }

  if (body) {
    options.body = JSON.stringify(body)
  }

  let responseStatus = 0
  // The daemon's id for this request, on its log line (decisions/222): the report carries it, so
  // the failing request is found in the log by its id.
  let requestId = ''
  try {
    const response = await fetch(url, options)
    responseStatus = response.status
    requestId = response.headers?.get('X-Request-Id') ?? ''
    const data: ApiResponse<T> = await response.json()

    if (!response.ok) {
      if (isSignInRequired(response.status, data.error?.code) && typeof window !== 'undefined') {
        window.dispatchEvent(new Event(AUTH_REQUIRED_EVENT))
      }
      throw new ApiError(
        data.error?.message || `HTTP error! status: ${response.status}`,
        data.error?.code ?? 'UNKNOWN',
        response.status,
      )
    }

    backendHealth.recordSuccess(endpoint)
    opts.onResponse?.(response)
    return data.data
  } catch (error) {
    // Signed out: the sign-in page takes over. Not a failure to toast, nor a sign the daemon is down.
    if (error instanceof ApiError && isSignInRequired(error.status, error.code)) throw error
    console.error('API request failed:', error)
    // Before any toast: a repeated 5xx on an endpoint with `silent: true` was INVISIBLE — the app
    // degraded silently and the user only saw frozen numbers. Backend health is counted here
    // precisely because this is the only point every request goes through.
    backendHealth.recordFailure(endpoint, responseStatus, error)
    if (!opts.silent) {
      const isAnilistEndpoint = /\/animes\/\d+\/episodes$/.test(endpoint)
      const message =
        isAnilistEndpoint && (responseStatus === 500 || responseStatus === 0)
          ? m.api_toast_anilist()
          : error instanceof Error
            ? error.message
            : m.api_toast_unknown()
      if (isUnexpectedFailure(responseStatus, error)) {
        const raw = error instanceof Error ? error.message : String(error)
        toast.error(message, REPORT_TOAST_MS, {
          href: reportHref({
            error: raw,
            context: `${method} ${endpoint} ${responseStatus}${requestId ? ` request_id=${requestId}` : ''}`,
            anime: animeIdFromEndpoint(endpoint),
          }),
          label: m.report_toast_link(),
        })
      } else {
        toast.error(message)
      }
    }
    throw error
  }
}

export interface StatusResponse {
  status: string
  last_check: string
  has_error: boolean
  version: string
  disk_total: number
  disk_free: number
  /** The incomplete folder's drive, only when it is set and not the library's drive. */
  incomplete_disk_total?: number
  incomplete_disk_free?: number
  /**
   * The daemon would refuse a new torrent of size 0: free minus reserved, against
   * min_free_disk_gb. Computed on the server on purpose — a threshold duplicated in the
   * frontend would disagree with the daemon.
   */
  disk_low: boolean
  /** One entry per download folder (decisions/154); with one folder it is the library. */
  disks?: StatusDisk[]
  /**
   * Optional on purpose: the WebSocket's `status_update` carries only three fields, and Status
   * synthesizes a StatusResponse from it. Also absent on a daemon older than the frontend.
   * Consumers treat absence as "no information", never as "all is well".
   */
  anilist?: AnilistHealth
  /** When the daemon last crashed, while the report is unhandled. Absent on the WebSocket push. */
  pending_crash_at?: string | null
  /** A newer release the daemon's update check found, and its page; "" when none. Absent on the WebSocket push. */
  latest_version?: string
  latest_version_url?: string
}

/**
 * Last known AniList state, written by any call (the daemon's pass or the frontend's poll). A code,
 * never a ready sentence: the daemon doesn't know the browser's locale.
 */
export interface AnilistHealth {
  state: 'ok' | 'rate_limited' | 'outage' | 'app_bug'
  /** AniList's raw message — a blocked-IP 403 carries the reason written out to be read. */
  message?: string
  /** End of the 429 timeout, derived from Retry-After. Absent when it doesn't apply. */
  retry_at?: string
  since?: string
  /**
   * Date of the disk cache snapshot. Absent when there never was one. It's not a fact about
   * AniList: it's what answers "how old is what I'm seeing?" while it's down.
   */
  cache_saved_at?: string
}

export interface WebhookPreset {
  name: string
  url: string
  method: string
  headers: Record<string, string>
  body: string
  events: string[]
  /**
   * Which animes this webhook notifies about: "anilist:<user>", "mal:<user>", "standalone".
   * Absent/empty = every anime. An anime matches when any of its sources is listed.
   */
  anime_sources?: string[]
}

/** How one source family (BD, WEB, DVD & TV) orders its own releases (decisions/195). */
export interface FamilyRanking {
  criteria_order: string[]
  sources: string[]
  fansubs: string[]
  codecs: string[]
  audio: string[]
  /** The audio languages in order: dual, en, ja (decisions/233). */
  languages: string[]
}

/**
 * A ranking (decisions/195): uncensored and the resolutions list compare every release, the
 * families list orders BD, WEB and DVD & TV, and each family ranks its own releases.
 */
export interface Priorities {
  resolutions: string[]
  families: string[]
  bd: FamilyRanking
  web: FamilyRanking
  dvd_tv: FamilyRanking
  ignore_list: string[]
}

export type SearchPeriod = 'day' | 'week' | 'month' | 'year'
export type AiringPick = 'upgrade' | 'sweep' | 'wait'

/** Hours the search queue may search in, local time; `to` before `from` runs past midnight. */
export interface SearchWindow {
  days?: string[]
  from: string
  to: string
}

export interface Config {
  anilist_username?: string
  anilist_usernames: string[]
  mal_usernames?: string[]
  completed_anime_path: string
  check_interval: number
  /** Days a downloaded, still-unwatched episode stays on the Status page's Recents shelf; 0 = off, at most 30. */
  recent_shelf_days?: number
  max_episodes_per_anime: number
  /** Torrent size ceilings in GiB. 0 disables. */
  max_batch_torrent_size_gb: number
  max_episode_torrent_size_gb: number
  /** Seeders floor: a torrent below this is dropped from the search. 0 disables. */
  min_seeders: number
  /** Ceiling of Nyaa pages per search. The search only goes deeper if it has few candidates. */
  max_search_pages: number
  /** Minimum seconds between two Nyaa page requests, across every search. 0 disables. */
  nyaa_request_delay_seconds: number
  /** Nyaa's anime categories the search reads, tried in a fixed order, and trusted-only (decisions/180). */
  nyaa_sections?: NyaaSections
  /** Typed aliases on the anime page; off, aliases come only from accepted reviews (decisions/173). */
  typed_aliases?: boolean
  /** Never delete the files adopted from disk (decisions/215). On by default. */
  keep_found_files?: boolean
  /** Lowest level the daemon logs: debug, info, warn, error; "" is info. Applied at once (decisions/222). */
  log_level?: string
  /** How much of daemon.log is kept: rotation size, rotated files and their age. 0 is the default. */
  log_max_size_mb?: number
  log_max_files?: number
  log_max_age_days?: number
  /** Backups (decisions/261): config.json, auth.json and state.db in one zip. */
  backup_enabled?: boolean
  backup_interval_hours?: number
  /** 0 keeps every backup. */
  backup_keep?: number
  /** Empty: the data folder's backups folder. */
  backup_folder?: string
  /** Books (the books spec): off by default; the reading lists' titles are followed while on. */
  books_enabled?: boolean
  /** With books off, a book picked by hand still downloads (decisions/240). */
  books_hand_downloads?: boolean
  /** The reading-list statuses whose titles are followed. */
  book_statuses?: string[]
  /** Download the volumes already read too. */
  book_read_volumes?: boolean
  /** A title that leaves the reading lists: "keep", "delete" or "follow". */
  book_left_list?: string
  /** Count the volumes already in a series folder as owned. */
  book_count_existing?: boolean
  /** Size ceiling of a book release per kind, in GiB; a missing kind takes the default (60, 2). */
  book_max_pack_gb?: Record<string, number>
  /** Book searches go in the shared search queue. */
  book_search_queue?: boolean
  /** A books worker's own searches per day; 0 runs none. */
  book_search_budget?: number
  /** The daily sweep reads English Literature too. */
  book_sweep_literature?: boolean
  /** The daily scan (decisions/291): each sweep's new Literature uploads that pass its filters. */
  book_daily_scan?: boolean
  book_scan_kinds?: string[]
  book_scan_formats?: string[]
  /** Release sizes the daily scan takes, in MiB; 0 is no bound. */
  book_scan_min_mb?: number
  book_scan_max_mb?: number
  book_scan_official_only?: boolean
  book_scan_exclude?: string[]
  /** The scans look each new title up on Kitsu for its name, kind and volume count; on by default. */
  book_scan_details?: boolean
  /** The scans search AniList for each new title and follow a match; off by default. */
  book_scan_anilist?: boolean
  /** With AniList matching on, take a release AniList doesn't know too, filed by its title. */
  book_scan_unmatched?: boolean
  /** Local hour of the daily sweep of Nyaa's uploads (decisions/190). */
  sweep_hour?: number
  /** How far back a sweep reads at most after downtime, in days. */
  sweep_catch_up_days?: number
  /** How long the sweeps stay on disk, in days. */
  sweep_keep_days?: number
  /** Anime searches the search queue runs per period, spread evenly (decisions/191). */
  search_queue_budget?: number
  search_queue_period?: SearchPeriod
  search_queue_windows?: SearchWindow[]
  /** Hours after it aired an episode the sweeps haven't brought joins the search queue. */
  search_queue_after_hours?: number
  /** When an airing episode is picked (decisions/192). */
  airing_pick?: AiringPick
  airing_wait_hours?: number
  /** Take an airing episode from Nyaa's RSS feed at once (decisions/193). */
  right_away_airing?: boolean
  /** Take a finished anime's creditless openings and endings into its Extras folder (decisions/211). */
  download_op_ed?: boolean
  /** Slack the disk guard keeps on the library volume, in GiB. 0 disables the policy. */
  min_free_disk_gb: number
  /**
   * The disk guard's switch (decisions/198): off, no free-space floor and no counting of what queued
   * torrents still write; a torrent bigger than all the free space is still refused.
   */
  disk_check?: boolean
  /** Hold a download over ask_first_above_gb GiB for the user's OK in To review (decisions/196). */
  ask_first?: boolean
  ask_first_above_gb?: number
  /** The filters' default for a field the release name doesn't state (decisions/201). */
  filters_when_not_stated?: NotStatedMode
  /** Groups with one fixed pipeline that the default mode reads unstated fields from. */
  known_groups?: KnownGroup[]
  episode_retry_limit: number
  max_concurrent_downloads: number
  delete_watched_episodes: boolean
  watched_episodes_to_keep: number
  excluded_list?: string
  excluded_lists: string[]
  /** AniList custom lists whose anime download whatever their status: account is "anilist:<username>". */
  download_custom_lists?: { account: string; custom_list: string }[]
  rename_files_for_jellyfin: boolean
  /** false = keep forever (no automatic deletion, no per-anime episode limit). */
  auto_delete_downloads: boolean
  /** The anime page keeps the card of a torrent that is gone, marked removed. */
  keep_removed_release_cards?: boolean
  /** "part" writes <name>.part until the torrent completes; "in_place" doesn't. */
  incomplete_files: "part" | "in_place"
  /** Existing folder where torrents download before moving into the library ("" = off). */
  incomplete_path: string
  /** The download folders, in fill order; empty = the library alone (decisions/154). */
  download_roots: DownloadRoot[]
  incomplete_min_free_disk_gb: number
  /** With Jellyfin renaming: "season" numbers a split cour across its season (S02E13). */
  episode_numbering: "season" | "entry"
  /** No upload at all, and each torrent is removed once organized into the library. */
  disable_seeding: boolean
  /** Asks GitHub once a day whether a newer release exists (the update badge and update_available). */
  check_for_updates: boolean
  /** "" follows the running version (pre-release on an rc), or "stable", or "pre-release" (decisions/282). */
  update_channel?: UpdateChannel
  /** Requests the newest release on the channel once the check finds it (decisions/280). */
  auto_update?: boolean
  download_statuses: string[]
  download_media_statuses: string[]
  delete_statuses: string[]
  notifications: {
    webhooks: WebhookPreset[]
    batch_window_seconds: number
  }
  priorities: Priorities
  /** The user's own qBittorrent, the app's only torrent client; empty means http://127.0.0.1:8080. */
  qbittorrent_url?: string
  qbittorrent_username?: string
  /** A saved secret comes back as SECRET_PLACEHOLDER; sending it back keeps the saved value. */
  qbittorrent_password?: string
  qbittorrent_api_key?: string
  qbittorrent_category?: string
  /** The same folder as the app and as qBittorrent see it. Empty = identical paths. */
  qbittorrent_path_map?: PathMapping[]
  /** The app sets qBittorrent's global settings (for now its download queue, from
   *  max_concurrent_downloads). Off, qBittorrent's own queue applies. */
  qbittorrent_manage_settings?: boolean
  /** disable_seeding's upload limit per torrent with qBittorrent, KiB/s, at least 1. */
  qbittorrent_disable_seeding_upload_kib?: number
  /** Episodes already in Shoko are never searched or downloaded. */
  shoko_enabled?: boolean
  shoko_url?: string
  /** The key Shoko gave the app at sign-in; a saved one comes back as SECRET_PLACEHOLDER. */
  shoko_api_key?: string
  /** How often Shoko is read again, in hours (at least 1). */
  shoko_refresh_hours?: number
  /** Follow Shoko's changes as they happen (its event hub); the refresh stays the safety net. */
  shoko_watch?: boolean
  /** Read all of Shoko again every N days; 0 = never on its own. */
  shoko_full_resync_days?: number
  /** Download Full Megapacks: a pack chosen for the missing episodes keeps every episode it brings, the ones in Shoko too; off, those are removed. Each anime can override it. */
  shoko_full_packs?: boolean
  /** The same folder as the app and as Shoko see it, to tell which download folders are Shoko's
   *  import folders. Empty = identical paths (decisions/152). */
  shoko_path_map?: ShokoPathMapping[]
  /** The in-app browser stops this many minutes after its last viewer left; 0 = never. */
  browser_idle_stop_minutes?: number
  /** Gathered pages and releases are kept this many days after last seen; 0 = until cleared. */
  browser_gathered_days?: number
  /** How KasmVNC is reached: a password made at each start, the user's own, or none. */
  browser_access?: BrowserAccess
  /** With browser_access "password"; a saved one comes back as SECRET_PLACEHOLDER. */
  browser_password?: string
  /** Also open KasmVNC on the LAN (TLS, own password only), at browser_lan_port. */
  browser_lan?: boolean
  browser_lan_port?: number
  /** The picture the Browser page asks KasmVNC for; "high" by default. */
  browser_quality?: BrowserQuality
}

export type BrowserAccess = 'random' | 'password' | 'none'
export type BrowserQuality = 'medium' | 'high' | 'extreme' | 'lossless' 

export interface PathMapping {
  app: string
  qbittorrent: string
}

/** One folder as the app and as Shoko see it (shoko_path_map). */
export interface ShokoPathMapping {
  app: string
  shoko: string
}

/** What GET /config shows in place of a saved secret (files.SecretPlaceholder). */
export const SECRET_PLACEHOLDER = "__saved__"

export interface UpdateConfigResult {
  message: string
}

/** One of the download folders: a name the user picks and an absolute path. */
export interface DownloadRoot {
  name: string
  path: string
  /** GiB this folder's drive keeps free before the next folder takes over; absent = min_free_disk_gb. */
  min_free_gb?: number
  /** What the folder takes: anime (absent on every folder from before the field) or books (decisions/228). */
  kind?: "anime" | "books"
  /** A books folder's kinds of book: absent takes both (decisions/295). */
  book_kinds?: ("manga" | "light_novel")[]
  /** A books folder's layout: absent puts a series in Manga/ or Light Novels/, "flat" straight in the folder. */
  layout?: "flat"
}

/** One download folder's drive in GET /status; low = it can't take a new torrent now. */
export interface StatusDisk {
  name: string
  path: string
  total: number
  free: number
  low: boolean
  /** The folder's kind (decisions/228). */
  kind?: "anime" | "books"
  /** Index of the first entry on the same filesystem: entries sharing it share one free space. */
  drive?: number
}

export interface TorrentClientTestResult {
  app_version: string
  webapi_version: string
  /** How the app signed in: the API key (used when set) or the WebUI username and password. */
  sign_in?: 'api_key' | 'password'
  library_checked: boolean
  library_visible: boolean
  library_path?: string
  /** The same check for incomplete_path, when set: qBittorrent downloads staged torrents there. */
  incomplete_checked?: boolean
  incomplete_visible?: boolean
  incomplete_path?: string
  /** The same check for each download folder other than the library. */
  folders?: { name: string; path: string; visible: boolean; problem?: string }[]
  problem?: string
  /** qBittorrent's own download queue; max_active_downloads -1 = no limit. */
  queueing_enabled?: boolean
  max_active_downloads?: number
  /** qBittorrent's disk_io_type: 0 Default, 1 memory-mapped, 2 POSIX, 3 and 4 pread. */
  disk_io_type?: number
}

export interface AnimeInfo {
  anime_id: number
  name: string
  episodes_downloaded: number
  episodes_released: number
  episodes_watched: number
  /** Released, not watched and not downloaded — the "behind" count. */
  episodes_pending: number
  total_episodes: number
  latest_episode_number: number
  last_download_date: string
  cover_image?: string
  /** On either blacklist: an AniList custom list in excluded_lists, or the app's own. */
  is_blacklisted?: boolean
  /** On the app's blacklist (decisions/155), which the app can lift; an excluded list is lifted on AniList. */
  app_blacklisted?: boolean
  /** Tracked by the standalone file, not by an AniList or MyAnimeList list. Origin, not state. */
  is_standalone?: boolean
  /**
   * Unix timestamp (seconds) of the next episode's premiere; absent when no episode is scheduled.
   * It's a timestamp, not a ready countdown, so the countdown doesn't freeze with a cached response
   * — whoever renders counts down on the client.
   */
  next_airing_at?: number
  /**
   * AniList media status (RELEASING, HIATUS, FINISHED, CANCELLED, NOT_YET_RELEASED). Copied at
   * merge; the dashboard type filter is client-side. Absent when the last merge had none.
   */
  media_status?: string
  /**
   * Other titles of the same anime (romaji, English, kanji, synonyms). Only the search uses them.
   */
  alt_names?: string[]
  /**
   * The list accounts that track this anime, each with its own progress. `episodes_watched` /
   * `episodes_pending` above are the combined view (lowest progress across accounts); the
   * dashboard user filter projects onto these instead. Absent for standalones and for orphans no
   * account tracks.
   */
  accounts?: AnimeAccount[]
  /**
   * The Recents shelf card: episodes downloaded in the last `recent_shelf_days` and still above the
   * watch progress, as inclusive runs. Absent when there are none (or the shelf is off).
   */
  recent?: AnimeRecent
}

export interface AnimeRecent {
  ranges: { from: number; to: number }[]
  /** Every qualifying episode came from one torrent, and there are two or more of them. */
  is_batch: boolean
  downloaded_at: string
}

export type AccountSource = 'anilist' | 'mal'

/** One account's progress on an anime. `source` + `username` is the identity. */
export interface AnimeAccount {
  source: AccountSource
  username: string
  episodes_watched: number
  episodes_pending: number
  /** `recent` from this account's own progress; the user filter projects the shelf with it. */
  recent?: AnimeRecent
}

/** Reasons an anime can't be added as standalone — they come ready from the server. */
export type BlockReason = '' | 'standalone' | 'tracked' | 'downloaded'

export interface AniListSearchResult {
  id: number
  title: string
  format: string
  status: string
  year: number
  /** 0 when AniList doesn't know the total (common for an anime still airing). */
  episodes: number
  cover?: string
  block_reason: BlockReason
  /** On the app's blacklist: not a block, adding asks to take it off first. */
  blacklisted?: boolean
}

export interface LogsResponse {
  lines: string[]
}

export interface TorrentInfo {
  hash: string
  name: string
  status: string
  /** 1-based place in the download queue's waiting line; 0 = not waiting. */
  queue_position: number
  completed: boolean
  anime_name?: string
  anime_id?: number
  episode_number: number | null
  is_batch: boolean
  bytes_completed: number
  bytes_total: number
  bytes_uploaded: number
  progress: number
  download_speed: number
  upload_speed: number
  peers_total: number
  eta_seconds: number | null
  seeded_for_seconds: number
  /** A finished direct-mode torrent whose library file was deleted outside the app. */
  files_missing?: boolean
  /** 0–1, only while status is "moving": the copy from the incomplete folder into the library. */
  move_progress?: number
  /** "book" for a manga or light novel torrent, "anime" otherwise: each lists in its section (decisions/295). */
  kind?: 'anime' | 'book'
  /** A book torrent's title and AniList id (absent for one a scan filed by name). */
  book_title?: string
  book_id?: number
}

/** A file inside a torrent. */
export interface TorrentFile {
  /** RAW relative path, as in the metadata — fansub, resolution and codec come from here. */
  path: string
  size: number
  /** null = unknown. It's not "nothing downloaded". */
  bytes_completed: number | null
  /** Number extracted from the FILE NAME by the backend; null when nothing matches. */
  episode: number | null
  /**
   * Video codec read from the file HEADER (Matroska/EBML), not from the name — most releases don't
   * write the codec in the name. Absent when it can't be answered: not a `.mkv`, or not finished
   * downloading yet (a torrent doesn't download sequentially, so the header may not be on disk).
   */
  codec?: string
  /** Not downloaded: unticked by the user, or an episode already in Shoko (decisions/165). */
  skipped?: boolean
}

/** What PUT /torrents/{hash}/files did. */
export interface FileChoiceResult {
  skipped: number
  wanted: number
  /** Skipped files that were on disk and were deleted; `kept` were in Shoko's folders and stay. */
  deleted: number
  kept: number
  records_removed: number
  records_added: number
}

/**
 * Changes which files of a torrent download (qBittorrent only, decisions/165): `skip` stops them
 * (a file on disk is deleted), `want` downloads them again. `block` keeps the episodes a skip
 * leaves with no file from downloading automatically.
 */
export async function chooseTorrentFiles(
  hash: string,
  choice: { skip?: string[]; want?: string[]; block?: boolean },
): Promise<FileChoiceResult> {
  const body: Record<string, unknown> = {}
  if (choice.skip?.length) body.skip = choice.skip
  if (choice.want?.length) body.want = choice.want
  if (choice.block) body.block = true
  return apiRequest<FileChoiceResult>('PUT', `/torrents/${hash}/files`, body)
}

/** One line of the last check's report: an (anime, code) pair. */
export interface Issue {
  anime_id: number
  anime_name: string
  /** Only comes with a problem. A limit has no "affected episodes" — it has downloaded/pending. */
  episodes?: number[]
  code: string
  candidates?: number
  limit_gb?: number
  min_seeders?: number
  downloaded?: number
  pending?: number
  batch_skipped?: string
  /** filtered_out's field that refused the most releases (decisions/200). */
  field?: string
}

/** The report of the LAST pass, and only of it. It's not history. */
export interface CheckReport {
  finished_at: string
  pass_error: string
  /**
   * Classified cause of the abort. The frontend builds the sentence from HERE; `pass_error` is the
   * raw text, shown collapsed for whoever opens an issue.
   */
  pass_error_code?: string
  problems: Issue[]
  limits: Issue[]
  /**
   * Episodes the stored sweeps didn't have and nothing searched Nyaa for yet (awaiting_sweep,
   * awaiting_search_queue): not problems (decisions/210). Absent from an older daemon.
   */
  waiting?: Issue[]
}

export async function getStatus(opts: { silent?: boolean } = {}): Promise<StatusResponse> {
  // `silent` for pollers: the AppShell queries every 30s only to feed the banner, and a daemon
  // that's down can't become a toast every half minute.
  return apiRequest<StatusResponse>('GET', '/status', null, opts)
}

export async function getLastCheck(): Promise<CheckReport> {
  // Polled together with the torrents poll of Status and AnimeDetail: a transient failure should
  // degrade silently instead of toasting on every tick.
  return apiRequest<CheckReport>('GET', '/last-check', null, { silent: true })
}

export async function getConfig(): Promise<Config> {
  return apiRequest<Config>('GET', '/config')
}

export async function updateConfig(config: Config): Promise<UpdateConfigResult> {
  return apiRequest<UpdateConfigResult>('PUT', '/config', config)
}

/** Saves the priority lists only (PUT /config/priorities): none of the folder or client checks of a full save. */
export async function updatePriorities(priorities: Priorities): Promise<void> {
  await apiRequest<unknown>('PUT', '/config/priorities', priorities)
}

/**
 * A download queue (decisions/164): queues search in their order and rank with their own
 * priorities. The default queue holds every anime no other queue lists, so its `animes` is empty;
 * its priorities are config.json's.
 */
export interface Queue {
  id: string
  name: string
  default: boolean
  animes: number[]
  priorities: Priorities
  /** The queue's own Nyaa categories; null follows the global setting, always on the default queue (decisions/180). */
  nyaa_sections?: NyaaSections | null
  /** The queue's own right-away download for airing anime; null follows the global setting (decisions/193). */
  right_away?: boolean | null
  /** The queue's own size ceilings and seeders floor; null, or a field left out, follows the global one (decisions/197). */
  limits?: QueueLimits | null
  /** The queue's own creditless opening/ending download; null follows the global setting (decisions/211). */
  op_ed?: boolean | null
}

/** A queue's own hard limits: GiB ceilings and a seeders floor, 0 = off. */
export interface QueueLimits {
  max_episode_torrent_size_gb?: number
  max_batch_torrent_size_gb?: number
  min_seeders?: number
}

/** Gives a queue its own limits, or (null, or none set) makes it follow every global one. */
export async function setQueueLimits(id: string, limits: QueueLimits | null): Promise<void> {
  const path = '/queues/' + encodeURIComponent(id) + '/limits'
  if (!limits || Object.values(limits).every((v) => v === undefined)) return apiRequest<void>('DELETE', path)
  return apiRequest<void>('PUT', path, limits)
}

/** Gives a queue its own right-away download, or (null) makes it follow the global setting. */
export async function setQueueRightAway(id: string, on: boolean | null): Promise<void> {
  const path = '/queues/' + encodeURIComponent(id) + '/right-away'
  if (on === null) return apiRequest<void>('DELETE', path)
  return apiRequest<void>('PUT', path, { on })
}

/** Gives a queue its own creditless opening/ending download, or (null) makes it follow the global setting. */
export async function setQueueOPED(id: string, on: boolean | null): Promise<void> {
  const path = '/queues/' + encodeURIComponent(id) + '/op-ed'
  if (on === null) return apiRequest<void>('DELETE', path)
  return apiRequest<void>('PUT', path, { on })
}

export interface SweepSummary {
  read_at: string
  rows: number
  requests: number
  errors?: Record<string, string>
  oldest?: string
}

/** GET /sweep: the daily sweep of Nyaa's uploads (decisions/190). */
export interface SweepStatus {
  running: boolean
  next_at: string | null
  last_error?: string
  last: SweepSummary | null
  categories: string[]
}

export interface SearchQueueEntry {
  /** An AniList MANGA id for a book entry, an anime id otherwise. */
  media_id: number
  name: string
  joined_at: string
  reason: 'new' | 'missing' | 'op_ed' | 'book'
  /** The missing episodes; null for the OP/ED and book entries (decisions/211, decisions/232). */
  episodes: number[] | null
  misses?: number
  retry_at?: string
  last_search_at?: string
}

/** GET /search-queue: the searches waiting for the budget (decisions/191). */
export interface SearchQueueStatus {
  budget: number
  period: SearchPeriod
  used: number
  budget_left: number
  spacing_seconds: number
  next_search_at: string | null
  open: boolean
  running: boolean
  last_search_at: string | null
  entries: SearchQueueEntry[]
}

export async function getSweep(opts: { silent?: boolean } = {}): Promise<SweepStatus> {
  return apiRequest<SweepStatus>('GET', '/sweep', null, opts)
}

/** Sweeps now, in the background; a check follows it. 409 SWEEP_RUNNING while one runs. */
export async function runSweep(): Promise<void> {
  return apiRequest<void>('POST', '/sweep')
}

export async function getSearchQueue(opts: { silent?: boolean } = {}): Promise<SearchQueueStatus> {
  return apiRequest<SearchQueueStatus>('GET', '/search-queue', null, opts)
}

export async function getQueues(): Promise<Queue[]> {
  return apiRequest<Queue[]>('GET', '/queues')
}

export async function createQueue(name: string): Promise<Queue> {
  return apiRequest<Queue>('POST', '/queues', { name })
}

export async function renameQueue(id: string, name: string): Promise<void> {
  await apiRequest<unknown>('PUT', `/queues/${encodeURIComponent(id)}`, { name })
}

export async function orderQueues(ids: string[]): Promise<void> {
  await apiRequest<unknown>('PUT', '/queues/order', { ids })
}

/** Deletes a queue; its anime go back to the default queue. */
export async function deleteQueue(id: string): Promise<{ moved_to_default: number }> {
  return apiRequest<{ moved_to_default: number }>('DELETE', `/queues/${encodeURIComponent(id)}`)
}

/** Saves a queue's ranking; the default queue's is config.json's priorities. */
export async function updateQueuePriorities(id: string, priorities: Priorities): Promise<void> {
  await apiRequest<unknown>('PUT', `/queues/${encodeURIComponent(id)}/priorities`, priorities)
}

/** Gives a queue its own Nyaa categories (decisions/180). */
export async function setQueueNyaaSections(id: string, sections: NyaaSections): Promise<void> {
  await apiRequest<unknown>('PUT', `/queues/${encodeURIComponent(id)}/nyaa-sections`, sections)
}

/** Makes a queue follow the global Nyaa categories again. */
export async function clearQueueNyaaSections(id: string): Promise<void> {
  await apiRequest<unknown>('DELETE', `/queues/${encodeURIComponent(id)}/nyaa-sections`)
}

export async function moveAnimeToQueue(animeId: number, queue: string): Promise<void> {
  await apiRequest<unknown>('PUT', `/animes/${animeId}/queue`, { queue })
}

/** Saves the notification settings only (PUT /config/notifications). */
export async function updateNotifications(notifications: Config['notifications']): Promise<void> {
  await apiRequest<unknown>('PUT', '/config/notifications', notifications)
}

/** update_channel: "" is automatic. */
export type UpdateChannel = '' | 'stable' | 'pre-release'

export type UpdateState = 'idle' | 'requested' | 'running' | 'done' | 'failed'

/** What the updater's runner reported last (GET /update's last_result). */
export interface UpdateResult {
  tag: string
  status: string
  started_at?: string
  finished_at?: string
  exit_code?: number
  message: string
  output: string
}

/** GET /update: the built-in updater (decisions/280). */
export interface UpdateStatus {
  current: string
  /** The newer release the check found on `channel`, without the v; "" when none is known. */
  latest: string
  latest_url: string
  /** The channel in effect; channel_setting is update_channel as saved. */
  channel: 'stable' | 'pre-release'
  channel_setting: UpdateChannel
  auto_update: boolean
  check_for_updates: boolean
  can_update: boolean
  mode?: 'system' | 'user'
  /** Why "Update now" isn't offered, and what to do instead (Docker, Windows, no updater…). */
  why_not?: string
  why_not_code?: string
  state: UpdateState
  /** The tag waiting for the updater, while state is requested. */
  requested?: string
  requested_at?: string
  last_result: UpdateResult | null
}

export interface UpdateRequestResult {
  state: UpdateState
  tag: string
  release_url: string
}

/** Silent: it is polled while an update restarts the daemon, which is down for a while. */
export async function getUpdate(opts: { silent?: boolean } = {}): Promise<UpdateStatus> {
  return apiRequest<UpdateStatus>('GET', '/update', null, opts)
}

/** Asks the updater for a release: `version` empty is the newest on the channel. Throws ApiError
 * with the refusal's code (UPDATE_UNSUPPORTED, NOT_NEWER, NO_UPDATE_KNOWN, UPDATE_RUNNING…). */
export async function requestUpdate(version = ''): Promise<UpdateRequestResult> {
  return apiRequest<UpdateRequestResult>('POST', '/update', version ? { version } : null, { silent: true })
}

/** Saves update_channel and auto_update alone (PUT /config/updates), as the update dialog does. */
export async function updateUpdateSettings(settings: { update_channel?: UpdateChannel; auto_update?: boolean }): Promise<void> {
  await apiRequest<unknown>('PUT', '/config/updates', settings)
}

/** Tests qBittorrent with the settings being edited (unsaved); a secret still at the placeholder
 * uses the saved one. Throws with the reason when it cannot connect or sign in. */
export async function testTorrentClient(config: Config): Promise<TorrentClientTestResult> {
  return apiRequest<TorrentClientTestResult>('POST', '/torrent-client/test', {
    completed_anime_path: config.completed_anime_path,
    incomplete_path: config.incomplete_path ?? '',
    // Empty is qBittorrent's default, as the server reads it; empty here would test the saved config.
    qbittorrent_url: config.qbittorrent_url?.trim() || 'http://127.0.0.1:8080',
    qbittorrent_username: config.qbittorrent_username ?? '',
    qbittorrent_password: config.qbittorrent_password ?? '',
    qbittorrent_api_key: config.qbittorrent_api_key ?? '',
    qbittorrent_path_map: config.qbittorrent_path_map ?? [],
    download_roots: config.download_roots ?? [],
  })
}

export async function getPriorityDefaults(): Promise<Priorities> {
  return apiRequest<Priorities>('GET', '/config/priorities/defaults')
}

export interface GetAnimesOptions {
  /**
   * Called on every successful response with the accounts (`<source>:<username>` keys) whose list
   * fetch failed for it — `[]` when none did. No anime carries a failed account (X-Failed-Accounts).
   */
  onFailedAccounts?: (keys: string[]) => void
}

export async function getAnimes(opts: GetAnimesOptions = {}): Promise<AnimeInfo[]> {
  return apiRequest<AnimeInfo[]>('GET', '/animes', null, {
    onResponse: opts.onFailedAccounts
      ? (res) => {
          const header = res.headers.get('X-Failed-Accounts') ?? ''
          opts.onFailedAccounts!(header ? header.split(',') : [])
        }
      : undefined,
  })
}

export interface AnimeEpisodeInfo {
  /**
   * The episode's identity in the action routes: (anime, number). There's no episode_id anymore.
   */
  episode_number: number
  airing_at: number
  time_until_airing: number
  is_aired: boolean
  is_watched: boolean
  is_downloaded: boolean
  download_date?: string
  is_manually_managed?: boolean
  is_blocked?: boolean
  episode_hash?: string
  /** The pack's real range (from the torrent name). Absent/0 = unknown — falls back to min/max. */
  batch_start?: number
  batch_end?: number
  /** The user already has it in Shoko: never searched or downloaded. shoko_file is its path there. */
  in_shoko?: boolean
  shoko_file?: string
  /** Shoko can't reach that file right now (an unplugged drive); it still counts as in Shoko. */
  shoko_file_unavailable?: boolean
  /** Downloaded into one of Shoko's import folders, for Shoko to import; without in_shoko, "Waiting for Shoko". */
  handed_to_shoko?: boolean
  /**
   * An aired episode the app hasn't downloaded: what it waits for, the next sweep (at the
   * response's next_sweep_at) or the search queue. The page offers Get now on it (decisions/209).
   */
  waiting?: 'sweep' | 'queue'
}

export interface AnimeDetailResponse {
  // anime_id is the AniList MEDIA id: it's the internal key and also builds the
  // anilist.co/anime/{id} link. There's no separate anilist_id anymore.
  anime_id: number
  total_episodes: number
  progress: number
  status: string
  cover_image?: string
  episodes: AnimeEpisodeInfo[]
  /**
   * The configured accounts that have this anime on their list, in any status, each with its own
   * entry. Absent for a standalone no account tracks.
   */
  accounts?: AnimeListAccount[]
  /** How the anime lines up with Shoko in the last pass; absent with Shoko off. */
  shoko?: AnimeShokoInfo
  /** When the next sweep runs, for the episodes waiting for it; absent while it isn't scheduled. */
  next_sweep_at?: string
}

/** "matched" (series and offset), "partial" (check it by hand) or "none"; by_hand = set on this page. */
export interface AnimeShokoInfo {
  status: 'matched' | 'partial' | 'none'
  series_id?: number
  series_name?: string
  offset?: number
  by_hand?: boolean
  /** The anime's own pack choice; absent = the global shoko_full_packs. */
  pack_episodes?: ShokoPackEpisodes
  /** What applies: true keeps the episodes in Shoko a pack brings, false removes them. */
  keep_pack_episodes?: boolean
  /** The global shoko_full_packs, what "default" follows. */
  keep_pack_episodes_default?: boolean
}

/** The Shoko match set by hand: exactly one of a series (with an offset), none, or auto. */
export interface ShokoMatchRequest {
  series_id?: number
  offset?: number
  none?: boolean
  auto?: boolean
}

export interface ShokoStatus {
  enabled: boolean
  url?: string
  signed_in: boolean
  last_sync?: string
  last_full_sync?: string
  last_error?: string
  series: number
  owned_episodes: number
  /** Connected to Shoko's event hub (shoko_watch). */
  watching?: boolean
  last_event?: string
  watch_error?: string
  /** The last request asking Shoko to import new files, and why it failed. */
  last_import_request?: string
  import_error?: string
  /** Shoko's import folders, read from Shoko and never managed by the app (decisions/152). */
  import_folders?: ShokoImportFolder[]
  import_folders_error?: string
  /** Each download folder as saved, and the import folder of Shoko that holds it. */
  download_roots?: ShokoDownloadFolder[]
}

/** One of Shoko's import folders: path as Shoko sees it (inside its container, in Docker),
 *  app_path as the app does through shoko_path_map; drop_source for "Source" or "Both". */
export interface ShokoImportFolder {
  id: number
  name: string
  path: string
  app_path: string
  drop_type: string
  drop_source: boolean
  watched: boolean
}

/** A download folder and whether it is one of Shoko's import folders (which one, when it is). */
export interface ShokoDownloadFolder {
  name: string
  path: string
  in_shoko: boolean
  folder_id?: number
  folder_name?: string
}

/** An anime's pack choice: keep ("download") or remove the episodes in Shoko a pack brings. */
export type ShokoPackEpisodes = 'download' | 'remove'

/** Sets what a pack chosen for the anime does with the episodes in Shoko it brings; "default" follows the global setting. */
export async function updateAnimeShokoPacks(animeId: number, value: ShokoPackEpisodes | 'default'): Promise<void> {
  return apiRequest<void>('PUT', `/animes/${animeId}/settings`, { shoko_pack_episodes: value })
}

/** Signs the daemon in to Shoko; only the API key Shoko returns is saved, never the password. */
export async function shokoLogin(url: string, username: string, password: string): Promise<void> {
  return apiRequest<void>('POST', '/shoko/login', { url, username, password })
}

export async function getShokoStatus(): Promise<ShokoStatus> {
  return apiRequest<ShokoStatus>('GET', '/shoko/status')
}

/** Starts a check pass that syncs with Shoko first; full reads all of Shoko again. */
export async function shokoSync(full: boolean): Promise<void> {
  return apiRequest<void>('POST', '/shoko/sync', { full })
}

export async function updateAnimeShoko(animeId: number, match: ShokoMatchRequest): Promise<void> {
  return apiRequest<void>('PUT', `/animes/${animeId}/settings`, { shoko: match })
}

/** One account's own list entry for an anime (the detail screen's "on lists" panel). */
export interface AnimeListAccount {
  source: AccountSource
  username: string
  /** List status: CURRENT, PLANNING, COMPLETED, PAUSED, DROPPED, REPEATING. */
  status: string
  progress: number
  /** 0–10 whatever the account's score format; absent = not scored. */
  score?: number
  /** The score in the account's own format; both absent when the format is unknown. */
  score_raw?: number
  /** POINT_100, POINT_10_DECIMAL, POINT_10, POINT_5 or POINT_3 (MAL: always POINT_10). */
  score_format?: string
  /** AniList avatar URL; absent for MAL. */
  avatar?: string
}

export interface AnimeSettings {
  /** Manual progress — only read for a standalone anime (a list anime's comes from its list). */
  progress?: number
  /** The download folder this anime's new torrents go to first; absent = the fill order. */
  root?: string
  /** The anime's own creditless opening/ending setting; absent follows its queue (decisions/211). */
  op_ed?: boolean
}

export async function getAnimeSettings(animeId: number): Promise<AnimeSettings | null> {
  return apiRequest<AnimeSettings | null>('GET', `/animes/${animeId}/settings`)
}

/** Sets the download folder an anime's new torrents go to first; "" drops the override. */
export async function updateAnimeRoot(animeId: number, root: string): Promise<void> {
  return apiRequest<void>('PUT', `/animes/${animeId}/settings`, { root })
}

/** What the anime's creditless openings and endings follow: its own setting, its queue's, or the global one. */
export type OPEDSource = 'anime' | 'queue' | 'global'

/** The creditless openings and endings the app took for an anime (op_ed.json). */
export interface OPEDRecord {
  media_id: number
  name: string
  hash: string
  release: string
  nyaa_id?: number
  files: string[]
  added_at: string
  follows_episodes?: boolean
  released?: boolean
}

/** GET /animes/{id}/op-ed (decisions/211). */
export interface OPEDStatus {
  enabled: boolean
  source: OPEDSource
  /** What the anime gets without a setting of its own: its queue's, else the global one. */
  inherited: boolean
  record: OPEDRecord | null
  /** The record's torrent is in qBittorrent or was released into the library. */
  in_library: boolean
  /** A downloaded pack of the anime already holds creditless videos. */
  in_pack: boolean
  queued: boolean
  next_search_at: string | null
  last_search_at: string | null
}

/** One OP/ED search's outcome. */
export interface OPEDResult {
  found: boolean
  release?: string
  hash?: string
  files?: string[]
  candidates: number
  checked: number
}

export async function getAnimeOPED(animeId: number): Promise<OPEDStatus> {
  return apiRequest<OPEDStatus>('GET', `/animes/${animeId}/op-ed`)
}

/**
 * Get OP/ED: search Nyaa now for the anime's creditless openings and endings and download only
 * those files. 409 OP_ED_TAKEN or OP_ED_IN_PACK when there is nothing to take.
 */
export async function getOPEDNow(animeId: number): Promise<OPEDResult> {
  return apiRequest<OPEDResult>('POST', `/animes/${animeId}/op-ed`)
}

/** Sets the anime's own OP/ED setting: on, off, or default to follow its queue again. */
export async function updateAnimeOPED(animeId: number, value: 'on' | 'off' | 'default'): Promise<void> {
  return apiRequest<void>('PUT', `/animes/${animeId}/settings`, { op_ed: value })
}

export async function getAnimeDetail(animeId: number): Promise<AnimeDetailResponse> {
  return apiRequest<AnimeDetailResponse>('GET', `/animes/${animeId}/episodes`)
}

export async function downloadEpisode(animeId: number, episodeNumber: number): Promise<void> {
  return apiRequest<void>('POST', `/animes/${animeId}/episodes/${episodeNumber}/download`)
}

export async function deleteEpisode(animeId: number, episodeNumber: number): Promise<void> {
  return apiRequest<void>('DELETE', `/animes/${animeId}/episodes/${episodeNumber}`)
}

export async function releaseEpisode(animeId: number, episodeNumber: number): Promise<void> {
  return apiRequest<void>('POST', `/animes/${animeId}/episodes/${episodeNumber}/release`)
}

/** What "Find again" did for one episode (decisions/208). */
export interface FindAgainEpisode {
  episode: number
  outcome: 'replaced' | 'added' | 'same' | 'none' | 'ask'
  name?: string
}

export interface FindAgainResult {
  episodes: FindAgainEpisode[]
}

/** Searches Nyaa now for one episode and takes its best release; the old one stays until the new one is in the library. */
export async function findAgainEpisode(animeId: number, episodeNumber: number): Promise<FindAgainResult> {
  return apiRequest<FindAgainResult>('POST', `/animes/${animeId}/episodes/${episodeNumber}/find-again`)
}

/** The same for every aired episode of the anime, in one search; missing episodes download too. */
/**
 * Get now (decisions/209): search Nyaa now for an episode the app is waiting for and download its
 * best release, as the check would have after the next sweep. 409 EPISODE_NOT_WAITING when it is
 * already downloaded, blocked or not aired.
 */
export async function getEpisodeNow(animeId: number, episodeNumber: number): Promise<FindAgainResult> {
  return apiRequest<FindAgainResult>('POST', `/animes/${animeId}/episodes/${episodeNumber}/get-now`)
}

export async function findAgainAnime(animeId: number): Promise<FindAgainResult> {
  return apiRequest<FindAgainResult>('POST', `/animes/${animeId}/find-again`)
}

export async function redownloadEpisode(animeId: number, episodeNumber: number): Promise<void> {
  return apiRequest<void>('POST', `/animes/${animeId}/episodes/${episodeNumber}/redownload`)
}

/** pick: the episode picker's row (name, Nyaa id, size), recorded with the release; absent for a pasted magnet. */
export async function replaceEpisodeWithMagnet(
  animeId: number,
  episodeNumber: number,
  magnet: string,
  pick?: { name?: string; nyaa_id?: number; size_bytes?: number; category?: NyaaCategory },
): Promise<void> {
  return apiRequest<void>('POST', `/animes/${animeId}/episodes/${episodeNumber}/replace`, { magnet, ...pick })
}

/**
 * pick: the picker's row (name, Nyaa id, size), recorded with the release; absent for a pasted
 * magnet. skip_files: the files unticked in the picker (qBittorrent only, decisions/165).
 */
export async function replaceAnimeWithMagnet(
  animeId: number,
  magnet: string,
  pick?: { name?: string; nyaa_id?: number; size_bytes?: number; category?: NyaaCategory; skip_files?: string[] },
): Promise<void> {
  return apiRequest<void>('POST', `/animes/${animeId}/replace`, { magnet, ...pick })
}

/** What a release name says, in the release filters' vocabulary; `assumed` lists the fields a smart default filled. */
export interface ReleaseTags {
  group?: string
  resolution?: string
  source?: string
  service?: string
  video_codec?: string
  bit_depth?: number
  audio_codec?: string
  audio_channels?: string
  audio_languages?: string[]
  subtitle_languages?: string[]
  hardsub?: boolean
  container?: string
  version?: number
  repack?: boolean
  uncensored?: boolean
  batch?: boolean
  assumed?: string[]
}

export type ReleaseState = 'downloading' | 'queued' | 'seeding' | 'stopped' | 'released' | 'missing' | 'removed'
export type ReleaseOrigin = 'search' | 'manual' | 'picker' | 'magnet' | 'review' | 'approved' | 'find_again' | 'get_now' | 'found'

/** One torrent that brought an anime's episodes. recorded false: added before release details were kept. */
export interface AnimeReleaseCard {
  hash: string
  name: string
  detail_url?: string
  episodes: number[]
  origin?: ReleaseOrigin
  added_at?: string
  uploaded_at?: string
  size?: number
  seeders?: number
  leechers?: number
  trusted?: boolean
  remake?: boolean
  /** The Nyaa category the release came from; absent for a pasted magnet or a record from before the categories. */
  category?: NyaaCategory
  release: ReleaseTags
  state: ReleaseState
  progress: number
  recorded: boolean
}

export async function getAnimeReleases(animeId: number): Promise<AnimeReleaseCard[]> {
  return apiRequest<AnimeReleaseCard[]>('GET', `/animes/${animeId}/releases`)
}

export async function updateAnimeSettings(animeId: number, settings: AnimeSettings): Promise<void> {
  return apiRequest<void>('PUT', `/animes/${animeId}/settings`, settings)
}

export async function triggerCheck(): Promise<void> {
  return apiRequest<void>('POST', '/check')
}

/**
 * Makes the folder at the library's path the library on record, when the check holds it because its
 * marker is gone (POST /library/adopt, decisions/290). The daemon starts a check.
 */
export async function adoptLibrary(): Promise<{ path: string }> {
  return apiRequest<{ path: string }>('POST', '/library/adopt')
}

export async function startDaemon(): Promise<void> {
  return apiRequest<void>('POST', '/daemon/start')
}

export async function stopDaemon(): Promise<void> {
  return apiRequest<void>('POST', '/daemon/stop')
}

/**
 * The last lines of daemon.log, or of an older, rotated log file named by `file` (one of
 * getLogFiles' names), oldest first.
 */
export async function getLogs(lines?: number, file?: string): Promise<LogsResponse> {
  const params = new URLSearchParams()
  if (lines) params.set('lines', String(lines))
  if (file) params.set('file', file)
  const query = params.toString()
  return apiRequest<LogsResponse>('GET', `/logs${query ? `?${query}` : ''}`)
}

/** One of the daemon's log files: daemon.log (`current`) or an older, rotated one, compressed. */
export interface LogFile {
  name: string
  /** On disk: compressed for a rotated file. */
  size: number
  current: boolean
  /** When its last line was written. */
  ended: string
}

/** The log files: daemon.log first, then the rotated ones, newest first. */
export async function getLogFiles(): Promise<LogFile[]> {
  // Silent: the viewer works on without the list (only the live log to pick), so no toast.
  return apiRequest<LogFile[]>('GET', '/logs/files', null, { silent: true })
}

/**
 * Where the log export downloads from (decisions/222): a zip of every log, redacted, to hand over
 * when looking for a bug. `since` is "" for everything on disk, else a duration like "24h" or "7d".
 */
export function logsExportUrl(since: string): string {
  const params = new URLSearchParams()
  if (since) params.set('since', since)
  const query = params.toString()
  return `${API_BASE_URL}/logs/export${query ? `?${query}` : ''}`
}

/** One folder of a folder listing on the daemon's machine. */
export interface FolderEntry {
  name: string
  path: string
}

/**
 * A folder's folders on the daemon's machine (the folder picker): its parent ("" at a root),
 * whether the daemon can write there, and whether the list was cut short. Path "" is the roots.
 */
export interface FolderListing {
  path: string
  parent: string
  writable: boolean
  folders: FolderEntry[]
  truncated?: boolean
}

/** `silent`: the picker shows its own error in place. */
export async function listFolders(path: string): Promise<FolderListing> {
  return apiRequest<FolderListing>('GET', `/folders?path=${encodeURIComponent(path)}`, null, { silent: true })
}

export async function createFolder(path: string): Promise<FolderEntry> {
  return apiRequest<FolderEntry>('POST', '/folders', { path }, { silent: true })
}

export interface DiagnosticsReport {
  /** The redacted bundle: what the preview shows and the downloaded file carries. */
  bundle: string
  /** Short summary for the issue URL. */
  environment: string
}

/** `silent`: the report screen draws its own failure — it's the screen for reporting failures. */
export async function getDiagnostics(titles: boolean, ctx: ReportContext): Promise<DiagnosticsReport> {
  const params = new URLSearchParams({ titles: String(titles) })
  for (const [key, value] of Object.entries(ctx)) {
    if (value) params.set(key, value)
  }
  return apiRequest<DiagnosticsReport>('GET', `/diagnostics?${params.toString()}`, null, { silent: true })
}

/** Marks the pending crash as handled; it moves to the crashes/ folder. Idempotent. */
export async function dismissPendingCrash(): Promise<void> {
  return apiRequest<void>('DELETE', '/diagnostics/crash', null, { silent: true })
}

export async function getTorrents(): Promise<TorrentInfo[]> {
  // Polled on a short interval by Downloads.svelte (2s), Status.svelte (5s), and
  // AnimeDetail.svelte (2s/15s adaptive) — a transient failure must degrade silently rather
  // than toast on every tick.
  return apiRequest<TorrentInfo[]>('GET', '/torrents', null, { silent: true })
}

/**
 * Files inside a torrent. Fetched ON DEMAND (when the row expands), never embedded in `GET
 * /torrents`: that one is a 2s poll, and putting the list in it would multiply the payload by N for
 * data almost nobody is looking at.
 *
 * `silent` because the open panel refreshes on the screen's same poll tick.
 */
export async function getTorrentFiles(hash: string): Promise<TorrentFile[]> {
  return apiRequest<TorrentFile[]>('GET', `/torrents/${hash}/files`, null, { silent: true })
}

export async function pauseTorrent(hash: string): Promise<void> {
  return apiRequest<void>('POST', `/torrents/${hash}/pause`)
}

export async function resumeTorrent(hash: string): Promise<void> {
  return apiRequest<void>('POST', `/torrents/${hash}/resume`)
}

export async function prioritizeTorrent(hash: string): Promise<void> {
  return apiRequest<void>('POST', `/torrents/${hash}/prioritize`)
}

/**
 * Batch prioritize: ONE request, applied in the order given — N calls to `prioritizeTorrent`
 * would front-push past each other and reverse the batch. Unknown or already-completed hashes
 * are ignored by the backend, so the whole call cannot fail because one episode finished
 * between the render and the click.
 */
export async function prioritizeTorrents(hashes: string[]): Promise<void> {
  return apiRequest<void>('POST', '/torrents/prioritize', { hashes })
}

/** What the bulk "redownload missing files" did. */
export interface RedownloadMissingResult {
  redownloaded: number
  skipped_no_space: number
}

/**
 * Downloads again the missing files of finished direct-mode torrents (decisions/139): the given
 * hashes, or every such torrent when none are given.
 */
export async function redownloadMissingFiles(hashes?: string[]): Promise<RedownloadMissingResult> {
  return apiRequest<RedownloadMissingResult>('POST', '/torrents/redownload-missing', hashes ? { hashes } : undefined)
}

export async function announceTorrent(hash: string): Promise<void> {
  return apiRequest<void>('POST', `/torrents/${hash}/announce`)
}

export async function deleteTorrent(
  hash: string,
  opts: { keepData: boolean; block: boolean },
): Promise<void> {
  const params = new URLSearchParams({
    keep_data: String(opts.keepData),
    block: String(opts.block),
  })
  return apiRequest<void>('DELETE', `/torrents/${hash}?${params.toString()}`)
}

/**
 * Search on AniList. `silent` because the screen draws its own failure notice next to the results —
 * a toast on top of that would say the same thing twice.
 */
export async function searchAniList(
  q: string,
  includeUnreleased = false,
  signal?: AbortSignal,
): Promise<AniListSearchResult[]> {
  // The parameter only travels when it's true: the backend already assumes false, and sending
  // `=false` on every search only bloats the log URL.
  const unreleased = includeUnreleased ? '&include_unreleased=true' : ''
  return apiRequest<AniListSearchResult[]>(
    'GET',
    `/anilist/search?q=${encodeURIComponent(q)}${unreleased}`,
    null,
    { silent: true, signal },
  )
}

export interface TorrentCandidate {
  name: string
  magnet: string
  size_bytes: number
  seeders: number
  leechers: number
  fansub: string
  resolution: string
  is_batch: boolean
  range_start: number
  range_end: number
  nyaa_id: number
  /** The Nyaa category the release came from (decisions/180); sent back with the add (decisions/181). */
  category?: NyaaCategory
  /** What the name says about holding several AniList entries; the detail's mapping confirms it. */
  megapack_signals?: string[]
  /** A pack over the pack ceiling, listed after the ones that fit: picking it is "download anyway" (decisions/197). */
  above_ceiling?: boolean
  /** The best filter that accepts it; `rejected` when the anime has filters and none does (decisions/200). */
  filter?: string
  filter_priority?: number
  rejected?: boolean
  failed_field?: string
}

export interface TorrentCandidateMedia {
  title: string
  cover_image?: string
  format: string
  episodes?: number
}

export interface TorrentCandidates {
  query: string
  media: TorrentCandidateMedia
  items: TorrentCandidate[]
}

export interface TorrentCandidateDetail {
  description_html: string
  files: { name: string; size_bytes: number }[]
  nyaa_url: string
  /** Where each video goes among the anime's franchise entries; absent with fewer than two videos. */
  mapping?: MegapackMapping
}

export interface MegapackFile {
  name: string
  size_bytes: number
  episode?: number
  /** Why an unmapped file has no entry: creditless, no_entry, past_series, no_number. */
  reason?: string
}

export interface MegapackEntry {
  id: number
  title: string
  format: string
  year?: number
  entry_episodes?: number
  episodes: number[]
  files: MegapackFile[]
  bytes: number
  seed?: boolean
}

export interface MegapackMapping {
  megapack: boolean
  entries: MegapackEntry[]
  unmapped: MegapackFile[]
  total_bytes: number
  mapped_bytes: number
}

/**
 * Ranked whole-title packs for the picker. `silent` because the picker draws the Nyaa-down
 * state itself — a toast on top of that would say the same thing twice. `q` only travels when
 * non-empty: the backend already treats a missing param as "use the title".
 */
export async function getTorrentCandidates(
  id: number,
  query?: string,
  signal?: AbortSignal,
  queue?: string,
): Promise<TorrentCandidates> {
  const params = new URLSearchParams()
  const trimmed = query?.trim() ?? ''
  if (trimmed) params.set('q', trimmed)
  // Ranked as the queue Add anime chose, before the anime is in it (decisions/164).
  if (queue) params.set('queue', queue)
  const q = params.size ? `?${params.toString()}` : ''
  return apiRequest<TorrentCandidates>('GET', `/animes/${id}/torrent-candidates${q}`, null, {
    silent: true,
    signal,
  })
}

/** The single-episode picker's list: the pass's own search for one episode, or `query`. */
export async function getEpisodeTorrentCandidates(
  id: number,
  episode: number,
  query?: string,
  signal?: AbortSignal,
): Promise<TorrentCandidates> {
  const trimmed = query?.trim() ?? ''
  const q = trimmed ? `?q=${encodeURIComponent(trimmed)}` : ''
  return apiRequest<TorrentCandidates>('GET', `/animes/${id}/episodes/${episode}/torrent-candidates${q}`, null, {
    silent: true,
    signal,
  })
}

/**
 * Sanitised Nyaa view page for one candidate. Fetched on select, never up front — eight
 * `/view/<id>` on mount is the cost sources.md called out. `silent`: the pane shows the error.
 */
export async function getTorrentCandidateDetail(
  id: number,
  nyaaId: number,
  signal?: AbortSignal,
): Promise<TorrentCandidateDetail> {
  return apiRequest<TorrentCandidateDetail>(
    'GET',
    `/animes/${id}/torrent-candidates/${nyaaId}`,
    null,
    { silent: true, signal },
  )
}

/**
 * Starts tracking a standalone anime and downloads whatever is already aired. Returns how many went
 * in. Optional magnet fields skip the daemon's auto-pick — the picker confirm is what fills them.
 * `silent` because the caller (AddAnime / the picker) toasts the 409s itself.
 */
export async function addStandaloneAnime(
  mediaId: number,
  opts?: { magnet?: string; name?: string; nyaa_id?: number; size_bytes?: number; category?: NyaaCategory; unblacklist?: boolean; queue?: string; skip_files?: string[]; now?: boolean },
): Promise<{ added: number; queued?: boolean }> {
  const body: Record<string, unknown> = { media_id: mediaId }
  // Without a magnet or `now` the anime follows the search queue (decisions/194).
  if (opts?.now) body.now = true
  if (opts?.skip_files?.length) body.skip_files = opts.skip_files
  if (opts?.unblacklist) body.unblacklist = true
  if (opts?.queue) body.queue = opts.queue
  if (opts?.magnet) body.magnet = opts.magnet
  if (opts?.name) body.name = opts.name
  if (opts?.nyaa_id !== undefined) body.nyaa_id = opts.nyaa_id
  if (opts?.size_bytes !== undefined) body.size_bytes = opts.size_bytes
  if (opts?.category) body.category = opts.category
  return apiRequest<{ added: number; queued?: boolean }>('POST', '/standalone-animes', body, { silent: true })
}

/** What DELETE /animes/{id} did. */
export interface AnimeDeleteResult {
  /** The anime was added by hand and is no longer tracked. */
  removed: boolean
  deleted_episodes: number
  blacklisted: boolean
}

/**
 * Removes an anime added by hand (its files too with deleteFiles), or deletes a list anime's files
 * and/or blacklists it: a list would bring the anime back, so the app can't remove it (decisions/155).
 */
export async function deleteAnime(
  mediaId: number,
  opts: { deleteFiles: boolean; blacklist: boolean },
): Promise<AnimeDeleteResult> {
  const params = new URLSearchParams({ delete_files: String(opts.deleteFiles), blacklist: String(opts.blacklist) })
  return apiRequest<AnimeDeleteResult>('DELETE', `/animes/${mediaId}?${params.toString()}`)
}

/** One anime on the app's blacklist. */
export interface BlacklistEntry {
  anime_id: number
  name: string
  cover?: string
  format?: string
  blacklisted_at: string
  /** Unfinished torrents the blacklist paused; taking it off resumes them. */
  paused: number
  /** Downloaded episodes the app still has; their files stay. */
  episodes: number
}

export async function getBlacklist(): Promise<BlacklistEntry[]> {
  return (await apiRequest<BlacklistEntry[] | null>('GET', '/blacklist')) ?? []
}

export async function blacklistAnime(mediaId: number): Promise<void> {
  return apiRequest<void>('POST', '/blacklist', { media_id: mediaId })
}

export async function unblacklistAnime(mediaId: number): Promise<void> {
  return apiRequest<void>('DELETE', `/blacklist/${mediaId}`)
}

export async function removeStandaloneAnime(mediaId: number, deleteEpisodes: boolean): Promise<void> {
  const params = new URLSearchParams({ delete_episodes: String(deleteEpisodes) })
  return apiRequest<void>('DELETE', `/standalone-animes/${mediaId}?${params.toString()}`)
}

// One request for N episodes: a pack they share is only freed when its episodes leave together.
export async function batchDeleteEpisodes(animeId: number, episodes: number[]): Promise<void> {
  return apiRequest<void>('POST', `/animes/${animeId}/episodes/batch-delete`, { episodes })
}

export interface BatchRedownloadResult {
  redownloaded: number[]
  failed: { episode: number; error: string }[]
}

// One failure does not stop the others; the result lists both.
export async function batchRedownloadEpisodes(animeId: number, episodes: number[]): Promise<BatchRedownloadResult> {
  return apiRequest<BatchRedownloadResult>('POST', `/animes/${animeId}/episodes/batch-redownload`, { episodes })
}

export interface RenderedWebhook {
  method: string
  url: string
  headers: Record<string, string>
  body: string
}

// The preset goes in the body, not by name: the form is previewed before it is saved.
export async function previewWebhook(preset: WebhookPreset): Promise<RenderedWebhook> {
  return apiRequest<RenderedWebhook>('POST', '/notifications/webhooks/preview', preset)
}

export async function testWebhook(name: string): Promise<void> {
  const res = await fetch(
    `/api/v1/notifications/webhooks/${encodeURIComponent(name)}/test`,
    { method: 'POST' }
  )
  if (!res.ok) {
    const data = await res.json()
    throw new Error(data.error?.message ?? 'Failed to test webhook')
  }
}


/**
 * A release held for review (decisions/172): its name is one word off the anime's title, so it is
 * never downloaded on its own. Accept downloads it and keeps `title` as an alias of the anime.
 */
export interface HeldRelease {
  id: string
  anime_id: number
  anime_name: string
  cover?: string
  name: string
  /** The name's title part: the alias Accept keeps, the title a title-wide Reject remembers. */
  title: string
  magnet: string
  detail_url?: string
  size?: number
  seeders?: number
  uploaded_at?: string
  is_batch?: boolean
  /** The anime's episodes it was found for that are still missing. */
  episodes: number[]
  held_at: string
  /**
   * Why it is held: absent for a name one word off the title (decisions/172); "large" for a sure
   * match over ask_first_above_gb waiting for the user's OK (decisions/196).
   */
  kind?: "large"
}

/**
 * One source of a list made in the app (decisions/199): exactly one of an account's status list
 * (account + status), an AniList custom list (account + custom_list) or the anime added by hand.
 */
export interface ListSource {
  account?: string
  status?: string
  custom_list?: string
  added_by_hand?: boolean
}

/** A list made in the app, and the anime it holds now (what the last check read). */
export interface AnimeList {
  id: string
  name: string
  sources?: ListSource[]
  anime?: number[]
  except?: number[]
  members: number[]
}

/** The list statuses a source can name; MyAnimeList's arrive mapped onto them. */
export const LIST_STATUSES = ['CURRENT', 'PLANNING', 'COMPLETED', 'DROPPED', 'PAUSED', 'REPEATING'] as const

export async function getLists(): Promise<AnimeList[]> {
  return (await apiRequest<AnimeList[]>('GET', '/lists')) ?? []
}

export async function createList(name: string): Promise<AnimeList> {
  return apiRequest<AnimeList>('POST', '/lists', { name })
}

/** Saves a whole list; the server keeps its id. */
export async function saveList(list: AnimeList): Promise<AnimeList> {
  const { members: _members, ...body } = list
  return apiRequest<AnimeList>('PUT', '/lists/' + encodeURIComponent(list.id), body)
}

export async function deleteList(id: string): Promise<void> {
  return apiRequest<void>('DELETE', '/lists/' + encodeURIComponent(id))
}

export type NotStatedMode = 'smart_and_groups' | 'smart' | 'not_stated_passes' | 'not_stated_fails'
export const NOT_STATED_MODES: NotStatedMode[] = ['smart_and_groups', 'smart', 'not_stated_passes', 'not_stated_fails']

export interface KnownGroup {
  group: string
  service?: string
  source?: string
  video_codec?: string
  audio_codec?: string
  audio_channels?: string
  audio_languages?: string[]
  subtitle_languages?: string[]
}

/** One field of a filter: one of Match (all of it with logic "all"), none of Except. */
export interface ValueSet {
  match?: string[]
  except?: string[]
  logic?: 'any' | 'all'
}

export interface NumberRange {
  min?: number
  max?: number
}

/** A filter on the lists made in the app (decisions/200): every field set must pass. */
export interface Filter {
  id: string
  name: string
  enabled: boolean
  lists?: string[]
  priority: number
  kinds?: ('episode' | 'pack' | 'movie')[]
  when_not_stated?: NotStatedMode | ''
  resolutions?: ValueSet
  sources?: ValueSet
  services?: ValueSet
  video_codecs?: ValueSet
  bit_depths?: ValueSet
  audio_codecs?: ValueSet
  audio_channels?: ValueSet
  audio_languages?: ValueSet
  subtitle_languages?: ValueSet
  subtitles?: ValueSet
  containers?: ValueSet
  release_groups?: ValueSet
  other?: ValueSet
  releases?: { match?: string[]; except?: string[]; regex?: boolean }
  size_gb_per_episode?: NumberRange
  seeders?: NumberRange
}

export async function getFilters(): Promise<Filter[]> {
  return (await apiRequest<Filter[]>('GET', '/filters')) ?? []
}

export async function createFilter(name: string): Promise<Filter> {
  return apiRequest<Filter>('POST', '/filters', { name })
}

export async function saveFilter(filter: Filter): Promise<Filter> {
  return apiRequest<Filter>('PUT', '/filters/' + encodeURIComponent(filter.id), filter)
}

export async function deleteFilter(id: string): Promise<void> {
  return apiRequest<void>('DELETE', '/filters/' + encodeURIComponent(id))
}

/** The lists that hold an anime now and the filters that apply to it, best first. */
export interface AnimeFilters {
  lists: string[]
  filters: { id: string; name: string; priority: number }[]
}

export async function getAnimeFilters(id: number, opts: { silent?: boolean } = {}): Promise<AnimeFilters> {
  return apiRequest<AnimeFilters>('GET', `/animes/${id}/filters`, null, opts)
}

/** A remembered Reject: a release by its name, or every release whose title part is `title`. */
export interface Rejection {
  anime_id: number
  name?: string
  title?: string
  at: string
}

export interface ReviewsResponse {
  held: HeldRelease[]
  /** Only for one anime (getReviews(animeId)). */
  rejected?: Rejection[]
}

/** The releases held for review, newest first; with an anime, also its remembered rejections. */
export async function getReviews(animeId?: number, opts?: { silent?: boolean }): Promise<ReviewsResponse> {
  const path = animeId ? `/reviews?anime=${animeId}` : '/reviews'
  const resp = await apiRequest<ReviewsResponse | null>('GET', path, null, { silent: opts?.silent ?? false })
  return { held: resp?.held ?? [], rejected: resp?.rejected ?? [] }
}

/** Downloads a held release; `alias` is the title kept as a name of the anime ("" when it had it). */
export async function acceptReview(id: string): Promise<{ episodes: number; alias?: string }> {
  return apiRequest<{ episodes: number; alias?: string }>('POST', `/reviews/${encodeURIComponent(id)}/accept`)
}

/** Takes a held release off the list, remembering the release, its title, both or neither. */
export async function rejectReview(
  id: string,
  remember: { release: boolean; title: boolean },
): Promise<{ removed: number }> {
  return apiRequest<{ removed: number }>('POST', `/reviews/${encodeURIComponent(id)}/reject`, {
    remember_release: remember.release,
    remember_title: remember.title,
  })
}

/** Undoes a remembered rejection, by the release's name or by the title. */
export async function forgetRejection(animeId: number, what: { name?: string; title?: string }): Promise<void> {
  const params = new URLSearchParams({ anime: String(animeId) })
  if (what.name) params.set('name', what.name)
  if (what.title) params.set('title', what.title)
  return apiRequest<void>('DELETE', `/reviews/rejections?${params.toString()}`)
}

/** A found file's state (decisions/215). */
export type FoundState = 'no_anime' | 'waiting' | 'unmatched' | 'failed' | 'adopted'

/**
 * A video file already on disk, from a folder the user scanned (decisions/215): matched to the Nyaa
 * torrent it came from by exact size and bytes, then adopted where it is (recorded and seeded).
 */
export interface FoundFile {
  id: string
  path: string
  size: number
  folder: string
  anime_id?: number
  anime_name?: string
  anime_by_user?: boolean
  state: FoundState
  /** Why a file is unmatched or failed. */
  reason?: string
  /** A Nyaa upload the user named for it. */
  nyaa_id?: number
  torrent_name?: string
  info_hash?: string
  torrent_path?: string
  torrent_nyaa_id?: number
  episodes?: number[]
  found_at: string
  updated_at: string
}

export interface FoundScanStatus {
  running: boolean
  folder?: string
  started_at?: string
  finished_at?: string
  added: number
  error?: string
}

export interface FoundFilesResponse {
  files: FoundFile[]
  scan: FoundScanStatus
}

/** The found files and the running or last scan. */
export async function getFoundFiles(opts?: { silent?: boolean }): Promise<FoundFilesResponse> {
  const resp = await apiRequest<FoundFilesResponse | null>('GET', '/found-files', null, { silent: opts?.silent ?? false })
  return { files: resp?.files ?? [], scan: resp?.scan ?? { running: false, added: 0 } }
}

/** Starts a scan of a folder (any folder qBittorrent can see); it runs in the background. */
export async function scanFoundFiles(folder: string): Promise<FoundScanStatus> {
  return apiRequest<FoundScanStatus>('POST', '/found-files/scan', { folder })
}

/** Gives a found file its anime (and, with sameFolder, every file of its folder not adopted yet). */
export async function setFoundAnime(id: string, animeId: number, sameFolder: boolean): Promise<FoundFile> {
  return apiRequest<FoundFile>('POST', `/found-files/${encodeURIComponent(id)}/anime`, {
    anime_id: animeId,
    same_folder: sameFolder,
  })
}

/** Names the Nyaa upload (an id or a nyaa.si/view/<id> address) a found file came from. */
export async function setFoundTorrent(id: string, nyaa: string): Promise<FoundFile> {
  return apiRequest<FoundFile>('POST', `/found-files/${encodeURIComponent(id)}/torrent`, { nyaa })
}

/** Looks for an unmatched or failed file's torrent again. */
export async function retryFoundFile(id: string): Promise<FoundFile> {
  return apiRequest<FoundFile>('POST', `/found-files/${encodeURIComponent(id)}/retry`)
}

/** Takes a found file off the list; the file itself is never touched. */
export async function forgetFoundFile(id: string): Promise<void> {
  return apiRequest<void>('DELETE', `/found-files/${encodeURIComponent(id)}`)
}

/** One more name of an anime (decisions/173): learned from an Accept, or typed. */
export interface AnimeAlias {
  name: string
  typed?: boolean
  at: string
}

export interface AnimeAliasesResponse {
  aliases: AnimeAlias[]
  /** The typed_aliases option: off, typed aliases are kept but unused, and none can be added. */
  typed_aliases: boolean
}

export async function getAnimeAliases(animeId: number, opts?: { silent?: boolean }): Promise<AnimeAliasesResponse> {
  return apiRequest<AnimeAliasesResponse>('GET', `/animes/${animeId}/aliases`, null, { silent: opts?.silent ?? false })
}

export async function addAnimeAlias(animeId: number, name: string): Promise<AnimeAliasesResponse> {
  return apiRequest<AnimeAliasesResponse>('POST', `/animes/${animeId}/aliases`, { name })
}

export async function removeAnimeAlias(animeId: number, name: string): Promise<AnimeAliasesResponse> {
  return apiRequest<AnimeAliasesResponse>('DELETE', `/animes/${animeId}/aliases?name=${encodeURIComponent(name)}`)
}

// --- The in-app browser (the in-app browser spec; no CLI, decisions/185) ---

/** GET /api/v1/browser. */
export interface BrowserStatus {
  /** False on Windows and macOS: no KasmVNC there. */
  supported: boolean
  /** KasmVNC and Firefox were found. */
  installed: boolean
  /** What wasn't found: kasmvnc, firefox, window_manager (optional). */
  missing: string[]
  /** A regular Firefox refuses the unsigned gathering add-on. */
  firefox_esr: boolean
  running: boolean
  starting: boolean
  started_at?: string
  viewers: number
  /** The render node Firefox draws with; absent = software. */
  gpu?: string
  sandboxed: boolean
  sandbox_note?: string
  ublock?: string
  ublock_error?: string
  access: BrowserAccess
  lan: boolean
  lan_port?: number
  idle_stop_minutes: number
  /** The pixel ratio Firefox draws at (absent or 1 = 1x). */
  scale?: number
  /** browser_quality, for the frame's address. */
  quality: BrowserQuality
  last_error?: string
}

/** One release lifted from a page browsed in the app's Firefox. */
export interface GatheredRelease {
  /** nyaa-<id>, btih-<info hash> or url-<hash>. */
  id: string
  name: string
  magnet?: string
  torrent_url?: string
  view_url?: string
  nyaa_id?: number
  size?: string
  size_bytes?: number
  seeders?: number
  leechers?: number
  category?: string
  published?: string
  page_url: string
  page_title?: string
  first_seen: string
  last_seen: string
  clicked_at?: string
  starred: boolean
  sent_to?: number[]
  sent_at?: string
}

export interface GatheredPageSummary {
  url: string
  title: string
  seen: string
  links: number
  releases: number
}

export interface GatheredPage {
  url: string
  title: string
  seen: string
  links: { href: string; text?: string }[]
  releases: number
}

export interface Gathered {
  releases: GatheredRelease[]
  pages: GatheredPageSummary[]
  total_releases: number
  total_pages: number
}

/** The "browser_gathered" WebSocket message: a page arrived from the add-on. */
export interface BrowserGatheredEvent {
  page_url: string
  page_title: string
  new_releases: number
  releases: number
  clicked?: GatheredRelease
}

export async function getBrowserStatus(opts: { silent?: boolean } = {}): Promise<BrowserStatus> {
  return apiRequest<BrowserStatus>('GET', '/browser', null, { silent: opts.silent })
}

/**
 * Starts the browser, or adjusts a running one: Firefox draws at `pixelRatio` (the screen's
 * devicePixelRatio), and one drawing at another restarts at it, its tabs restored.
 */
export async function startBrowser(pixelRatio = 1, opts: { silent?: boolean } = {}): Promise<BrowserStatus> {
  return apiRequest<BrowserStatus>('POST', '/browser/start', { pixel_ratio: pixelRatio }, { silent: opts.silent })
}

export async function stopBrowser(): Promise<BrowserStatus> {
  return apiRequest<BrowserStatus>('POST', '/browser/stop')
}

export async function getGathered(q = '', limit = 0, signal?: AbortSignal): Promise<Gathered> {
  const params = new URLSearchParams()
  if (q.trim()) params.set('q', q.trim())
  if (limit > 0) params.set('limit', String(limit))
  const qs = params.toString()
  return apiRequest<Gathered>('GET', `/browser/gathered${qs ? `?${qs}` : ''}`, null, { silent: true, signal })
}

export async function getGatheredPage(url: string): Promise<GatheredPage> {
  return apiRequest<GatheredPage>('GET', `/browser/gathered/page?url=${encodeURIComponent(url)}`)
}

export async function getGatheredRelease(id: string): Promise<GatheredRelease> {
  return apiRequest<GatheredRelease>('GET', `/browser/gathered/releases/${encodeURIComponent(id)}`)
}

export async function updateGatheredRelease(
  id: string,
  change: { starred?: boolean; sent_to?: number },
): Promise<GatheredRelease> {
  return apiRequest<GatheredRelease>('PATCH', `/browser/gathered/releases/${encodeURIComponent(id)}`, change)
}

export async function removeGatheredRelease(id: string): Promise<void> {
  return apiRequest<void>('DELETE', `/browser/gathered/releases/${encodeURIComponent(id)}`)
}

export async function clearGathered(): Promise<void> {
  return apiRequest<void>('DELETE', '/browser/gathered')
}

// Backups (decisions/261). The types live in lib/api/backups.ts.
export async function listBackups(): Promise<import('./backups.js').BackupsResponse> {
  return apiRequest('GET', '/backups')
}

export async function createBackup(): Promise<import('./backups.js').BackupInfo> {
  return apiRequest('POST', '/backups')
}

export async function restoreBackupSettings(name: string): Promise<{ restored: string; safety_backup: string }> {
  return apiRequest('POST', `/backups/${encodeURIComponent(name)}/restore-settings`)
}

// ---------------------------------------------------------------------------------------------
// Books: manga and light novels from Nyaa's Literature (the books spec; decisions/228-232).

/** A number or a range of numbers ("12", "1-3", "99.5"), as the API writes volumes and chapters. */
export type BookNumberRange = string

export type BookKind = 'manga' | 'light_novel'

export interface BookMedia {
  id: number
  idMal?: number
  status: string
  format: string
  title: { romaji?: string | null; english?: string | null; native?: string | null }
  synonyms?: string[]
  /** AniList's counts, set once the title is finished; null while it runs. */
  volumes: number | null
  chapters: number | null
  coverImage?: { large?: string; medium?: string }
  startDate?: { year?: number | null }
}

export interface BookReadingSource {
  /** "anilist:<user>" or "mal:<user>". */
  account: string
  status: string
  progress_volumes: number
  progress: number
}

export interface BookDownload {
  hash: string
  media_id: number
  name: string
  kind: string
  release: string
  nyaa_id?: number
  files: string[]
  volumes?: BookNumberRange[]
  chapters?: BookNumberRange[]
  format?: string
  size_bytes: number
  origin: string
  added_at: string
  released?: boolean
  /** "downloading", "seeding", "in library" or "gone". */
  state: string
  progress: number
}

export interface BookTitle {
  media_id: number
  name: string
  kind: BookKind
  by_hand?: boolean
  added_at: string
  /** The title's own switch; absent follows the default (on). */
  auto_download?: boolean
  /** A books download folder by name; absent takes the fill order. */
  root?: string
  media?: BookMedia
  lists?: BookReadingSource[]
  auto_downloads: boolean
  /** On one title's view only (GET /books/{id}). */
  downloads?: BookDownload[]
  owned_volumes?: BookNumberRange[]
  /** The volumes the last search left missing; absent before the title's first search. */
  missing?: number[]
  last_search_at?: string
  search_error?: string
  queued: boolean
  next_search_at?: string
}

export interface BooksStatus {
  enabled: boolean
  titles: BookTitle[]
  media_error?: string
  lists_read_at?: string
  check_error?: string
}

export interface BookSearchResult extends BookMedia {
  kind: BookKind
  /** The site that has it; a Kitsu title's id is the app's own. */
  source: 'anilist' | 'kitsu'
  followed: boolean
  /** The id it is followed under, which can be another source's. */
  followed_id?: number
}

export interface BookRelease {
  title: string
  alt_titles?: string[]
  volumes?: BookNumberRange[]
  chapters?: BookNumberRange[]
  /** One chapter of the volume it names, not the volume. */
  volume_chapter?: boolean
  unmarked?: BookNumberRange[]
  extras?: string[]
  edition?: string
  source?: string
  publisher?: string
  fan_tl?: boolean
  groups?: string[]
  completed?: boolean
  bundle?: boolean
  audiobook?: boolean
  light_novel?: boolean
}

export interface BookCandidate {
  id: number
  name: string
  magnet: string
  size?: number
  seeders: string
  leechers?: number
  date: string
  trusted?: boolean
  remake?: boolean
  nyaa_id: number
  release: BookRelease
}

export interface BookFile {
  name: string
  size_bytes: number
  kind: string
  format?: string
  volumes?: BookNumberRange[]
  chapters?: BookNumberRange[]
  /** One chapter of the volume it names, not the volume. */
  volume_chapter?: boolean
  unmarked?: BookNumberRange[]
  ticked: boolean
}

export interface BookCandidateFiles {
  nyaa_id: number
  kind: string
  release?: { name: string; magnet: string; size?: number; seeders: string }
  files: BookFile[]
}

export interface BookNowResult {
  added: string[]
  missing: number[]
  error?: string
}

export async function getBooks(opts: { silent?: boolean } = {}): Promise<BooksStatus> {
  return apiRequest<BooksStatus>('GET', '/books', null, opts)
}

export async function getBook(mediaId: number): Promise<BookTitle> {
  return apiRequest<BookTitle>('GET', `/books/${mediaId}`)
}

/** Follows an AniList manga or light novel by hand (POST /books). */
export async function followBook(mediaId: number): Promise<BookTitle> {
  return apiRequest<BookTitle>('POST', '/books', { media_id: mediaId })
}

/** Follows any series by its name and kind: Kitsu's title of that name when it has one, else the name alone. */
export async function followBookByName(name: string, kind: BookKind): Promise<BookTitle> {
  return apiRequest<BookTitle>('POST', '/books', { name, kind })
}

/** Stops following a title added by hand; its volumes stay. */
export async function unfollowBook(mediaId: number): Promise<void> {
  return apiRequest<void>('DELETE', `/books/${mediaId}`)
}

export async function searchBooks(q: string, signal?: AbortSignal): Promise<BookSearchResult[]> {
  return apiRequest<BookSearchResult[]>('GET', `/books/search?q=${encodeURIComponent(q)}`, null, { silent: true, signal })
}

export async function getBookCandidates(mediaId: number, q = ''): Promise<BookCandidate[]> {
  const query = q.trim() ? `?q=${encodeURIComponent(q.trim())}` : ''
  return apiRequest<BookCandidate[]>('GET', `/books/${mediaId}/candidates${query}`)
}

export async function getBookCandidateFiles(mediaId: number, nyaaId: number): Promise<BookCandidateFiles> {
  return apiRequest<BookCandidateFiles>('GET', `/books/${mediaId}/candidates/${nyaaId}`)
}

export async function downloadBook(
  mediaId: number,
  body: { nyaa_id: number; magnet?: string; name?: string; size_bytes?: number; skip_files?: string[] },
): Promise<BookDownload> {
  return apiRequest<BookDownload>('POST', `/books/${mediaId}/download`, body)
}

/** The title's search now, and the fixed rule over what it finds (decisions/232). */
export async function getBookNow(mediaId: number): Promise<BookNowResult> {
  return apiRequest<BookNowResult>('POST', `/books/${mediaId}/get-now`)
}

/** One Literature upload the daily scan judged (GET /books/daily). */
export interface BookScanRelease {
  nyaa_id: number
  name: string
  size_bytes: number
  verdict: 'taken' | 'skipped' | 'failed'
  reason?: string
  kind?: string
  /** The title it matched, by its id (AniList's, or the app's own); 0 or absent for none; title is that one's name or the name's own title. */
  media_id?: number
  title?: string
  /** The followed title it belongs to now; absent for none. */
  followed_id?: number
}

export interface BookScan {
  sweep_read_at: string
  at: string
  releases: BookScanRelease[]
}

export interface BookScanView {
  enabled: boolean
  last: BookScan | null
  /** The scan judges its sweep again soon: Nyaa or AniList couldn't be read. */
  waiting?: boolean
}

/** The daily scan: whether it is on and what the last one made of the sweep (GET /books/daily). */
export async function getBookDaily(): Promise<BookScanView> {
  return apiRequest<BookScanView>('GET', '/books/daily')
}

/** POST /books/past-scan's body (decisions/292); every field optional, the daemon fills defaults. */
export interface PastScanRequest {
  query?: string
  /** Listing pages, 75 releases each: default 10, at most 100. */
  pages?: number
  min_seeders?: number
  max_gb?: number
}

/** The running or last past scan since the daemon started (GET /books/past-scan). */
export interface PastScanStatus {
  running: boolean
  request?: PastScanRequest
  started_at?: string
  finished_at?: string
  /** "finished", "pages", "budget", "stopped" or "error"; absent while it runs. */
  end?: string
  error?: string
  pages_read: number
  judged: number
  taken: number
  taken_bytes: number
  /** Taken and failed releases, then the latest skipped ones. */
  releases: BookScanRelease[]
  /** Every skip, counted by its reason. */
  skipped: Record<string, number>
}

export async function getPastScan(opts: { silent?: boolean } = {}): Promise<PastScanStatus> {
  return apiRequest<PastScanStatus>('GET', '/books/past-scan', null, opts)
}

export async function startPastScan(req: PastScanRequest): Promise<PastScanRequest> {
  return apiRequest<PastScanRequest>('POST', '/books/past-scan', req)
}

export async function stopPastScan(): Promise<{ stopped: boolean }> {
  return apiRequest<{ stopped: boolean }>('POST', '/books/past-scan/stop')
}

/** auto_download: "on", "off" or "default"; root: a books folder's name, or "" for the fill order. */
export async function setBookSettings(mediaId: number, settings: { auto_download?: 'on' | 'off' | 'default'; root?: string }): Promise<BookTitle> {
  return apiRequest<BookTitle>('PUT', `/books/${mediaId}/settings`, settings)
}
