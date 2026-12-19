<script lang="ts">
  // Config — spec §9.4 (Phase 6). Pure re-skin: NO behavior change (decision D5). The Save button
  // is still the only write path — no autosave, no debounce — because `PUT /config` validates
  // everything at once and does filesystem I/O (`Librarian.ProbePath`), so saving mid-typing would
  // produce a 400 on every keystroke.
  //
  // The new layout is the 196px side index with ONE group visible at a time. The list fields
  // (anilist_usernames, mal_usernames, excluded_lists) swapped the "input + button +" pair for
  // artboard 1e's ChipsInput.
  import { onDestroy, onMount } from "svelte";
  import { ArrowUpRight, Check, Download } from "@lucide/svelte";
  import {
    getConfig,
    updateConfig,
    triggerCheck,
    testTorrentClient,
    shokoLogin,
    getShokoStatus,
    shokoSync,
    logsExportUrl,
    SECRET_PLACEHOLDER,
    type Config,
    type KnownGroup,
    type DownloadRoot,
    type ShokoDownloadFolder,
    type ShokoImportFolder,
    type ShokoStatus,
    type TorrentClientTestResult,
  } from "../lib/api/client.js";
  import Loading from "../components/Loading.svelte";
  import LogViewer from "../components/LogViewer.svelte";
  import Input from "../components/Input.svelte";
  import FolderPicker from "../components/FolderPicker.svelte";
  import { withScheme } from "../lib/domain/url.js";
  import Button from "../components/ui/Button.svelte";
  import ChipsInput from "../components/ui/ChipsInput.svelte";
  import Toggle from "../components/ui/Toggle.svelte";
  import NyaaSectionsEditor from "../components/NyaaSectionsEditor.svelte";
  import SearchWindowsEditor from "../components/SearchWindowsEditor.svelte";
  import { DEFAULT_NYAA_SECTIONS, normalizeSections, summarizeSections, type NyaaCategory } from "../lib/domain/nyaaSections.js";
  import { toast } from "../lib/stores/toast.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { setUnsaved, snapshot } from "../lib/stores/unsavedChanges.js";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import { section as currentSection, type Section } from "../lib/stores/section.js";
  import UpdatePanel from "../components/UpdatePanel.svelte";
  import { savedUpdateSettings } from "../lib/stores/updates.js";
  import {
    ONBOARDING_STEP_IDS,
    onboardingDismissed,
    onboardingDone,
  } from "../lib/stores/onboarding.js";

  type GroupId = "library" | "anilist" | "downloads" | "books" | "search" | "client" | "shoko" | "browser" | "general" | "logs";

  $: T = $locale && {
    title: m.config_title(),
    subtitle: m.config_subtitle(),
    missingBanner: m.config_missing_banner(),
    loading: m.config_loading(),
    navLabel: m.config_nav_label(),
    requiredLegend: m.config_required_legend(),
    groupMissing: m.config_group_missing(),
    chipsPlaceholder: m.config_chips_placeholder(),
    linkPriorities: m.nav_priorities(),
    linkNotifications: m.nav_notifications(),
    labelUsername: m.config_label_username(),
    hintAnilistUsernames: m.config_hint_anilist_usernames(),
    labelMalUsernames: m.config_label_mal_usernames(),
    hintMalUsernames: m.config_hint_mal_usernames(),
    labelCompletedPath: m.config_label_completed_path(),
    hintCompletedPathDirect: m.config_hint_completed_path_direct(),
    labelDeleteWatched: m.config_label_delete_watched(),
    labelWatchedKeep: m.config_label_watched_keep(),
    hintWatchedKeep: m.config_hint_watched_keep(),
    labelCheckInterval: m.config_label_check_interval(),
    labelMaxEpisodes: m.config_label_max_episodes(),
    hintMaxEpisodes: m.config_hint_max_episodes(),
    labelRetryLimit: m.config_label_retry_limit(),
    labelMaxBatchSize: m.config_label_max_batch_size(),
    hintMaxBatchSize: m.config_hint_max_batch_size(),
    labelMaxEpisodeSize: m.config_label_max_episode_size(),
    hintMaxEpisodeSize: m.config_hint_max_episode_size(),
    labelMinSeeders: m.config_label_min_seeders(),
    hintMinSeeders: m.config_hint_min_seeders(),
    labelMaxSearchPages: m.config_label_max_search_pages(),
    hintMaxSearchPages: m.config_hint_max_search_pages(),
    labelNyaaRequestDelay: m.config_label_nyaa_request_delay(),
    hintNyaaRequestDelay: m.config_hint_nyaa_request_delay(),
    labelMinFreeDisk: m.config_label_min_free_disk(),
    hintMinFreeDisk: m.config_hint_min_free_disk(),
    labelMaxConcurrent: m.config_label_max_concurrent(),
    hintMaxConcurrent: m.config_hint_max_concurrent(),
    labelDisableSeeding: m.config_label_disable_seeding(),
    hintDisableSeeding: m.config_hint_disable_seeding(),
    labelCheckForUpdates: m.config_label_check_for_updates(),
    hintCheckForUpdates: m.config_hint_check_for_updates(),
    labelRenameJellyfin: m.config_label_rename_jellyfin(),
    labelAutoDeleteDownloads: m.config_label_auto_delete_downloads(),
    hintAutoDeleteDownloads: m.config_hint_auto_delete_downloads(),
    labelPartFiles: m.config_label_part_files(),
    hintPartFiles: m.config_hint_part_files(),
    labelIncompletePath: m.config_label_incomplete_path(),
    hintClientIntro: m.config_hint_client_intro(),
    labelQBittorrentURL: m.config_label_qbittorrent_url(),
    hintQBittorrentURL: m.config_hint_qbittorrent_url(),
    labelQBittorrentUsername: m.config_label_qbittorrent_username(),
    labelQBittorrentPassword: m.config_label_qbittorrent_password(),
    hintQBittorrentPassword: m.config_hint_qbittorrent_password(),
    labelQBittorrentAPIKey: m.config_label_qbittorrent_api_key(),
    hintQBittorrentAPIKey: m.config_hint_qbittorrent_api_key(),
    labelQBittorrentCategory: m.config_label_qbittorrent_category(),
    hintQBittorrentCategory: m.config_hint_qbittorrent_category(),
    labelQBittorrentManage: m.config_label_qbittorrent_manage_settings(),
    hintQBittorrentManage: m.config_hint_qbittorrent_manage_settings(),
    hintMaxConcurrentQBitManaged: m.config_hint_max_concurrent_qbittorrent_managed(),
    hintMaxConcurrentQBitOwn: m.config_hint_max_concurrent_qbittorrent_own(),
    labelQBitUploadFloor: m.config_label_qbittorrent_disable_seeding_upload(),
    hintQBitUploadFloor: m.config_hint_qbittorrent_disable_seeding_upload(),
    labelQBittorrentPathMap: m.config_label_qbittorrent_path_map(),
    hintQBittorrentPathMap: m.config_hint_qbittorrent_path_map(),
    pathMapApp: m.config_path_map_app(),
    pathMapQBittorrent: m.config_path_map_qbittorrent(),
    pathMapAdd: m.config_path_map_add(),
    pathMapRemove: m.config_path_map_remove(),
    btnTestQBittorrent: m.config_btn_test_qbittorrent(),
    qbittorrentTesting: m.config_qbittorrent_testing(),
    hintIncompletePath: m.config_hint_incomplete_path(),
    labelIncompleteMinFree: m.config_label_incomplete_min_free_disk(),
    hintIncompleteMinFree: m.config_hint_incomplete_min_free_disk(),
    labelSeasonNumbering: m.config_label_season_numbering(),
    hintSeasonNumbering: m.config_hint_season_numbering(),
    labelExcludedList: m.config_label_excluded_list(),
    hintExcludedList: m.config_hint_excluded_list(),
    labelDownloadStatuses: m.config_label_download_statuses(),
    hintDownloadStatuses: m.config_hint_download_statuses(),
    labelDownloadMediaStatuses: m.config_label_download_media_statuses(),
    hintDownloadMediaStatuses: m.config_hint_download_media_statuses(),
    labelDeleteStatuses: m.config_label_delete_statuses(),
    hintDeleteStatuses: m.config_hint_delete_statuses(),
    statusLabels: {
      CURRENT:   m.config_status_current(),
      REPEATING: m.config_status_repeating(),
      PLANNING:  m.config_status_planning(),
      PAUSED:    m.config_status_paused(),
      DROPPED:   m.config_status_dropped(),
      COMPLETED: m.config_status_completed(),
      RELEASING: m.config_status_releasing(),
      FINISHED:  m.config_status_finished(),
      CANCELLED: m.config_status_cancelled(),
      HIATUS:    m.config_status_hiatus(),
    } as Record<string, string>,
    onboardingRestoreLabel: m.onboarding_restore_label(),
    onboardingRestoreHint: m.onboarding_restore_hint(),
    onboardingRestoreButton: m.onboarding_restore_button(),
    btnRunCheck: m.config_btn_run_check(),
    btnSave: m.config_btn_save(),
    btnSaving: m.config_btn_saving(),
  }

  /**
   * Index order. Library first because it hosts the screen's only required field — and it's where
   * `#/config?missingConfig=true` sends the user.
   *
   * `advanced` draws the divider above the item: "Torrent search" is fine-tuning of torrent
   * selection, not something a new install needs to touch.
   */
  $: groups = ($locale && [
    { id: "library" as GroupId, label: m.config_section_library(), advanced: false },
    { id: "anilist" as GroupId, label: m.config_section_anilist(), advanced: false },
    { id: "downloads" as GroupId, label: m.config_section_downloads(), advanced: false },
    { id: "books" as GroupId, label: m.config_section_books(), advanced: false },
    { id: "client" as GroupId, label: m.config_section_client(), advanced: false },
    { id: "shoko" as GroupId, label: m.config_section_shoko(), advanced: false },
    { id: "browser" as GroupId, label: m.config_section_browser(), advanced: false },
    { id: "general" as GroupId, label: m.config_section_general(), advanced: false },
    { id: "logs" as GroupId, label: m.config_section_logs(), advanced: false },
    { id: "search" as GroupId, label: m.config_section_search(), advanced: true },
  ]) || [];

  let activeGroup: GroupId = "library";

  // Anime and books settings are apart (decisions/295): each section of the switcher shows its own
  // groups, and the ones both use (downloads, the torrent client, general, logs) in both.
  const GROUP_SECTIONS: Record<GroupId, Section[]> = {
    library: ["anime"],
    anilist: ["anime"],
    downloads: ["anime", "books"],
    books: ["books"],
    client: ["anime", "books"],
    shoko: ["anime"],
    browser: ["anime"],
    general: ["anime", "books"],
    logs: ["anime", "books"],
    search: ["anime"],
  };
  // In Books, the Books group comes first: it's what the section opens on.
  $: shownGroups = groups
    .filter((g) => GROUP_SECTIONS[g.id].includes($currentSection))
    .sort((a, b) => Number(b.id === "books") - Number(a.id === "books"));
  // A group of the other section (the switcher moved, or nothing asked for one): this section's first.
  $: if (shownGroups.length && !shownGroups.some((g) => g.id === activeGroup)) activeGroup = shownGroups[0].id;
  /** Opens a group, moving to its section first when this one doesn't show it (a save's missing
   * field, a link to another group). */
  function goToGroup(id: GroupId) {
    if (!GROUP_SECTIONS[id].includes($currentSection)) currentSection.set(GROUP_SECTIONS[id][0]);
    activeGroup = id;
  }
  // How far back the Logs group's download goes: "" is everything still on disk.
  let logsExportSince = "";

  const categoryLabel = (c: NyaaCategory) =>
    ({ english: m.nyaa_category_english(), "non-english": m.nyaa_category_non_english(), raw: m.nyaa_category_raw() })[c];

  // Download folders (decisions/154): the first add also lists the library, which stops being a
  // folder of its own once the list has one.
  // Whether the list names an anime folder: until it does, the library is anime's one folder, books
  // folders or not (decisions/228).
  const hasAnimeRows = (roots: DownloadRoot[] | undefined) => (roots ?? []).some((r) => r.kind !== "books");
  function addDownloadRoot() {
    const roots = [...(config.download_roots ?? [])];
    if (!hasAnimeRows(roots) && config.completed_anime_path?.trim()) {
      roots.push({ name: "library", path: config.completed_anime_path.trim() });
      // After any books folders: the library row is the one just pushed, not the list's first.
      libraryRow = roots.length - 1;
    }
    roots.push({ name: "", path: "" });
    config.download_roots = roots;
  }
  /** A books folder (decisions/295): both kinds, in the Manga/ and Light Novels/ subfolders, until set. */
  function addBookRoot() {
    config.download_roots = [...(config.download_roots ?? []), { name: "", path: "", kind: "books" }];
  }
  /** One books folder's kinds: "both" (none listed), "manga" or "light_novel". */
  function setBookKinds(i: number, value: string) {
    const roots = [...(config.download_roots ?? [])];
    const { book_kinds: _drop, ...rest } = roots[i];
    if (value === "manga" || value === "light_novel") {
      roots[i] = { ...rest, book_kinds: [value] };
    } else {
      // Both kinds can't be flat: a manga and a light novel of one name would share a series
      // folder (decisions/295), so the folder goes back to the kind subfolders.
      const { layout: _flat, ...both } = rest;
      roots[i] = both;
    }
    config.download_roots = roots;
  }
  /** One books folder's layout: "" (kind subfolders) or "flat". */
  function setBookLayout(i: number, value: string) {
    const roots = [...(config.download_roots ?? [])];
    const { layout: _drop, ...rest } = roots[i];
    roots[i] = value === "flat" ? { ...rest, layout: "flat" } : rest;
    config.download_roots = roots;
  }
  function removeDownloadRoot(i: number) {
    config.download_roots = (config.download_roots ?? []).filter((_, k) => k !== i);
    // Removing the library's row leaves completed_anime_path as it is (older downloads still live
    // there), so its own field comes back.
    if (i === libraryRow) libraryRow = -1;
    else if (i < libraryRow) libraryRow -= 1;
  }
  /** The next folder of the same group (anime or books) from i in direction by, -1 when none: the fill
   * order counts within a group, and the two groups are listed apart (Library, Books). */
  function nextOfGroup(i: number, by: number): number {
    const roots = config.download_roots ?? [];
    const books = roots[i]?.kind === "books";
    for (let j = i + by; j >= 0 && j < roots.length; j += by) {
      if ((roots[j].kind === "books") === books) return j;
    }
    return -1;
  }
  /** Moves a folder up (-1) or down (+1) in its group's fill order: the first is the highest priority. */
  function moveDownloadRoot(i: number, by: number) {
    const roots = [...(config.download_roots ?? [])];
    const j = nextOfGroup(i, by);
    if (j < 0) return;
    [roots[i], roots[j]] = [roots[j], roots[i]];
    config.download_roots = roots;
    if (libraryRow === i) libraryRow = j;
    else if (libraryRow === j) libraryRow = i;
  }

  // The library is the download folder whose path is completed_anime_path: a placement there records
  // no path of its own, so editing that row's path moves the library (decisions/154). Once the list
  // holds it, a separate Completed Anime Path field would be the same path twice, so the row carries
  // it. The row is found when the config loads or the library mode changes, not on each keystroke,
  // so typing a new path into it keeps it the library.
  let libraryRow = -1;
  function findLibraryRow(): void {
    const lib = (config.completed_anime_path ?? "").trim().replace(/[\\/]+$/, "");
    libraryRow = lib ? (config.download_roots ?? []).findIndex((r) => r.path.trim().replace(/[\\/]+$/, "") === lib) : -1;
  }
  $: if (libraryRow >= 0) {
    const p = config.download_roots?.[libraryRow]?.path;
    if (p !== undefined && p !== config.completed_anime_path) config.completed_anime_path = p;
  }
  $: rootNames = (config.download_roots ?? []).map((r) => r.name.trim());
  // A folder row Save accepts: a name and a folder, the name used by no other folder of either kind.
  $: rootRowOk = (r: DownloadRoot) => !!r.name.trim() && !!r.path.trim() && rootNames.filter((n) => n === r.name.trim()).length === 1;

  /**
   * One field of a known group (decisions/201). Through a function, not bind: a binding to
   * g[key] inside the nested each blocks breaks when the script reassigns config.
   */
  function setKnownGroup<K extends keyof KnownGroup>(i: number, key: K, value: KnownGroup[K]): void {
    const groups = [...(config.known_groups ?? [])];
    groups[i] = { ...groups[i], [key]: value };
    config.known_groups = groups;
  }

  /** The state a Toggle's forwarded change event left its switch in. */
  function isOn(e: Event): boolean {
    return (e.target as HTMLInputElement).checked;
  }

  // The episode limit is one number in config.json, 0 meaning off, drawn as a switch with the
  // amount under it (decisions/158). The switch has its own state, set when the config loads, so
  // typing 0 or clearing the amount leaves the field on screen with its error instead of hiding it.
  // Turning it off keeps the amount here so turning it back on restores it.
  let episodeLimitOn = false;
  let episodeLimitWhenOff = 12;
  function toggleEpisodeLimit(on: boolean): void {
    episodeLimitOn = on;
    if (on) {
      config.max_episodes_per_anime = episodeLimitWhenOff;
    } else {
      if (isNum(config.max_episodes_per_anime) && config.max_episodes_per_anime > 0) {
        episodeLimitWhenOff = config.max_episodes_per_anime;
      }
      config.max_episodes_per_anime = 0;
    }
  }
  // The daemon ignores the limit with keep forever. This repeats Config.LiftsEpisodeLimit on the
  // unsaved form values; the two change together (decisions/137).
  $: episodeLimitLifted = !config.auto_delete_downloads;
  // The same condition dims the Cleanup block, meaning "deletes nothing you download now"; it still
  // applies to the episodes hardlink mode downloaded before it was removed (decisions/137).
  $: cleanupInactive = episodeLimitLifted;

  const ALL_STATUSES = ["CURRENT", "REPEATING", "PLANNING", "PAUSED", "DROPPED", "COMPLETED"];
  const ALL_MEDIA_STATUSES = ["RELEASING", "FINISHED", "CANCELLED", "HIATUS"];

  // The form's starting values, files.DefaultConfig's but for the library path, the known groups and
  // the priorities, which start empty. A field the loaded config lacks takes its value from here
  // (loadConfig).
  const CONFIG_DEFAULTS: Config = {
    anilist_usernames: [],
    mal_usernames: [],
    completed_anime_path: "",
    check_interval: 10,
    recent_shelf_days: 3,
    max_episodes_per_anime: 0,
    max_batch_torrent_size_gb: 100,
    max_episode_torrent_size_gb: 5,
    min_seeders: 3,
    max_search_pages: 5,
    nyaa_request_delay_seconds: 0,
    nyaa_sections: { ...DEFAULT_NYAA_SECTIONS },
    min_free_disk_gb: 10,
    disk_check: true,
    ask_first: true,
    ask_first_above_gb: 50,
    filters_when_not_stated: "smart_and_groups",
    known_groups: [],
    episode_retry_limit: 5,
    max_concurrent_downloads: 3,
    delete_watched_episodes: true,
    watched_episodes_to_keep: 2,
    excluded_lists: [],
    download_custom_lists: [],
    rename_files_for_jellyfin: false,
    auto_delete_downloads: false,
    keep_removed_release_cards: true,
    incomplete_files: "part",
    incomplete_path: "",
    download_roots: [],
    incomplete_min_free_disk_gb: 10,
    episode_numbering: "season",
    disable_seeding: false,
    check_for_updates: true,
    update_channel: "",
    auto_update: false,
    typed_aliases: false,
    keep_found_files: true,
    log_level: "",
    books_enabled: false,
    books_hand_downloads: true,
    book_statuses: ["CURRENT", "PLANNING"],
    book_read_volumes: true,
    book_left_list: "keep",
    book_count_existing: true,
    book_search_queue: true,
    book_search_budget: 0,
    book_sweep_literature: true,
    book_daily_scan: false,
    book_scan_kinds: ["manga", "light_novel"],
    book_scan_formats: [],
    book_scan_min_mb: 0,
    book_scan_max_mb: 0,
    book_scan_official_only: false,
    book_scan_exclude: [],
    book_scan_unmatched: true,
    book_scan_anilist: false,
    book_scan_details: true,
    log_max_size_mb: 20,
    log_max_files: 10,
    log_max_age_days: 90,
    backup_enabled: true,
    backup_interval_hours: 24,
    backup_keep: 10,
    backup_folder: "",
    sweep_hour: 0,
    sweep_catch_up_days: 30,
    sweep_keep_days: 30,
    search_queue_budget: 200,
    search_queue_period: "day",
    search_queue_windows: [],
    search_queue_after_hours: 24,
    airing_pick: "upgrade",
    airing_wait_hours: 6,
    right_away_airing: false,
    download_op_ed: false,
    download_statuses: ["CURRENT", "REPEATING"],
    download_media_statuses: ["RELEASING", "FINISHED"],
    delete_statuses: [],
    notifications: { webhooks: [], batch_window_seconds: 60 },
    priorities: {
      resolutions: [],
      families: [],
      bd: { criteria_order: [], sources: [], fansubs: [], codecs: [], audio: [], languages: [] },
      web: { criteria_order: [], sources: [], fansubs: [], codecs: [], audio: [], languages: [] },
      dvd_tv: { criteria_order: [], sources: [], fansubs: [], codecs: [], audio: [], languages: [] },
      ignore_list: [],
    },
    qbittorrent_url: "http://127.0.0.1:8080",
    qbittorrent_username: "admin",
    qbittorrent_password: "",
    qbittorrent_api_key: "",
    qbittorrent_category: "autoanimedownloader",
    qbittorrent_path_map: [],
    shoko_path_map: [],
    qbittorrent_manage_settings: false,
    qbittorrent_disable_seeding_upload_kib: 16,
    shoko_enabled: false,
    shoko_url: "",
    shoko_api_key: "",
    shoko_refresh_hours: 24,
    shoko_watch: true,
    shoko_full_resync_days: 30,
    shoko_full_packs: true,
    browser_idle_stop_minutes: 15,
    browser_gathered_days: 30,
    browser_access: "random",
    browser_password: "",
    browser_lan: false,
    browser_lan_port: 6901,
    browser_quality: "high",
  };
  let config: Config = structuredClone(CONFIG_DEFAULTS);

  // The Shoko group: the sign-in (the password is sent once and kept nowhere, not even here once
  // sent) and what the last sync read.
  let shokoUser = "";
  let shokoPassword = "";
  let shokoSigningIn = false;
  let shokoStatus: ShokoStatus | null = null;
  /** A Shoko import folder's kind in words: Shoko's own drop types are identifiers. */
  function shokoFolderKind(folder: ShokoImportFolder): string {
    if (folder.drop_source) return m.config_shoko_folder_drop_source();
    if (folder.drop_type === "Destination") return m.config_shoko_folder_drop_destination();
    return m.config_shoko_folder_plain();
  }
  // Read in the Library group too, while Shoko is on: each download folder says there whether it
  // is one of Shoko's import folders.
  $: if ((activeGroup === "shoko" || (activeGroup === "library" && config.shoko_enabled)) && !shokoStatus) loadShokoStatus();

  // Shoko's import folders (decisions/152): read from Shoko, never managed here. A download folder
  // is Shoko's when the server, through shoko_path_map, finds it in one of them; the answer is for
  // the saved folders, so an edited row waits for Save.
  $: shokoOn = !!config.shoko_enabled && !!shokoStatus?.signed_in;
  // Signed in as the server sees it: an address and a saved key (validateShoko in endpoint_config.go).
  $: shokoSignedIn = !!config.shoko_url?.trim() && !!config.shoko_api_key;
  $: shokoRoots = shokoStatus?.download_roots ?? [];
  // The answers are an argument, not read from the closure: the row must redraw when they change.
  function rootInShoko(answers: ShokoDownloadFolder[], root: DownloadRoot): ShokoDownloadFolder | undefined {
    return answers.find((r) => r.name === root.name && r.path === root.path);
  }
  const trimSlash = (p: string) => p.replace(/[\\/]+$/, "");
  // Shoko's folders offered under Download Folders: not one a download folder already is, holds or
  // lies inside (download folders can't nest). With none listed, the library is the one download
  // folder, and it stays one after Shoko's.
  $: rootPaths = [
    ...(config.download_roots ?? []).map((r) => trimSlash(r.path.trim())),
    ...(hasAnimeRows(config.download_roots) ? [] : [trimSlash(config.completed_anime_path?.trim() ?? "")]),
  ].filter(Boolean);
  const inside = (a: string, b: string) => a === b || a.startsWith(b + "/") || a.startsWith(b + "\\");
  $: shokoAddable = shokoOn
    ? (shokoStatus?.import_folders ?? []).filter((f) => {
        const p = trimSlash(f.app_path);
        return !!p && !rootPaths.some((r) => inside(p, r) || inside(r, p));
      })
    : [];
  // With no anime folders listed, the library is anime's one, and the server answers for it too.
  $: libraryShokoShown = shokoOn && !hasAnimeRows(config.download_roots);
  $: libraryInShoko = libraryShokoShown ? rootInShoko(shokoRoots, { name: "library", path: config.completed_anime_path ?? "" }) : undefined;
  function addShokoFolder(folder: ShokoImportFolder) {
    const roots = [...(config.download_roots ?? [])];
    // A list with no anime folder is the library alone for anime: it stays one, after Shoko's.
    const keepLibrary = !hasAnimeRows(roots) && !!config.completed_anime_path?.trim();
    let name = folder.name.trim() || "shoko";
    for (let n = 2; roots.some((r) => r.name === name) || (keepLibrary && name === "library"); n++) name = `${folder.name.trim() || "shoko"} ${n}`;
    roots.push({ name, path: folder.app_path });
    if (keepLibrary) {
      roots.push({ name: "library", path: config.completed_anime_path.trim() });
      libraryRow = roots.length - 1;
    }
    config.download_roots = roots;
  }
  $: anyRootInShoko = shokoRoots.some((r) => r.in_shoko);

  // Download custom lists: an AniList account and one of its custom lists (decisions in the
  // Config.DownloadCustomLists comment). A new row takes the first account.
  function addCustomList() {
    const first = config.anilist_usernames?.[0] ?? "";
    config.download_custom_lists = [...(config.download_custom_lists ?? []), { account: first ? `anilist:${first}` : "", custom_list: "" }];
  }
  function removeCustomList(index: number) {
    config.download_custom_lists = (config.download_custom_lists ?? []).filter((_, k) => k !== index);
  }

  function addShokoPathMapping() {
    config.shoko_path_map = [...(config.shoko_path_map ?? []), { app: "", shoko: "" }];
  }
  function removeShokoPathMapping(index: number) {
    config.shoko_path_map = (config.shoko_path_map ?? []).filter((_, k) => k !== index);
  }

  // The folder picker, shared by every folder field: which field it fills, and where it starts.
  let pickerOpen = false;
  let pickerStart = "";
  let pickerSet: (path: string) => void = () => {};
  let pickerCreate = false;
  /** create: only the library's field offers New folder (FolderPicker's allowCreate). */
  function browse(current: string | undefined, set: (path: string) => void, create = false) {
    pickerStart = current ?? "";
    pickerSet = set;
    pickerCreate = create;
    pickerOpen = true;
  }

  // While the watcher is on and not connected, the status is read again every few seconds: it
  // connects within a second of a save or a sign-in, and a status read once would keep saying it
  // isn't.
  let shokoWatchPoll: ReturnType<typeof setTimeout> | undefined;
  $: {
    clearTimeout(shokoWatchPoll);
    if (activeGroup === "shoko" && config.shoko_enabled && config.shoko_watch && shokoStatus?.signed_in && !shokoStatus.watching) {
      shokoWatchPoll = setTimeout(loadShokoStatus, 3000);
    }
  }
  onDestroy(() => clearTimeout(shokoWatchPoll));

  async function loadShokoStatus() {
    try {
      shokoStatus = await getShokoStatus();
    } catch {
      shokoStatus = null;
    }
  }

  async function signInToShoko() {
    shokoSigningIn = true;
    try {
      const url = withScheme(config.shoko_url);
      config.shoko_url = url;
      await shokoLogin(url, shokoUser, shokoPassword);
      // The key is saved on the server: this copy must say so, or the next Save would send the old
      // (empty) one back and wipe it.
      config.shoko_api_key = SECRET_PLACEHOLDER;
      config.shoko_url = url.replace(/\/+$/, "");
      // Saved on the server already: the baseline takes the two fields too, so the page doesn't read
      // as having unsaved changes for them (decisions/129). Other edits stay unsaved.
      if (baseline) {
        const saved = JSON.parse(baseline);
        saved.shoko_api_key = config.shoko_api_key;
        saved.shoko_url = config.shoko_url;
        baseline = snapshot(saved);
      }
      shokoPassword = "";
      toast.success(m.config_shoko_login_ok());
      await loadShokoStatus();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      shokoSigningIn = false;
    }
  }

  // Clearing the address is signing out (files: the key goes with it on save). Nothing is sent
  // until Save, like every other field here.
  function signOutOfShoko() {
    config.shoko_url = "";
    config.shoko_enabled = false;
    toast.info(m.config_shoko_sign_out_pending());
  }

  async function fullShokoSync() {
    try {
      await shokoSync(true);
      toast.success(m.config_shoko_sync_started());
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  }

  // The connection test of the "Torrent client" group: the result of the last run, or its error.
  let qbitTesting = false;
  let qbitTestResult: TorrentClientTestResult | null = null;
  let qbitTestError = "";

  async function runQBitTest() {
    qbitTesting = true;
    qbitTestResult = null;
    qbitTestError = "";
    try {
      qbitTestResult = await testTorrentClient(config);
    } catch (err) {
      qbitTestError = err instanceof Error ? err.message : String(err);
    } finally {
      qbitTesting = false;
    }
  }

  function addPathMapping() {
    config.qbittorrent_path_map = [...(config.qbittorrent_path_map ?? []), { app: "", qbittorrent: "" }];
  }

  function removePathMapping(index: number) {
    config.qbittorrent_path_map = (config.qbittorrent_path_map ?? []).filter((_, i) => i !== index);
  }

  // A status can't be in "download" and "delete" at the same time — turning one on always turns the
  // other off. Pre-existing rule, kept verbatim.
  function toggleDownloadStatus(status: string) {
    const active = (config.download_statuses ?? []).includes(status);
    if (active) {
      config.download_statuses = (config.download_statuses ?? []).filter(s => s !== status);
    } else {
      config.download_statuses = [...(config.download_statuses ?? []), status];
      config.delete_statuses = (config.delete_statuses ?? []).filter(s => s !== status);
    }
  }

  /** Turns a value on or off in one of the books' list fields (book_statuses, book_scan_kinds). */
  function toggleBookList(key: "book_statuses" | "book_scan_kinds", value: string) {
    const list = config[key] ?? [];
    config[key] = list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
  }
  /** A comma-separated text field's words, trimmed, empty ones dropped. */
  const splitWords = (text: string) => text.split(",").map((w) => w.trim()).filter(Boolean);
  /** A book pack ceiling: an empty or zero field takes the default (the key leaves the map). */
  function setPackCeiling(kind: "manga" | "light_novel", text: string) {
    const gb = Number(text);
    const next = { ...(config.book_max_pack_gb ?? {}) };
    if (!text.trim() || !(gb > 0)) delete next[kind];
    else next[kind] = gb;
    config.book_max_pack_gb = next;
  }

  function toggleDownloadMediaStatus(status: string) {
    const active = (config.download_media_statuses ?? []).includes(status);
    if (active) {
      config.download_media_statuses = (config.download_media_statuses ?? []).filter(s => s !== status);
    } else {
      config.download_media_statuses = [...(config.download_media_statuses ?? []), status];
    }
  }

  function toggleDeleteStatus(status: string) {
    const active = (config.delete_statuses ?? []).includes(status);
    if (active) {
      config.delete_statuses = (config.delete_statuses ?? []).filter(s => s !== status);
    } else {
      config.delete_statuses = [...(config.delete_statuses ?? []), status];
      config.download_statuses = (config.download_statuses ?? []).filter(s => s !== status);
    }
  }

  function statusPillClass(active: boolean, variant: "accent" | "danger"): string {
    if (!active) return "border-default bg-control text-subtle hover:text-body";
    return variant === "danger"
      ? "border-danger-tint/28 bg-danger-tint/12 text-danger"
      : "border-accent-tint/28 bg-accent-tint/12 text-accent";
  }

  let loading = true;
  /** The load failed: the form must NOT render. Its starting values are not the user's config, and
   * saving them would overwrite it. */
  let loadFailed = false;
  let saving = false;
  let showMissingConfigBanner = false;
  // Snapshot of what was loaded (or last saved); "" = nothing loaded, never dirty. Taken AFTER the
  // load's normalization below, or the legacy anilist_username fill-in would read as an edit.
  let baseline = "";

  // The download folders as the save sends them. An empty Keep Free is "use Min Free Disk Space":
  // absent, never "" (the daemon reads a number); a cleared field must not read as an edit either.
  function savedRoots(roots: DownloadRoot[] | undefined): DownloadRoot[] {
    return (roots ?? []).map(({ min_free_gb, ...root }) => ({
      ...root,
      ...(typeof min_free_gb === "number" && Number.isFinite(min_free_gb) ? { min_free_gb } : {}),
    }));
  }
  const configSnapshot = (c: Config) => snapshot({ ...c, download_roots: savedRoots(c.download_roots) });

  $: unsaved = baseline !== "" && configSnapshot(config) !== baseline;
  $: setUnsaved("config", unsaved, saveConfig);
  onDestroy(() => setUnsaved("config", false));

  // The update dialog saved the channel or auto-update on the server (PUT /config/updates): a field
  // not edited here takes the saved value, baseline included, so it neither reads as an edit nor is
  // put back by the next Save (decisions/129). One edited here stays the user's.
  const stopFollowingUpdateSettings = savedUpdateSettings.subscribe((saved) => {
    if (!saved || !baseline) return;
    const base = JSON.parse(baseline);
    if ((config.update_channel ?? "") === (base.update_channel ?? "")) {
      config.update_channel = saved.update_channel;
      base.update_channel = saved.update_channel;
    }
    if ((config.auto_update ?? false) === (base.auto_update ?? false)) {
      config.auto_update = saved.auto_update;
      base.auto_update = saved.auto_update;
    }
    baseline = snapshot(base);
  });
  onDestroy(stopFollowingUpdateSettings);

  /**
   * The app is a hash SPA, so the query can be in `?a=b#/config` (rare) or after the `?` INSIDE the
   * hash (`#/config?a=b`, the normal path). The params are resolved ONCE and every parameter comes
   * from there: with one `return` per branch, each new parameter would have to be read in both
   * places, and the two could diverge.
   */
  function resolveParams(): URLSearchParams | null {
    if (typeof window === "undefined") return null;
    if (window.location.search) return new URLSearchParams(window.location.search);
    const hashParts = window.location.hash.split("?");
    return hashParts.length > 1 ? new URLSearchParams(hashParts[1]) : null;
  }

  // The card also disappears when the user marks the three steps by hand, so bringing it back means
  // clearing both things — only resetting the dismissal would leave the button with no visible
  // effect.
  $: onboardingHidden =
    $onboardingDismissed || ONBOARDING_STEP_IDS.every((id) => $onboardingDone.includes(id));

  function restoreOnboarding() {
    onboardingDismissed.set(false);
    onboardingDone.reset();
  }

  function checkQueryParams() {
    const params = resolveParams();
    if (!params) return;

    showMissingConfigBanner = params.has("missingConfig");

    // Validation uses the `groups` array the screen already builds — a second list of ids would
    // drift from it. An unknown value is ignored and `activeGroup` stays on the default "library":
    // without the guard, an old or mistyped link would leave the screen on a group that renders
    // nothing.
    //
    // No conflict with validation: `firstValidationError()` only touches `activeGroup` on the Save
    // click, and this runs in `onMount`.
    const group = params.get("group");
    if (group && groups.some((g) => g.id === group)) goToGroup(group as GroupId);
  }

  async function loadConfig() {
    try {
      loading = true;
      loadFailed = false;
      const data = await getConfig();
      config = { ...data, anilist_usernames: data.anilist_usernames ?? [], mal_usernames: data.mal_usernames ?? [] };
      if (config.anilist_username && (config.anilist_usernames ?? []).length === 0) {
        config.anilist_usernames = [config.anilist_username];
      }
      if (!config.notifications) config.notifications = structuredClone(CONFIG_DEFAULTS.notifications);
      if (!Array.isArray(config.qbittorrent_path_map)) config.qbittorrent_path_map = [];
      if (!Array.isArray(config.shoko_path_map)) config.shoko_path_map = [];
      if (!Array.isArray(config.download_custom_lists)) config.download_custom_lists = [];
      if (!Array.isArray(config.notifications.webhooks)) config.notifications.webhooks = [];
      // A field the config lacks would be filled in by its input once its group opens (a Toggle
      // with false, an Input with "", a select with its first option), an edit nobody made
      // (decisions/129). Filled here with the default, before the snapshot, it isn't one. GET
      // /config carries every field: this is for a config that doesn't, such as a test's.
      const filled = config as unknown as Record<string, unknown>;
      for (const [key, value] of Object.entries(CONFIG_DEFAULTS)) {
        if (filled[key] === undefined) filled[key] = structuredClone(value);
      }
      findLibraryRow();
      // Before the snapshot: the row may carry the path with a trailing slash the field didn't have,
      // and copying it later would read as an edit nobody made (decisions/129).
      if (libraryRow >= 0) config.completed_anime_path = config.download_roots?.[libraryRow]?.path ?? config.completed_anime_path;
      episodeLimitOn = isNum(config.max_episodes_per_anime) && config.max_episodes_per_anime > 0;
      baseline = configSnapshot(config);
    } catch (err) {
      loadFailed = true;
      toast.error(err instanceof Error ? err.message : m.config_error_load());
    } finally {
      loading = false;
    }
  }

  // A cleared number field binds to null, and `null >= 0` is true in JS, so a bare `>= 0` let it
  // through and the server read the null as 0, which turns most of these limits off.
  const isNum = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v);
  // A field the config doesn't carry (undefined) passes; one bound to an input on screen and
  // cleared is null, and does not.
  const optNum = (v: unknown, ok: (n: number) => boolean): boolean => v === undefined || (isNum(v) && ok(v));
  const blankOr = (v: unknown, ok: (n: number) => boolean): boolean => v === null || v === "" || optNum(v, ok);

  /**
   * The same six validations as before, in the same order — only now each one knows which group the
   * field it rejects lives in. That's a requirement of the new layout, not a new rule: with one
   * group visible at a time, a toast saying "folder is required" while the user looks at
   * "Automation" couldn't be acted on. The failing validation brings its group to the screen.
   *
   * They became a LIST (it used to be a chain of `if`) because the screen now uses them for two
   * things: the Save toast, as always, and the "needs filling" mark in the side index. Rewriting
   * the conditions in the second place would make the mark lie the first time a rule changed — the
   * index has to say exactly what blocks Save, nothing more.
   *
   * `message` holds the REFERENCE to the paraglide function, not the text: that way the message is
   * resolved in the language active at click time, as it was when each `if` called it.
   */
  $: requiredChecks = [
    // A list account (AniList or MyAnimeList) is NOT required: with standalone animes (#/add) the
    // app works entirely without any list, and the backend stopped validating it. A requirement
    // only in the frontend would be a rule the server doesn't know.
    {
      group: "library" as GroupId,
      ok: !!config.completed_anime_path?.trim(),
      message: m.config_val_completed_path,
    },
    {
      group: "library" as GroupId,
      // As on the server; the server also checks the folders exist. Anime folders here, books
      // folders below: each is checked in the group that lists it (decisions/295).
      ok: (config.download_roots ?? []).filter((r) => r.kind !== "books").every(rootRowOk),
      message: m.config_val_download_roots,
    },
    {
      group: "books" as GroupId,
      ok: (config.download_roots ?? []).filter((r) => r.kind === "books").every(rootRowOk),
      message: m.config_val_book_roots,
    },
    {
      group: "downloads" as GroupId,
      ok: isNum(config.check_interval) && config.check_interval > 0,
      message: m.config_val_interval,
    },
    {
      group: "general" as GroupId,
      ok: optNum(config.recent_shelf_days, (n) => n >= 0 && n <= 30),
      message: m.config_val_recent_shelf_days,
    },
    {
      group: "downloads" as GroupId,
      // Off saves 0; on needs an amount of at least 1. Ignored while the limit is lifted.
      ok: episodeLimitLifted || !episodeLimitOn || (isNum(config.max_episodes_per_anime) && config.max_episodes_per_anime >= 1),
      message: m.config_val_max_episodes,
    },
    {
      group: "search" as GroupId,
      // 0 would try no magnet at all, so no episode would ever download one by one.
      ok: isNum(config.episode_retry_limit) && config.episode_retry_limit >= 1,
      message: m.config_val_retry,
    },
    {
      group: "downloads" as GroupId,
      ok: isNum(config.max_concurrent_downloads) && config.max_concurrent_downloads >= 0,
      message: m.config_val_max_concurrent,
    },
    {
      group: "library" as GroupId,
      ok: !config.delete_watched_episodes || optNum(config.watched_episodes_to_keep, (n) => n >= 0),
      message: m.config_val_watched_keep,
    },
    {
      group: "search" as GroupId,
      ok:
        isNum(config.max_batch_torrent_size_gb) && config.max_batch_torrent_size_gb >= 0 &&
        isNum(config.max_episode_torrent_size_gb) && config.max_episode_torrent_size_gb >= 0,
      message: m.config_val_torrent_size,
    },
    {
      group: "search" as GroupId,
      // A blank field (null, or absent in an older config) saves the default: the daemon reads 0
      // as the default for these (decisions/191).
      ok:
        blankOr(config.sweep_hour, (n) => n >= 0 && n <= 23) &&
        blankOr(config.sweep_catch_up_days, (n) => n >= 1 && n <= 60) &&
        blankOr(config.sweep_keep_days, (n) => n >= 1 && n <= 365) &&
        blankOr(config.search_queue_budget, (n) => n >= 1) &&
        blankOr(config.search_queue_after_hours, (n) => n >= 1) &&
        blankOr(config.airing_wait_hours, (n) => n >= 1 && n <= 168) &&
        (config.search_queue_windows ?? []).every((w) => /^\d\d:\d\d$/.test(w.from) && /^\d\d:\d\d$/.test(w.to) && w.from !== w.to),
      message: m.config_val_procurement,
    },
    {
      group: "search" as GroupId,
      ok: isNum(config.min_seeders) && config.min_seeders >= 0,
      message: m.config_val_min_seeders,
    },
    {
      group: "search" as GroupId,
      ok: isNum(config.max_search_pages) && config.max_search_pages >= 0,
      message: m.config_val_max_search_pages,
    },
    {
      group: "search" as GroupId,
      ok: isNum(config.nyaa_request_delay_seconds) && config.nyaa_request_delay_seconds >= 0,
      message: m.config_val_nyaa_request_delay,
    },
    {
      group: "logs" as GroupId,
      ok: [config.log_max_size_mb, config.log_max_files, config.log_max_age_days].every((v) => v === undefined || (isNum(v) && v >= 0)),
      message: m.config_val_log_rotation,
    },
    {
      group: "library" as GroupId,
      ok: isNum(config.min_free_disk_gb) && config.min_free_disk_gb >= 0,
      message: m.config_val_min_free_disk,
    },
    {
      group: "search" as GroupId,
      ok: (config.known_groups ?? []).every((g) => !!g.group?.trim()),
      message: m.config_val_known_group,
    },
    {
      group: "search" as GroupId,
      ok: config.ask_first !== true || optNum(config.ask_first_above_gb, (n) => n >= 0),
      message: m.config_val_ask_first_above,
    },
    {
      group: "library" as GroupId,
      ok: optNum(config.incomplete_min_free_disk_gb, (n) => n >= 0),
      message: m.config_val_incomplete_min_free_disk,
    },
    // A download custom list needs one of the AniList accounts above and a list name; the server
    // refuses a bare name.
    {
      group: "anilist" as GroupId,
      ok: (config.download_custom_lists ?? []).every((s) => !!s.custom_list?.trim() && (config.anilist_usernames ?? []).some((u) => s.account === `anilist:${u}`)),
      message: m.config_val_custom_list,
    },
    // The server refuses Use Shoko without a sign-in; say it here, in the switch's words, first.
    {
      group: "shoko" as GroupId,
      ok: !config.shoko_enabled || shokoSignedIn,
      message: m.config_val_shoko_sign_in,
    },
    {
      group: "shoko" as GroupId,
      ok: !config.shoko_enabled || (isNum(config.shoko_refresh_hours) && config.shoko_refresh_hours >= 1),
      message: m.config_val_shoko_refresh,
    },
    {
      group: "shoko" as GroupId,
      ok: optNum(config.shoko_full_resync_days, (n) => n >= 0),
      message: m.config_val_shoko_full_resync,
    },
    // A download folder that is one of Shoko's (decisions/152), as saved: Shoko never sees a
    // half-written file. The server checks the folders being saved.
    {
      // Library: the fields they name (Hide Unfinished Files, the incomplete folder) live there.
      group: "library" as GroupId,
      ok: !config.shoko_enabled || !anyRootInShoko || config.incomplete_files !== "in_place",
      message: m.config_val_shoko_folder_in_place,
    },
    {
      group: "library" as GroupId,
      // qBittorrent moves a staged torrent in under its final names (decisions/145).
      ok: !config.shoko_enabled || !anyRootInShoko || !config.incomplete_path?.trim(),
      message: m.config_val_shoko_folder_qbit_staging,
    },
    {
      group: "downloads" as GroupId,
      // Only while disable seeding is on, the one time the field shows; missing reads as 0, as on the server.
      ok: !config.disable_seeding || (config.qbittorrent_disable_seeding_upload_kib ?? 0) >= 1,
      message: m.config_val_qbittorrent_disable_seeding_upload,
    },
  ];

  /** Groups with something pending — feeds the dot in the side index. */
  $: pendingGroups = new Set(requiredChecks.filter((c) => !c.ok).map((c) => c.group));

  function firstValidationError(): { message: string; group: GroupId } | null {
    const failed = requiredChecks.find((c) => !c.ok);
    return failed ? { message: failed.message(), group: failed.group } : null;
  }

  async function saveConfig() {
    try {
      saving = true;

      const invalid = firstValidationError();
      if (invalid) {
        goToGroup(invalid.group);
        throw new Error(invalid.message);
      }

      config.download_roots = savedRoots(config.download_roots);
      await updateConfig(config);
      baseline = configSnapshot(config);
      // Which download folders are Shoko's follows the saved folders and path map.
      if (shokoStatus) void loadShokoStatus();
      // Saved and valid: the "missing configurations" banner from the first run has done its job.
      showMissingConfigBanner = false;
      toast.success(m.config_saved());
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.config_error_save());
    } finally {
      saving = false;
    }
  }

  onMount(() => {
    checkQueryParams();
    loadConfig();
  });
</script>

<div class="space-y-4.5">
  <!-- The actions sit in the pinned header, so Save and Run check stay in reach on a long group.
       `solid` only on Save: it's the screen's only solid accent (§4.1). -->
  <PageHeader title={(T && T.title) || ""} subtitle={($locale && ($currentSection === "books" ? m.config_subtitle_books() : m.config_subtitle_anime())) || ""}>
    {#if !loading && !loadFailed}
      {#if unsaved}
        <p class="text-caption text-subtle" data-testid="run-check-save-first">{$locale && m.config_run_check_save_first()}</p>
      {/if}
      <!-- A check reads the saved settings: with edits pending it would run on the old ones, and the
           leave guard would then ask to discard them. -->
      <Button
        variant="ghost"
        disabled={saving || unsaved}
        on:click={async () => {
          try {
            await triggerCheck();
            window.location.hash = "#/status";
          } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
          }
        }}
      >
        {T && T.btnRunCheck}
      </Button>
      <Button type="submit" form="config-form" variant="solid" disabled={saving}>
        {saving ? (T && T.btnSaving) : (T && T.btnSave)}
      </Button>
    {/if}
  </PageHeader>

  {#if showMissingConfigBanner}
    <div
      role="alert"
      class="flex items-center gap-2 rounded-field border border-warn-tint/28 bg-warn-tint/12 px-3.5 py-2.5 text-copy text-warn"
    >
      {T && T.missingBanner}
    </div>
  {/if}

  {#if loading}
    <Loading message={T && T.loading || ""} />
  {:else if loadFailed}
    <div class="flex flex-wrap items-center gap-3 rounded-card border border-default bg-card p-4.5" role="alert">
      <p class="text-copy text-body">{m.config_error_load()}</p>
      <Button variant="ghost" on:click={loadConfig}>{m.config_btn_retry_load()}</Button>
    </div>
  {:else}
    <form id="config-form" on:submit|preventDefault={saveConfig} class="space-y-4">
      <!-- Asterisk legend. Without it the `*` is an implicit convention; with one group at a time,
           it's worth saying in text what the mark means. -->
      <p class="text-caption text-subtle">
        <span class="text-danger" aria-hidden="true">*</span>
        {T && T.requiredLegend}
      </p>

      <div class="grid gap-3.5 md:grid-cols-[196px_1fr] md:items-start">
        <!-- Index: a 196px column on desktop; on mobile the items WRAP, they don't scroll. Same
             decision (and same reason) as the filter pills of `DownloadsToolbar.svelte`: at 390px
             the strip had 358px of space for 644px of content, so half the options — including
             "Torrent search" and the two exit links — only showed up after dragging. `shrink-0`
             keeps the label whole instead of squeezing it.

             The dividers are `w-full`, so the wrap happens AT THEM: the three rows that come out of
             it are the screen's architecture — everyday groups, the advanced group, and what leaves
             the screen. On desktop the column says this implicitly; here it's explicit.

             The pending dot goes HERE because only one group is on screen at a time: the asterisk
             on the field covers the open group, and this dot is what tells the user something is
             still missing in the other three. The sr-only text goes into the button's accessible
             name ("Lists, required configuration missing"); the dot itself is decorative. -->
        <nav
          aria-label={(T && T.navLabel) || ""}
          class="flex flex-wrap gap-1 md:flex-col"
        >
          {#each shownGroups as group (group.id)}
            {#if group.advanced}
              <!-- `w-full`: besides separating, it's what pushes "Torrent search" to the next row
                   on mobile. One axis at both widths. -->
              <div class="my-1 w-full border-t border-divider md:my-1.5" aria-hidden="true"></div>
            {/if}
            <button
              type="button"
              aria-current={activeGroup === group.id ? "true" : undefined}
              on:click={() => (activeGroup = group.id)}
              class="flex shrink-0 items-center gap-1.5 rounded-field px-3 py-2 text-left text-copy transition-colors md:w-full {activeGroup ===
              group.id
                ? 'bg-accent-tint/16 font-bold text-nav-active'
                : 'font-semibold text-subtle hover:text-body'}"
            >
              {group.label}
              {#if pendingGroups.has(group.id)}
                <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-warn" aria-hidden="true"></span>
                <span class="sr-only">{T && T.groupMissing}</span>
              {/if}
            </button>
          {/each}

          <!-- Divider: what comes below LEAVES the screen instead of switching the visible group. -->
          <div class="my-1 w-full border-t border-divider md:my-1.5" aria-hidden="true"></div>

          {#if $currentSection === "anime"}
          <a
            href="#/priorities"
            class="flex shrink-0 items-center gap-1.5 rounded-field px-3 py-2 text-left text-copy font-semibold text-subtle transition-colors hover:text-body md:w-full"
          >
            {T && T.linkPriorities}
            <ArrowUpRight size={14} strokeWidth={2.5} class="shrink-0 opacity-70" aria-hidden="true" />
          </a>
          {/if}
          <a
            href="#/notifications"
            class="flex shrink-0 items-center gap-1.5 rounded-field px-3 py-2 text-left text-copy font-semibold text-subtle transition-colors hover:text-body md:w-full"
          >
            {T && T.linkNotifications}
            <ArrowUpRight size={14} strokeWidth={2.5} class="shrink-0 opacity-70" aria-hidden="true" />
          </a>
        </nav>

        <!-- `divide-y` draws the 1px dividers BETWEEN the fields, with no leftover border on the
             first or the last row of the card. -->
        <div class="divide-y divide-divider rounded-card border border-default bg-card">
          {#if activeGroup === "anilist"}
            <div class="p-4.5">
              <ChipsInput
                id="anilist_usernames"
                bind:values={config.anilist_usernames}
                label={(T && T.labelUsername) || ""}
                hint={(T && T.hintAnilistUsernames) || ""}
                placeholder={(T && T.chipsPlaceholder) || ""}
                removeLabel={(item) => m.config_chips_remove({ item })}
              />
            </div>

            <div class="p-4.5">
              <ChipsInput
                id="mal_usernames"
                bind:values={config.mal_usernames}
                label={(T && T.labelMalUsernames) || ""}
                hint={(T && T.hintMalUsernames) || ""}
                placeholder={(T && T.chipsPlaceholder) || ""}
                removeLabel={(item) => m.config_chips_remove({ item })}
              />
            </div>

            <div class="p-4.5">
              <ChipsInput
                id="excluded_lists"
                bind:values={config.excluded_lists}
                label={(T && T.labelExcludedList) || ""}
                hint={(T && T.hintExcludedList) || ""}
                placeholder={(T && T.chipsPlaceholder) || ""}
                removeLabel={(item) => m.config_chips_remove({ item })}
              />
            </div>

            <div class="space-y-3 p-4.5" data-testid="download-custom-lists">
              <div class="space-y-1">
                <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_download_custom_lists()}</p>
                <p class="text-caption text-subtle">{$locale && m.config_hint_download_custom_lists()}</p>
              </div>
              {#each config.download_custom_lists ?? [] as source, k (k)}
                <div class="flex flex-col gap-2 md:flex-row md:items-end">
                  <div class="flex-1 space-y-1.5">
                    <label for={`custom_list_account_${k}`} class="text-label text-subtle">{$locale && m.config_custom_list_account()}</label>
                    <select id={`custom_list_account_${k}`} class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body" bind:value={source.account}>
                      {#each config.anilist_usernames ?? [] as user (user)}
                        <option value={`anilist:${user}`}>{user}</option>
                      {/each}
                    </select>
                  </div>
                  <div class="flex-1">
                    <Input id={`custom_list_name_${k}`} label={$locale && m.config_custom_list_name()} bind:value={source.custom_list} placeholder="To download" />
                  </div>
                  <Button variant="ghost" ariaLabel={$locale && m.config_custom_list_remove()} on:click={() => removeCustomList(k)}>✕</Button>
                </div>
              {/each}
              {#if (config.anilist_usernames ?? []).length > 0}
                <Button variant="ghost" on:click={addCustomList}>{$locale && m.config_custom_list_add()}</Button>
              {:else}
                <p class="text-caption text-subtle">{$locale && m.config_custom_list_needs_account()}</p>
              {/if}
            </div>

            <fieldset class="p-4.5">
              <legend class="float-left w-full text-[14.5px] font-bold text-heading">{T && T.labelDownloadStatuses}</legend>
              <p class="text-caption text-subtle">{T && T.hintDownloadStatuses}</p>
              <div class="mt-2.5 flex flex-wrap gap-2">
                {#each ALL_STATUSES as status}
                  {@const active = (config.download_statuses ?? []).includes(status)}
                  <button
                    type="button"
                    aria-pressed={active}
                    on:click={() => toggleDownloadStatus(status)}
                    title={status}
                    class="inline-flex items-center gap-1 rounded-pill border px-3 py-1.5 text-caption font-semibold transition-colors {statusPillClass(
                      active,
                      'accent'
                    )}"
                  >
                    {#if active}<Check size={13} strokeWidth={3} />{/if}
                    {T ? T.statusLabels[status] : status}
                  </button>
                {/each}
              </div>
            </fieldset>

            <fieldset class="p-4.5">
              <legend class="float-left w-full text-[14.5px] font-bold text-heading">{T && T.labelDownloadMediaStatuses}</legend>
              <p class="text-caption text-subtle">{T && T.hintDownloadMediaStatuses}</p>
              <div class="mt-2.5 flex flex-wrap gap-2">
                {#each ALL_MEDIA_STATUSES as status}
                  {@const active = (config.download_media_statuses ?? []).includes(status)}
                  <button
                    type="button"
                    aria-pressed={active}
                    on:click={() => toggleDownloadMediaStatus(status)}
                    title={status}
                    class="inline-flex items-center gap-1 rounded-pill border px-3 py-1.5 text-caption font-semibold transition-colors {statusPillClass(
                      active,
                      'accent'
                    )}"
                  >
                    {#if active}<Check size={13} strokeWidth={3} />{/if}
                    {T ? T.statusLabels[status] : status}
                  </button>
                {/each}
              </div>
            </fieldset>

          {/if}

          {#if activeGroup === "library"}
            {#if libraryRow >= 0}
            <div class="space-y-2 p-4.5" data-testid="library-is-folder">
              <p class="text-copy font-semibold text-heading">{T && T.labelCompletedPath}</p>
              <p class="text-caption text-subtle">
                {$locale && m.config_library_is_folder({ name: config.download_roots?.[libraryRow]?.name ?? "", path: config.download_roots?.[libraryRow]?.path ?? "" })}
              </p>
            </div>
            {:else}
            <div class="p-4.5">
              <Input
                id="completed_anime_path"
                label={T && T.labelCompletedPath || ""}
                subtitle={(T && (hasAnimeRows(config.download_roots) ? m.config_hint_completed_path_unlisted() : T.hintCompletedPathDirect)) || ""}
                type="text"
                bind:value={config.completed_anime_path}
                placeholder="/path/to/completed"
                required={true}
              />
              <div class="mt-2">
                <Button variant="ghost" on:click={() => browse(config.completed_anime_path, (p) => (config.completed_anime_path = p), true)}>
                  {$locale && m.folder_picker_browse()}
                </Button>
              </div>
              {#if libraryShokoShown}
                <p class="mt-2 text-caption {libraryInShoko?.in_shoko ? 'text-accent' : 'text-subtle'}" data-testid="library-shoko">
                  {$locale && (libraryInShoko ? (libraryInShoko.in_shoko ? m.config_root_in_shoko({ folder: libraryInShoko.folder_name ?? "" }) : m.config_root_not_in_shoko()) : m.config_root_shoko_after_save())}
                </p>
              {/if}
            </div>
            {/if}

            <!-- The hint always shows: it's precisely what helps decide whether to turn the switch
                 on, so hiding it behind the on state hides the useful information. `Toggle` has no
                 hint prop, hence the sibling <p>. -->
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="rename_files_for_jellyfin"
                describedBy="rename_files_for_jellyfin-hint"
                bind:checked={config.rename_files_for_jellyfin}
                label={(T && T.labelRenameJellyfin) || ""}
                inline={true}
              />
              <p id="rename_files_for_jellyfin-hint" class="text-caption text-subtle">{$locale && m.config_hint_rename_jellyfin_direct()}</p>
            </div>
            <!-- Only with renaming on, the one case it changes a name (config.md). -->
            {#if config.rename_files_for_jellyfin}
              <div class="space-y-1.5 p-4.5">
                <Toggle
                  id="episode_numbering"
                  describedBy="episode_numbering-hint"
                  checked={config.episode_numbering !== "entry"}
                  on:change={(e) => (config.episode_numbering = isOn(e) ? "season" : "entry")}
                  label={(T && T.labelSeasonNumbering) || ""}
                  inline={true}
                />
                <p id="episode_numbering-hint" class="text-caption text-subtle">{T && T.hintSeasonNumbering}</p>
              </div>
            {/if}

            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="auto_delete_downloads"
                describedBy="auto_delete_downloads-hint"
                bind:checked={config.auto_delete_downloads}
                label={(T && T.labelAutoDeleteDownloads) || ""}
                inline={true}
              />
              <p id="auto_delete_downloads-hint" class="text-caption text-subtle">{T && T.hintAutoDeleteDownloads}</p>
            </div>

            <!-- Files adopted from disk (Found files, decisions/215): kept out of every delete while on. -->
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="keep_found_files"
                describedBy="keep_found_files-hint"
                bind:checked={config.keep_found_files}
                label={($locale && m.config_label_keep_found_files()) || ""}
                inline={true}
              />
              <p id="keep_found_files-hint" class="text-caption text-subtle">{$locale && m.config_hint_keep_found_files()}</p>
            </div>

            <!-- Cleanup: deleting watched episodes and by list status, together under the switch that governs direct-mode
                 downloads (UI review of 2026-11-25). Dimmed, not disabled, while downloads are kept
                 forever: they still apply to the episodes hardlink mode downloaded before it went. -->
            {#if cleanupInactive}
              <p class="p-4.5 text-caption text-subtle" data-testid="cleanup-inactive">{$locale && m.config_hint_cleanup_inactive()}</p>
            {/if}
            <div class="divide-y divide-divider" class:opacity-60={cleanupInactive}>
              <!-- No divider between the switch and the amount: the absence of the divider is what
                   says the second field depends on the first. -->
              <div class="space-y-3 p-4.5">
                <Toggle
                  id="delete_watched_episodes"
                  describedBy="delete_watched_episodes-hint"
                  bind:checked={config.delete_watched_episodes}
                  label={(T && T.labelDeleteWatched) || ""}
                  inline={true}
                />
                <p id="delete_watched_episodes-hint" class="text-caption text-subtle">{$locale && m.config_hint_delete_watched()}</p>
                {#if config.delete_watched_episodes}
                  <Input
                    id="watched_episodes_to_keep"
                    label={T && T.labelWatchedKeep || ""}
                    subtitle={T && T.hintWatchedKeep || ""}
                    type="number"
                    bind:value={config.watched_episodes_to_keep}
                    min="0"
                    inline={true}
                  />
                {/if}
              </div>
              <fieldset class="p-4.5">
                <legend class="float-left w-full text-[14.5px] font-bold text-heading">{T && T.labelDeleteStatuses}</legend>
                <p class="text-caption text-subtle">{T && T.hintDeleteStatuses}</p>
                <div class="mt-2.5 flex flex-wrap gap-2">
                  {#each ALL_STATUSES as status}
                    {@const active = (config.delete_statuses ?? []).includes(status)}
                    <button
                      type="button"
                      aria-pressed={active}
                      on:click={() => toggleDeleteStatus(status)}
                      title={status}
                      class="inline-flex items-center gap-1 rounded-pill border px-3 py-1.5 text-caption font-semibold transition-colors {statusPillClass(
                        active,
                        'danger'
                      )}"
                    >
                      {#if active}<Check size={13} strokeWidth={3} />{/if}
                      {T ? T.statusLabels[status] : status}
                    </button>
                  {/each}
                </div>
              </fieldset>
            </div>

            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="incomplete_files"
                describedBy="incomplete_files-hint"
                checked={config.incomplete_files !== "in_place"}
                on:change={(e) => (config.incomplete_files = isOn(e) ? "part" : "in_place")}
                label={(T && T.labelPartFiles) || ""}
                inline={true}
              />
              <p id="incomplete_files-hint" class="text-caption text-subtle">{T && T.hintPartFiles}</p>
              {#if config.incomplete_path?.trim()}
                <p class="text-caption text-warn" data-testid="part-files-staged">{$locale && m.config_hint_part_files_staged()}</p>
              {/if}
            </div>

            <!-- Staging (decisions/141): downloads on a fast drive, moved into the library
                 when finished. The daemon validates the folder on save (it must exist; the app
                 never creates it). -->
            <div class="p-4.5">
                <Input
                  id="incomplete_path"
                  label={(T && T.labelIncompletePath) || ""}
                  subtitle={(T && T.hintIncompletePath) || ""}
                  type="text"
                  bind:value={config.incomplete_path}
                  placeholder="/mnt/nvme/aad-incomplete"
                />
                <div class="mt-2">
                  <Button variant="ghost" on:click={() => browse(config.incomplete_path, (p) => (config.incomplete_path = p))}>
                    {$locale && m.folder_picker_browse()}
                  </Button>
                </div>
              </div>
              {#if config.incomplete_path}
                <div class="p-4.5">
                  <Input
                    id="incomplete_min_free_disk_gb"
                    label={(T && T.labelIncompleteMinFree) || ""}
                    subtitle={(T && T.hintIncompleteMinFree) || ""}
                    type="number"
                    bind:value={config.incomplete_min_free_disk_gb}
                    min="0"
                    inline={true}
                    suffix="GiB"
                  />
                </div>
              {/if}

              <!-- Several download folders, filled in order (decisions/154). The library is a root
                   only while the list is empty, so the first add lists it too. -->
              <div class="space-y-2.5 p-4.5" data-testid="download-roots">
                <p class="text-copy font-semibold text-heading">{$locale && m.config_label_download_roots()}</p>
                <p class="text-caption text-subtle">{$locale && m.config_hint_download_roots()}</p>
                {#each config.download_roots ?? [] as root, i}
                  {#if root.kind !== "books"}
                  <div class="flex flex-col gap-2 sm:flex-row sm:items-end" data-testid="download-root">
                    <div class="sm:w-40">
                      <Input id={`download_root_name_${i}`} label={$locale && m.config_label_root_name()} bind:value={config.download_roots[i].name} />
                      {#if i === libraryRow}
                        <p class="mt-1 text-caption text-accent" data-testid="download-root-library">{$locale && m.config_root_library()}</p>
                      {/if}
                    </div>
                    <div class="min-w-0 flex-1">
                      <Input id={`download_root_path_${i}`} label={$locale && m.config_label_root_path()} bind:value={config.download_roots[i].path} placeholder="/mnt/disk2/anime" />
                      <div class="mt-2">
                        <Button variant="ghost" on:click={() => browse(config.download_roots?.[i]?.path, (p) => { if (config.download_roots?.[i]) config.download_roots[i].path = p; })}>
                          {$locale && m.folder_picker_browse()}
                        </Button>
                      </div>
                    </div>
                    <div class="sm:w-32">
                      <Input
                        id={`download_root_min_free_${i}`}
                        type="number"
                        min="0"
                        label={$locale && m.config_label_root_min_free()}
                        bind:value={config.download_roots[i].min_free_gb}
                        placeholder={String(config.min_free_disk_gb ?? 0)}
                      />
                    </div>
                    {#if shokoOn && config.download_roots[i].kind !== "books"}
                      {@const inShoko = rootInShoko(shokoRoots, config.download_roots[i])}
                      <p class="text-caption sm:pb-2.5 {inShoko?.in_shoko ? 'text-accent' : 'text-subtle'}" data-testid={`download_root_shoko_${i}`}>
                        {$locale && (inShoko ? (inShoko.in_shoko ? m.config_root_in_shoko({ folder: inShoko.folder_name ?? "" }) : m.config_root_not_in_shoko()) : m.config_root_shoko_after_save())}
                      </p>
                    {/if}
                    <div class="flex gap-1.5">
                      <Button variant="ghost" disabled={nextOfGroup(i, -1) < 0} on:click={() => moveDownloadRoot(i, -1)}>
                        <span aria-hidden="true">↑</span><span class="sr-only">{$locale && m.config_btn_root_up()}</span>
                      </Button>
                      <Button variant="ghost" disabled={nextOfGroup(i, 1) < 0} on:click={() => moveDownloadRoot(i, 1)}>
                        <span aria-hidden="true">↓</span><span class="sr-only">{$locale && m.config_btn_root_down()}</span>
                      </Button>
                      <Button variant="ghost" on:click={() => removeDownloadRoot(i)}>{$locale && m.config_btn_remove_root()}</Button>
                    </div>
                  </div>
                  {/if}
                {/each}
                <Button variant="ghost" on:click={addDownloadRoot}>{$locale && m.config_btn_add_root()}</Button>
                {#if shokoAddable.length}
                  <div class="space-y-1.5" data-testid="shoko-addable">
                    <p class="text-caption text-body">{$locale && m.config_shoko_add_from()}</p>
                    <div class="flex flex-wrap gap-2">
                      {#each shokoAddable as folder (folder.id)}
                        <button
                          type="button"
                          class="rounded-card border border-neutral/45 bg-control px-3 py-1 text-left font-mono text-caption text-body break-all"
                          on:click={() => addShokoFolder(folder)}
                        >{folder.name} · {folder.app_path}</button>
                      {/each}
                    </div>
                  </div>
                {/if}
              </div>

            <div class="p-4.5">
              <Input
                id="min_free_disk_gb"
                label={T && T.labelMinFreeDisk || ""}
                subtitle={T && T.hintMinFreeDisk || ""}
                type="number"
                bind:value={config.min_free_disk_gb}
                min="0"
                inline={true}
                suffix="GiB"
              />
            </div>
            <!-- The disk check and "ask first" are independent switches (decisions/196, 198). -->
            <div class="space-y-1.5 p-4.5">
              <Toggle id="disk_check" describedBy="disk_check-hint" checked={config.disk_check !== false} on:change={(e) => (config.disk_check = isOn(e))} label={($locale && m.config_label_disk_check()) || ""} inline={true} />
              <p id="disk_check-hint" class="text-caption text-subtle">{$locale && m.config_hint_disk_check()}</p>
              {#if config.disk_check === false}
                <p class="text-caption text-warn" data-testid="disk-check-off">{$locale && m.config_warn_disk_check_off()}</p>
              {/if}
            </div>

          {/if}

          {#if activeGroup === "downloads"}
            <div class="p-4.5">
              <Input
                id="check_interval"
                label={T && T.labelCheckInterval || ""}
                subtitle={($locale && m.config_hint_check_interval()) || ""}
                type="number"
                bind:value={config.check_interval}
                min="1"
                required={true}
                inline={true}
                suffix="min"
              />
            </div>
            <div class="space-y-1.5 p-4.5">
              <Input
                id="max_concurrent_downloads"
                label={T && T.labelMaxConcurrent || ""}
                type="number"
                bind:value={config.max_concurrent_downloads}
                min="0"
                required={true}
                inline={true}
              />
              <p class="text-caption text-subtle">{T && T.hintMaxConcurrent}</p>
              <p class="text-caption text-subtle" data-testid="max-concurrent-qbittorrent">
                {config.qbittorrent_manage_settings ? (T && T.hintMaxConcurrentQBitManaged) : (T && T.hintMaxConcurrentQBitOwn)}
              </p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="disable_seeding"
                describedBy="disable_seeding-hint"
                bind:checked={config.disable_seeding}
                label={(T && T.labelDisableSeeding) || ""}
                inline={true}
              />
              <p id="disable_seeding-hint" class="text-caption text-subtle">{T && T.hintDisableSeeding}</p>
              {#if config.disable_seeding}
                <Input
                  id="qbittorrent_disable_seeding_upload_kib"
                  label={(T && T.labelQBitUploadFloor) || ""}
                  subtitle={(T && T.hintQBitUploadFloor) || ""}
                  type="number"
                  bind:value={config.qbittorrent_disable_seeding_upload_kib}
                  min="1"
                  inline={true}
                  suffix="KiB/s"
                />
              {/if}
            </div>
            <!-- Same shape as Delete watched episodes below: the switch, then its amount. -->
            <div class="space-y-3 p-4.5">
              <Toggle
                id="episode_limit"
                describedBy="episode_limit-hint"
                checked={!episodeLimitLifted && episodeLimitOn}
                disabled={episodeLimitLifted}
                on:change={(e) => toggleEpisodeLimit(isOn(e))}
                label={$locale && m.config_label_episode_limit()}
                inline={true}
              />
              <p id="episode_limit-hint" class="text-caption text-subtle">
                {#if episodeLimitLifted}
                  {$locale && m.config_hint_episode_limit_lifted()}
                {:else}
                  {$locale && m.config_hint_episode_limit()}
                {/if}
              </p>
              {#if !episodeLimitLifted && episodeLimitOn}
                <Input
                  id="max_episodes_per_anime"
                  label={T && T.labelMaxEpisodes || ""}
                  subtitle={T && T.hintMaxEpisodes || ""}
                  type="number"
                  bind:value={config.max_episodes_per_anime}
                  min="1"
                  required={true}
                  inline={true}
                />
              {/if}
            </div>

          {/if}

          <!-- App and display preferences, out of Library, where the first run sends people (the UI
               review of 2026-11-25). None of them is required. -->
          {#if activeGroup === "browser"}
            <!-- The in-app browser (the in-app browser spec). Access and LAN apply at its next start;
                 the server refuses the LAN switch without an own password (decisions/187). -->
            <div class="p-4.5">
              <Input
                id="browser_idle_stop_minutes"
                label={$locale && m.config_label_browser_idle_stop_minutes()}
                subtitle={$locale && m.config_hint_browser_idle_stop_minutes()}
                type="number"
                bind:value={config.browser_idle_stop_minutes}
                min="0"
                inline={true}
                suffix="min"
              />
            </div>
            <div class="p-4.5">
              <Input
                id="browser_gathered_days"
                label={$locale && m.config_label_browser_gathered_days()}
                subtitle={$locale && m.config_hint_browser_gathered_days()}
                type="number"
                bind:value={config.browser_gathered_days}
                min="0"
                inline={true}
                suffix="days"
              />
            </div>
            <div class="space-y-1.5 p-4.5">
              <label for="browser_access" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_browser_access()}</label>
              <p class="text-caption text-subtle">{$locale && m.config_hint_browser_access()}</p>
              <select
                id="browser_access"
                class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                bind:value={config.browser_access}
              >
                <option value="random">{$locale && m.config_browser_access_random()}</option>
                <option value="password">{$locale && m.config_browser_access_password()}</option>
                <option value="none">{$locale && m.config_browser_access_none()}</option>
              </select>
            </div>
            <div class="space-y-1.5 p-4.5">
              <label for="browser_quality" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_browser_quality()}</label>
              <p class="text-caption text-subtle">{$locale && m.config_hint_browser_quality()}</p>
              <select
                id="browser_quality"
                class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                bind:value={config.browser_quality}
              >
                <option value="medium">{$locale && m.config_browser_quality_medium()}</option>
                <option value="high">{$locale && m.config_browser_quality_high()}</option>
                <option value="extreme">{$locale && m.config_browser_quality_extreme()}</option>
                <option value="lossless">{$locale && m.config_browser_quality_lossless()}</option>
              </select>
            </div>
            {#if config.browser_access === "password"}
              <div class="p-4.5">
                <Input
                  id="browser_password"
                  label={$locale && m.config_label_browser_password()}
                  subtitle={$locale && m.config_hint_browser_password()}
                  type="password"
                  bind:value={config.browser_password}
                />
              </div>
            {/if}
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="browser_lan"
                describedBy="browser_lan-hint"
                bind:checked={config.browser_lan}
                disabled={config.browser_access !== "password"}
                label={$locale && m.config_label_browser_lan()}
                inline={true}
              />
              <p id="browser_lan-hint" class="text-caption text-subtle">{$locale && m.config_hint_browser_lan()}</p>
            </div>
            {#if config.browser_lan}
              <div class="p-4.5">
                <Input
                  id="browser_lan_port"
                  label={$locale && m.config_label_browser_lan_port()}
                  type="number"
                  bind:value={config.browser_lan_port}
                  min="1024"
                  max="65535"
                  inline={true}
                />
              </div>
            {/if}
          {/if}

          {#if activeGroup === "general"}
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="check_for_updates"
                describedBy="check_for_updates-hint"
                bind:checked={config.check_for_updates}
                label={(T && T.labelCheckForUpdates) || ""}
                inline={true}
              />
              <p id="check_for_updates-hint" class="text-caption text-subtle">{T && T.hintCheckForUpdates}</p>
            </div>

            <!-- The built-in updater (decisions/280): the channel and auto-update are config fields,
                 saved with Save; the panel below is not, and its Update now waits for the page to be
                 saved, since the page reloads once the app is back on the new version. -->
            <div class="space-y-1.5 p-4.5" data-testid="update-settings">
              <label for="update_channel" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_update_channel()}</label>
              <p id="update_channel-hint" class="text-caption text-subtle">{$locale && m.config_hint_update_channel()}</p>
              <select
                id="update_channel"
                aria-describedby="update_channel-hint"
                class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                bind:value={config.update_channel}
              >
                <option value="">{$locale && m.config_update_channel_auto()}</option>
                <option value="stable">{$locale && m.config_update_channel_stable()}</option>
                <option value="pre-release">{$locale && m.config_update_channel_pre_release()}</option>
              </select>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="auto_update"
                describedBy="auto_update-hint"
                bind:checked={config.auto_update}
                label={($locale && m.config_label_auto_update()) || ""}
                inline={true}
              />
              <p id="auto_update-hint" class="text-caption text-subtle">{$locale && m.config_hint_auto_update()}</p>
            </div>
            <div class="space-y-1.5 p-4.5" data-testid="config-update">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.update_section_title()}</p>
              <UpdatePanel blockedReason={unsaved ? ($locale && m.update_save_first()) || "" : ""} />
            </div>

            <!-- The way back to the first-steps card. It's NOT a config field: it doesn't go into
                 `requiredChecks` nor into the PUT body — it's a UI preference, per browser. The
                 divider comes for free from the container's `divide-y`. `Input`/`Toggle` don't fit
                 here because both `bind:` to a `config` field, and there's no field.

                 The disabled state is about the DISMISSAL, not about the card being visible: with
                 the three items green the card doesn't show anyway, and an enabled button here
                 would be a click with no visible effect. -->
            <div class="flex flex-wrap items-center justify-between gap-3 p-4.5">
              <div class="min-w-0">
                <p class="text-[14.5px] font-bold text-heading">{T && T.onboardingRestoreLabel}</p>
                <p class="text-caption text-subtle">{T && T.onboardingRestoreHint}</p>
              </div>
              <Button
                variant="ghost"
                disabled={!onboardingHidden}
                on:click={restoreOnboarding}
              >
                {T && T.onboardingRestoreButton}
              </Button>
            </div>

            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="keep_removed_release_cards"
                describedBy="keep_removed_release_cards-hint"
                bind:checked={config.keep_removed_release_cards}
                label={$locale && m.config_label_keep_removed_release_cards()}
                inline={true}
              />
              <p id="keep_removed_release_cards-hint" class="text-caption text-subtle">{$locale && m.config_hint_keep_removed_release_cards()}</p>
            </div>
            <div class="p-4.5">
              <Input
                id="recent_shelf_days"
                label={$locale && m.config_label_recent_shelf_days()}
                subtitle={$locale && m.config_hint_recent_shelf_days()}
                type="number"
                bind:value={config.recent_shelf_days}
                min="0"
                max="30"
                inline={true}
                suffix={$locale && m.config_suffix_recent_shelf_days()}
              />
            </div>

            <!-- Backups (decisions/261): the settings, the login and the records, in one zip. -->
            <div class="space-y-1.5 p-4.5" data-testid="backup-settings">
              <Toggle
                id="backup_enabled"
                describedBy="backup_enabled-hint"
                bind:checked={config.backup_enabled}
                label={$locale && m.config_label_backup_enabled()}
                inline={true}
              />
              <p id="backup_enabled-hint" class="text-caption text-subtle">{$locale && m.config_hint_backup_enabled()}</p>
              <a href="#/backups" class="inline-block text-caption text-accent hover:underline">{$locale && m.config_open_backups()}</a>
            </div>
            {#if config.backup_enabled}
              <div class="p-4.5">
                <Input id="backup_interval_hours" label={$locale && m.config_label_backup_interval_hours()} type="number" bind:value={config.backup_interval_hours} min="1" inline={true} suffix={$locale && m.config_suffix_backup_interval_hours()} />
              </div>
            {/if}
            <div class="p-4.5">
              <Input id="backup_keep" label={$locale && m.config_label_backup_keep()} subtitle={$locale && m.config_hint_backup_keep()} type="number" bind:value={config.backup_keep} min="0" inline={true} />
            </div>
            <div class="p-4.5">
              <Input id="backup_folder" label={$locale && m.config_label_backup_folder()} subtitle={$locale && m.config_hint_backup_folder()} bind:value={config.backup_folder} />
            </div>
          {/if}

          {#if activeGroup === "books"}
            <!-- Books (the books spec): off by default (decisions/232), the reading lists' titles and
                 their volumes; then how titles are searched, and the daily scan (decisions/291).
                 book_formats has no field here: `config set book_formats` sets it. -->
            <div class="space-y-1.5 p-4.5">
              <Toggle id="books_enabled" describedBy="books_enabled-hint" bind:checked={config.books_enabled} label={($locale && m.config_label_books_enabled()) || ""} inline={true} />
              <p id="books_enabled-hint" class="text-caption text-subtle">{$locale && m.config_hint_books_enabled()}</p>
            </div>
            <!-- The books folders (decisions/295): download_roots of kind books, listed here apart from the
                 anime ones in Library. Each holds both kinds or one, in kind subfolders or flat. -->
            <div class="space-y-2.5 p-4.5" data-testid="book-roots">
              <p class="text-copy font-semibold text-heading">{$locale && m.config_label_book_roots()}</p>
              <p class="text-caption text-subtle">{$locale && m.config_hint_book_roots()}</p>
              {#each config.download_roots ?? [] as root, i}
                {#if root.kind === "books"}
                  <div class="flex flex-col gap-2 rounded-field border border-default p-3" data-testid="book-root">
                    <div class="flex flex-col gap-2 sm:flex-row sm:items-end">
                      <div class="sm:w-40">
                        <Input id={`book_root_name_${i}`} label={$locale && m.config_label_root_name()} bind:value={config.download_roots[i].name} />
                      </div>
                      <div class="min-w-0 flex-1">
                        <Input id={`book_root_path_${i}`} label={$locale && m.config_label_root_path()} bind:value={config.download_roots[i].path} placeholder="/mnt/books" />
                      </div>
                      <Button variant="ghost" on:click={() => browse(config.download_roots?.[i]?.path, (p) => { if (config.download_roots?.[i]) config.download_roots[i].path = p; })}>
                        {$locale && m.folder_picker_browse()}
                      </Button>
                    </div>
                    <div class="flex flex-col gap-2 sm:flex-row sm:items-end">
                      <div class="space-y-1.5 sm:w-52">
                        <label for={`book_root_kinds_${i}`} class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_root_kinds()}</label>
                        <select id={`book_root_kinds_${i}`} class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                          value={root.book_kinds?.length === 1 ? root.book_kinds[0] : "both"} on:change={(e) => setBookKinds(i, e.currentTarget.value)}>
                          <option value="both">{$locale && m.config_book_root_kinds_both()}</option>
                          <option value="manga">{$locale && m.config_book_root_kinds_manga()}</option>
                          <option value="light_novel">{$locale && m.config_book_root_kinds_light_novel()}</option>
                        </select>
                      </div>
                      <div class="min-w-0 flex-1 space-y-1.5">
                        <label for={`book_root_layout_${i}`} class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_root_layout()}</label>
                        <select id={`book_root_layout_${i}`} class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                          value={root.layout === "flat" ? "flat" : ""} on:change={(e) => setBookLayout(i, e.currentTarget.value)}>
                          <option value="">{$locale && m.config_book_root_layout_kind()}</option>
                          <option value="flat" disabled={root.book_kinds?.length !== 1}>{$locale && m.config_book_root_layout_flat()}</option>
                        </select>
                      </div>
                      <div class="sm:w-32">
                        <Input id={`book_root_min_free_${i}`} type="number" min="0" label={$locale && m.config_label_root_min_free()}
                          bind:value={config.download_roots[i].min_free_gb} placeholder={String(config.min_free_disk_gb ?? 0)} />
                      </div>
                      <div class="flex gap-1.5">
                        <Button variant="ghost" disabled={nextOfGroup(i, -1) < 0} on:click={() => moveDownloadRoot(i, -1)}>
                          <span aria-hidden="true">↑</span><span class="sr-only">{$locale && m.config_btn_root_up()}</span>
                        </Button>
                        <Button variant="ghost" disabled={nextOfGroup(i, 1) < 0} on:click={() => moveDownloadRoot(i, 1)}>
                          <span aria-hidden="true">↓</span><span class="sr-only">{$locale && m.config_btn_root_down()}</span>
                        </Button>
                        <Button variant="ghost" on:click={() => removeDownloadRoot(i)}>{$locale && m.config_btn_remove_root()}</Button>
                      </div>
                    </div>
                  </div>
                {/if}
              {/each}
              <Button variant="ghost" on:click={addBookRoot}>{$locale && m.config_btn_add_book_root()}</Button>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="books_hand_downloads" describedBy="books_hand_downloads-hint" bind:checked={config.books_hand_downloads} label={($locale && m.config_label_books_hand_downloads()) || ""} inline={true} />
              <p id="books_hand_downloads-hint" class="text-caption text-subtle">{$locale && m.config_hint_books_hand_downloads()}</p>
            </div>
            <fieldset class="p-4.5" data-testid="book-statuses">
              <legend class="float-left w-full text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_statuses()}</legend>
              <p class="text-caption text-subtle">
                {$locale && m.config_hint_book_statuses()}
                <button type="button" class="font-semibold text-accent hover:underline" on:click={() => goToGroup("anilist")}>{$locale && m.config_book_accounts_open()}</button>
              </p>
              <div class="mt-2.5 flex flex-wrap gap-2">
                {#each ALL_STATUSES as status}
                  {@const active = (config.book_statuses ?? []).includes(status)}
                  <button type="button" aria-pressed={active} on:click={() => toggleBookList("book_statuses", status)}
                    class="inline-flex items-center gap-1 rounded-pill border px-3 py-1.5 text-caption font-semibold transition-colors {statusPillClass(active, 'accent')}">
                    {#if active}<Check size={13} strokeWidth={3} />{/if}
                    <!-- A reading list reads, it doesn't watch: CURRENT and REPEATING get their own words. -->
                    {status === "CURRENT" ? $locale && m.config_book_status_current() : status === "REPEATING" ? $locale && m.config_book_status_repeating() : T ? T.statusLabels[status] : status}
                  </button>
                {/each}
              </div>
            </fieldset>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_read_volumes" describedBy="book_read_volumes-hint" bind:checked={config.book_read_volumes} label={($locale && m.config_label_book_read_volumes()) || ""} inline={true} />
              <p id="book_read_volumes-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_read_volumes()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_count_existing" describedBy="book_count_existing-hint" bind:checked={config.book_count_existing} label={($locale && m.config_label_book_count_existing()) || ""} inline={true} />
              <p id="book_count_existing-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_count_existing()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <label for="book_left_list" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_left_list()}</label>
              <p id="book_left_list-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_left_list()}</p>
              <select id="book_left_list" aria-describedby="book_left_list-hint" class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body" bind:value={config.book_left_list}>
                <option value="keep">{$locale && m.config_book_left_keep()}</option>
                <option value="delete">{$locale && m.config_book_left_delete()}</option>
                <option value="follow">{$locale && m.config_book_left_follow()}</option>
              </select>
            </div>
            <div class="space-y-1.5 p-4.5" data-testid="book-pack-ceilings">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_max_pack()}</p>
              <p class="text-caption text-subtle">{$locale && m.config_hint_book_max_pack()}</p>
              <div class="flex flex-wrap gap-3">
                <label class="flex items-center gap-2 text-copy text-body">
                  {$locale && m.books_kind_manga()}
                  <input type="number" min="0" step="any" placeholder="60" class="w-24 rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                    value={config.book_max_pack_gb?.manga ?? ""} on:change={(e) => setPackCeiling("manga", e.currentTarget.value)} />
                  GiB
                </label>
                <label class="flex items-center gap-2 text-copy text-body">
                  {$locale && m.books_kind_light_novel()}
                  <input type="number" min="0" step="any" placeholder="2" class="w-24 rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                    value={config.book_max_pack_gb?.light_novel ?? ""} on:change={(e) => setPackCeiling("light_novel", e.currentTarget.value)} />
                  GiB
                </label>
              </div>
            </div>

            <div class="space-y-1 p-4.5">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_book_search_title()}</p>
              <p class="text-caption text-subtle">{$locale && m.config_book_search_hint()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_search_queue" describedBy="book_search_queue-hint" bind:checked={config.book_search_queue} label={($locale && m.config_label_book_search_queue()) || ""} inline={true} />
              <p id="book_search_queue-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_search_queue()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Input id="book_search_budget" label={$locale && m.config_label_book_search_budget()} type="number" bind:value={config.book_search_budget} min="0" inline={true} suffix={$locale && m.config_unit_per_day()} />
              <p class="text-caption text-subtle">{$locale && m.config_hint_book_search_budget()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_sweep_literature" describedBy="book_sweep_literature-hint" bind:checked={config.book_sweep_literature} label={($locale && m.config_label_book_sweep_literature()) || ""} inline={true} />
              <p id="book_sweep_literature-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_sweep_literature()}</p>
            </div>

            <div class="space-y-1 p-4.5" data-testid="book-daily-scan">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_book_scan_title()}</p>
              <p class="text-caption text-subtle">{$locale && m.config_book_scan_hint()}</p>
              <a href="#/books/daily" class="inline-block text-caption text-accent hover:underline">{$locale && m.config_book_scan_open()}</a>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_daily_scan" describedBy="book_daily_scan-hint" bind:checked={config.book_daily_scan} label={($locale && m.config_label_book_daily_scan()) || ""} inline={true} />
              <p id="book_daily_scan-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_daily_scan()}</p>
            </div>
            <fieldset class="p-4.5" data-testid="book-scan-kinds">
              <legend class="float-left w-full text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_scan_kinds()}</legend>
              <p class="text-caption text-subtle">{$locale && m.config_hint_book_scan_kinds()}</p>
              <div class="mt-2.5 flex flex-wrap gap-2">
                {#each ["manga", "light_novel"] as kind}
                  {@const active = (config.book_scan_kinds ?? []).includes(kind)}
                  <button type="button" aria-pressed={active} on:click={() => toggleBookList("book_scan_kinds", kind)}
                    class="inline-flex items-center gap-1 rounded-pill border px-3 py-1.5 text-caption font-semibold transition-colors {statusPillClass(active, 'accent')}">
                    {#if active}<Check size={13} strokeWidth={3} />{/if}
                    {kind === "manga" ? $locale && m.books_kind_manga() : $locale && m.books_kind_light_novel()}
                  </button>
                {/each}
              </div>
            </fieldset>
            <div class="space-y-1.5 p-4.5">
              <label for="book_scan_formats" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_scan_formats()}</label>
              <p id="book_scan_formats-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_scan_formats()}</p>
              <input id="book_scan_formats" aria-describedby="book_scan_formats-hint" placeholder="cbz, epub"
                class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                value={(config.book_scan_formats ?? []).join(", ")} on:change={(e) => (config.book_scan_formats = splitWords(e.currentTarget.value))} />
            </div>
            <div class="p-4.5">
              <Input id="book_scan_min_mb" label={$locale && m.config_label_book_scan_min_mb()} type="number" bind:value={config.book_scan_min_mb} min="0" inline={true} suffix="MiB" />
            </div>
            <div class="space-y-1.5 p-4.5">
              <Input id="book_scan_max_mb" label={$locale && m.config_label_book_scan_max_mb()} type="number" bind:value={config.book_scan_max_mb} min="0" inline={true} suffix="MiB" />
              <p class="text-caption text-subtle">{$locale && m.config_hint_book_scan_sizes()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_scan_official_only" describedBy="book_scan_official_only-hint" bind:checked={config.book_scan_official_only} label={($locale && m.config_label_book_scan_official_only()) || ""} inline={true} />
              <p id="book_scan_official_only-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_scan_official_only()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <label for="book_scan_exclude" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_book_scan_exclude()}</label>
              <p id="book_scan_exclude-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_scan_exclude()}</p>
              <input id="book_scan_exclude" aria-describedby="book_scan_exclude-hint" placeholder="AVIF, Raw"
                class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                value={(config.book_scan_exclude ?? []).join(", ")} on:change={(e) => (config.book_scan_exclude = splitWords(e.currentTarget.value))} />
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_scan_details" describedBy="book_scan_details-hint" bind:checked={config.book_scan_details} label={($locale && m.config_label_book_scan_details()) || ""} inline={true} />
              <p id="book_scan_details-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_scan_details()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="book_scan_anilist" describedBy="book_scan_anilist-hint" bind:checked={config.book_scan_anilist} label={($locale && m.config_label_book_scan_anilist()) || ""} inline={true} />
              <p id="book_scan_anilist-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_scan_anilist()}</p>
            </div>
            <!-- Only with AniList matching on: with it off, every release is filed by its title anyway. -->
            <div class="space-y-1.5 p-4.5 {config.book_scan_anilist ? '' : 'opacity-50'}">
              <Toggle id="book_scan_unmatched" describedBy="book_scan_unmatched-hint" bind:checked={config.book_scan_unmatched} disabled={!config.book_scan_anilist} label={($locale && m.config_label_book_scan_unmatched()) || ""} inline={true} />
              <p id="book_scan_unmatched-hint" class="text-caption text-subtle">{$locale && m.config_hint_book_scan_unmatched()}</p>
            </div>
          {/if}

          {#if activeGroup === "logs"}
            <!-- The logs' own group: the download first, the way to hand them over when looking for
                 a bug; the same zip as the Logs page's Export (decisions/222), a plain link the
                 browser downloads. Not a config field: Save and the unsaved-changes guard ignore it. -->
            <div class="space-y-2 p-4.5" data-testid="config-logs-download">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_logs_download()}</p>
              <p class="text-caption text-subtle">{$locale && m.logs_export_hint()}</p>
              <div class="flex flex-wrap items-center gap-2">
                <select
                  bind:value={logsExportSince}
                  aria-label={($locale && m.logs_export_since()) || ""}
                  class="rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                >
                  <option value="">{$locale && m.logs_export_all()}</option>
                  <option value="24h">{$locale && m.logs_export_24h()}</option>
                  <option value="7d">{$locale && m.logs_export_7d()}</option>
                </select>
                <Button variant="solid" href={logsExportUrl(logsExportSince)} download={true}>
                  <Download class="h-4 w-4" aria-hidden="true" />
                  {$locale && m.config_btn_logs_download()}
                </Button>
              </div>
              <a href="#/logs" class="inline-block text-caption text-accent hover:underline">{$locale && m.config_open_logs()}</a>
            </div>

            <!-- The daemon's log (decisions/222): the level applies at once, the rotation too. -->
            <div class="space-y-1.5 p-4.5" data-testid="log-level">
              <label for="log_level" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_log_level()}</label>
              <p class="text-caption text-subtle">{$locale && m.config_hint_log_level()}</p>
              <select id="log_level" class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body" bind:value={config.log_level}>
                <option value="">{$locale && m.config_log_level_default()}</option>
                <option value="debug">{$locale && m.logs_level_debug()}</option>
                <option value="info">{$locale && m.logs_level_info()}</option>
                <option value="warn">{$locale && m.logs_level_warn()}</option>
                <option value="error">{$locale && m.logs_level_error()}</option>
              </select>
            </div>
            <div class="space-y-1 p-4.5">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_log_keep()}</p>
              <p class="text-caption text-subtle">{$locale && m.config_hint_log_keep()}</p>
            </div>
            <div class="p-4.5">
              <Input id="log_max_size_mb" label={$locale && m.config_label_log_max_size_mb()} type="number" bind:value={config.log_max_size_mb} min="0" inline={true} suffix="MB" />
            </div>
            <div class="p-4.5">
              <Input id="log_max_files" label={$locale && m.config_label_log_max_files()} type="number" bind:value={config.log_max_files} min="0" inline={true} />
            </div>
            <div class="p-4.5">
              <Input id="log_max_age_days" label={$locale && m.config_label_log_max_age_days()} type="number" bind:value={config.log_max_age_days} min="0" inline={true} suffix={$locale && m.unit_days()} />
            </div>
          {/if}

          {#if activeGroup === "search"}
            <!-- When to look (the procurement spec, step 2): the daily sweep, the search queue and
                 the airing pick (decisions/190–193). -->
            <div class="space-y-1 p-4.5" data-testid="when-to-look">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_when_to_look_title()}</p>
              <p class="text-caption text-subtle">{$locale && m.config_when_to_look_hint()}</p>
            </div>
            <div class="p-4.5">
              <Input id="sweep_hour" label={$locale && m.config_label_sweep_hour()} subtitle={$locale && m.config_hint_sweep_hour()} type="number" bind:value={config.sweep_hour} min="0" max="23" inline={true} />
            </div>
            <div class="p-4.5">
              <Input id="sweep_catch_up_days" label={$locale && m.config_label_sweep_catch_up_days()} subtitle={$locale && m.config_hint_sweep_catch_up_days()} type="number" bind:value={config.sweep_catch_up_days} min="1" max="60" inline={true} suffix={$locale && m.unit_days()} />
            </div>
            <div class="p-4.5">
              <Input id="sweep_keep_days" label={$locale && m.config_label_sweep_keep_days()} subtitle={$locale && m.config_hint_sweep_keep_days()} type="number" bind:value={config.sweep_keep_days} min="1" max="365" inline={true} suffix={$locale && m.unit_days()} />
            </div>
            <div class="flex flex-wrap items-end gap-3 p-4.5">
              <!-- min-w-[240px], not min-w-0: the period wraps under the budget on a narrow screen
                   instead of squeezing its hint (decisions/038). -->
              <div class="min-w-[240px] flex-1">
                <Input id="search_queue_budget" label={$locale && m.config_label_search_queue_budget()} subtitle={$locale && m.config_hint_search_queue_budget()} type="number" bind:value={config.search_queue_budget} min="1" inline={true} />
              </div>
              <div class="space-y-1">
                <label for="search_queue_period" class="text-caption text-subtle">{$locale && m.config_label_search_queue_period()}</label>
                <select id="search_queue_period" class="rounded-field border border-default bg-control px-3 py-2 text-copy text-body" bind:value={config.search_queue_period}>
                  <option value="day">{$locale && m.procurement_period_day()}</option>
                  <option value="week">{$locale && m.procurement_period_week()}</option>
                  <option value="month">{$locale && m.procurement_period_month()}</option>
                  <option value="year">{$locale && m.procurement_period_year()}</option>
                </select>
              </div>
            </div>
            <div class="space-y-1.5 p-4.5">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_search_windows()}</p>
              <SearchWindowsEditor windows={config.search_queue_windows ?? []} on:change={(e) => (config.search_queue_windows = e.detail)} />
            </div>
            <div class="p-4.5">
              <Input id="search_queue_after_hours" label={$locale && m.config_label_search_queue_after_hours()} subtitle={$locale && m.config_hint_search_queue_after_hours()} type="number" bind:value={config.search_queue_after_hours} min="1" inline={true} suffix={$locale && m.unit_hours()} />
            </div>
            <div class="space-y-1.5 p-4.5">
              <label for="airing_pick" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_airing_pick()}</label>
              <p class="text-caption text-subtle">{$locale && m.config_hint_airing_pick()}</p>
              <select id="airing_pick" class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body" bind:value={config.airing_pick}>
                <option value="upgrade">{$locale && m.config_airing_pick_upgrade()}</option>
                <option value="sweep">{$locale && m.config_airing_pick_sweep()}</option>
                <option value="wait">{$locale && m.config_airing_pick_wait()}</option>
              </select>
            </div>
            {#if config.airing_pick === "wait"}
              <div class="p-4.5">
                <Input id="airing_wait_hours" label={$locale && m.config_label_airing_wait_hours()} type="number" bind:value={config.airing_wait_hours} min="1" max="168" inline={true} suffix={$locale && m.unit_hours()} />
              </div>
            {/if}
            <div class="space-y-1.5 p-4.5">
              <Toggle id="right_away_airing" describedBy="right_away_airing-hint" bind:checked={config.right_away_airing} label={($locale && m.config_label_right_away_airing()) || ""} inline={true} />
              <p id="right_away_airing-hint" class="text-caption text-subtle">{$locale && m.config_hint_right_away_airing()}</p>
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle id="download_op_ed" describedBy="download_op_ed-hint" bind:checked={config.download_op_ed} label={($locale && m.config_label_download_op_ed()) || ""} inline={true} />
              <p id="download_op_ed-hint" class="text-caption text-subtle">{$locale && m.config_hint_download_op_ed()}</p>
            </div>

            <div class="p-4.5">
              <Input
                id="min_seeders"
                label={T && T.labelMinSeeders || ""}
                subtitle={T && T.hintMinSeeders || ""}
                type="number"
                bind:value={config.min_seeders}
                min="0"
                inline={true}
              />
            </div>

            <div class="p-4.5">
              <Input
                id="max_search_pages"
                label={T && T.labelMaxSearchPages || ""}
                subtitle={T && T.hintMaxSearchPages || ""}
                type="number"
                bind:value={config.max_search_pages}
                min="1"
                inline={true}
              />
            </div>

            <div class="p-4.5">
              <Input
                id="nyaa_request_delay_seconds"
                label={T && T.labelNyaaRequestDelay || ""}
                subtitle={T && T.hintNyaaRequestDelay || ""}
                type="number"
                bind:value={config.nyaa_request_delay_seconds}
                min="0"
                step="0.1"
                inline={true}
              />
            </div>

            <!-- Typed aliases (decisions/173): off by default; the learned ones from an accepted
                 review count either way. -->
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="typed_aliases"
                describedBy="typed_aliases-hint"
                bind:checked={config.typed_aliases}
                label={($locale && m.config_label_typed_aliases()) || ""}
                inline={true}
              />
              <p id="typed_aliases-hint" class="text-caption text-subtle">{$locale && m.config_hint_typed_aliases()}</p>
            </div>

            <div class="p-4.5">
              <Input
                id="episode_retry_limit"
                label={T && T.labelRetryLimit || ""}
                subtitle={($locale && m.config_hint_retry_limit()) || ""}
                type="number"
                bind:value={config.episode_retry_limit}
                min="1"
                required={true}
                inline={true}
              />
            </div>

            <div class="p-4.5">
              <Input
                id="max_batch_torrent_size_gb"
                label={T && T.labelMaxBatchSize || ""}
                subtitle={T && T.hintMaxBatchSize || ""}
                type="number"
                bind:value={config.max_batch_torrent_size_gb}
                min="0"
                step="0.1"
                inline={true}
                suffix="GiB"
              />
            </div>

            <div class="space-y-1.5 p-4.5">
              <Toggle id="ask_first" describedBy="ask_first-hint" checked={config.ask_first === true} on:change={(e) => (config.ask_first = isOn(e))} label={($locale && m.config_label_ask_first()) || ""} inline={true} />
              <p id="ask_first-hint" class="text-caption text-subtle">{$locale && m.config_hint_ask_first()}</p>
            </div>
            {#if config.ask_first === true}
              <div class="p-4.5">
                <Input id="ask_first_above_gb" label={$locale && m.config_label_ask_first_above()} type="number" bind:value={config.ask_first_above_gb} min="0" step="0.1" inline={true} suffix="GiB" />
              </div>
            {/if}

            <!-- The filters' default for a field the name doesn't state, and the known groups that
                 default reads (decisions/201). The filters themselves are on their own page. -->
            <div class="space-y-1.5 p-4.5">
              <label for="filters_when_not_stated" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_when_not_stated()}</label>
              <p class="text-caption text-subtle">{$locale && m.config_hint_when_not_stated()}</p>
              <select id="filters_when_not_stated" class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body" bind:value={config.filters_when_not_stated}>
                <option value="smart_and_groups">{$locale && m.filters_mode_smart_and_groups()}</option>
                <option value="smart">{$locale && m.filters_mode_smart()}</option>
                <option value="not_stated_passes">{$locale && m.filters_mode_passes()}</option>
                <option value="not_stated_fails">{$locale && m.filters_mode_fails()}</option>
              </select>
            </div>
            <div class="space-y-2 p-4.5" data-testid="known-groups">
              <p class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_known_groups()}</p>
              <p class="text-caption text-subtle">{$locale && m.config_hint_known_groups()}</p>
              {#each config.known_groups ?? [] as g, i (i)}
                <div class="flex flex-wrap items-center gap-2 rounded-md bg-control p-2">
                  <input type="text" value={g.group} on:input={(e) => setKnownGroup(i, "group", e.currentTarget.value)} placeholder={$locale && m.config_known_group_name()} aria-label={$locale && m.config_known_group_name()} class="w-36 rounded-field border border-default bg-card px-2 py-1 text-sm text-body" />
                  {#each [["service", m.config_known_group_service], ["source", m.config_known_group_source], ["video_codec", m.config_known_group_video_codec], ["audio_codec", m.config_known_group_audio_codec], ["audio_channels", m.config_known_group_audio_channels]] as [key, label] (key)}
                    <input type="text" value={g[key as "service"] ?? ""} on:input={(e) => setKnownGroup(i, key as "service", e.currentTarget.value)} placeholder={$locale && (label as () => string)()} aria-label={$locale && `${g.group}: ${(label as () => string)()}`} class="w-28 rounded-field border border-default bg-card px-2 py-1 text-sm text-body" />
                  {/each}
                  {#each [["audio_languages", m.config_known_group_audio_languages], ["subtitle_languages", m.config_known_group_subtitle_languages]] as [key, label] (key)}
                    <input type="text" value={(g[key as "audio_languages"] ?? []).join(", ")} placeholder={$locale && (label as () => string)()} aria-label={$locale && `${g.group}: ${(label as () => string)()}`}
                      on:change={(e) => setKnownGroup(i, key as "audio_languages", e.currentTarget.value.split(",").map((x) => x.trim().toLowerCase()).filter(Boolean))}
                      class="w-32 rounded-field border border-default bg-card px-2 py-1 text-sm text-body" />
                  {/each}
                  <button type="button" class="text-xs font-medium text-subtle hover:text-danger" aria-label={$locale && m.config_known_group_remove({ name: g.group })}
                    on:click={() => (config.known_groups = (config.known_groups ?? []).filter((_, idx) => idx !== i))}>✕</button>
                </div>
              {/each}
              <button type="button" class="rounded-md border border-default px-3 py-1.5 text-sm text-body hover:bg-control"
                on:click={() => (config.known_groups = [...(config.known_groups ?? []), { group: "" }])}>{$locale && m.config_known_group_add()}</button>
            </div>

            <div class="p-4.5">
              <Input
                id="max_episode_torrent_size_gb"
                label={T && T.labelMaxEpisodeSize || ""}
                subtitle={T && T.hintMaxEpisodeSize || ""}
                type="number"
                bind:value={config.max_episode_torrent_size_gb}
                min="0"
                step="0.1"
                inline={true}
                suffix="GiB"
              />
            </div>

            <!-- Nyaa's categories and trusted-only (decisions/180): closed by default, with the
                 current choice in the summary, so the default stays out of the way. -->
            <details class="group p-4.5" data-testid="nyaa-sections">
              <summary class="flex cursor-pointer list-none items-center justify-between gap-3">
                <span class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_nyaa_sections()}</span>
                <span class="flex min-w-0 items-center gap-2 text-caption text-subtle">
                  <span class="truncate">{$locale && summarizeSections(normalizeSections(config.nyaa_sections), categoryLabel, m.nyaa_trusted_only())}</span>
                  <span aria-hidden="true" class="group-open:rotate-90 transition-transform">▸</span>
                </span>
              </summary>
              <div class="pt-3">
                <NyaaSectionsEditor
                  idPrefix="nyaa-sections"
                  sections={normalizeSections(config.nyaa_sections)}
                  on:change={(e) => (config.nyaa_sections = e.detail)}
                />
              </div>
            </details>
          {/if}

          {#if activeGroup === "shoko"}
            <div class="p-4.5">
              <Input
                id="shoko_url"
                label={$locale && m.config_label_shoko_url()}
                subtitle={$locale && m.config_hint_shoko_url()}
                bind:value={config.shoko_url}
                on:blur={() => (config.shoko_url = withScheme(config.shoko_url))}
                placeholder="http://127.0.0.1:8111"
              />
            </div>
            <div class="space-y-3 p-4.5">
              <Input id="shoko_username" label={$locale && m.config_label_shoko_username()} bind:value={shokoUser} />
              <Input
                id="shoko_password"
                type="password"
                label={$locale && m.config_label_shoko_password()}
                subtitle={$locale && m.config_hint_shoko_password()}
                bind:value={shokoPassword}
              />
              <Button variant="ghost" disabled={shokoSigningIn || !config.shoko_url?.trim() || !shokoUser} on:click={signInToShoko}>
                {shokoSigningIn ? ($locale && m.config_shoko_signing_in()) : ($locale && m.config_btn_shoko_login())}
              </Button>
              <p class="text-caption text-body" data-testid="shoko-status">
                {#if shokoStatus?.signed_in}
                  {$locale && m.config_shoko_signed_in({ url: shokoStatus.url ?? "" })}
                  {#if shokoStatus.last_sync && !shokoStatus.last_sync.startsWith("0001")}
                    {$locale && m.config_shoko_last_sync({ when: new Date(shokoStatus.last_sync).toLocaleString(), series: String(shokoStatus.series), episodes: String(shokoStatus.owned_episodes) })}
                  {:else}
                    {$locale && m.config_shoko_never_synced()}
                  {/if}
                {:else}
                  {$locale && m.config_shoko_not_signed_in()}
                {/if}
              </p>
              {#if shokoStatus?.signed_in}
                <Button variant="ghost" on:click={signOutOfShoko}>{$locale && m.config_btn_shoko_sign_out()}</Button>
              {/if}
              {#if shokoStatus?.last_error}
                <p class="text-caption text-danger">{$locale && m.config_shoko_last_error({ error: shokoStatus.last_error })}</p>
              {/if}
            </div>
            <!-- Sign in first, then the switch (UI review of 2026-11-25): the server refuses Use Shoko
                 without a key, so the switch waits for the sign-in, and what depends on it is dimmed
                 while it is off. -->
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="shoko_enabled"
                describedBy="shoko_enabled-hint"
                bind:checked={config.shoko_enabled}
                disabled={!shokoSignedIn && !config.shoko_enabled}
                label={$locale && m.config_label_shoko_enabled()}
                inline={true}
              />
              <p id="shoko_enabled-hint" class="text-caption text-subtle">{$locale && m.config_hint_shoko_enabled()}</p>
              {#if !shokoSignedIn}
                <p class="text-caption text-subtle" data-testid="shoko-sign-in-first">{$locale && m.config_hint_shoko_sign_in_first()}</p>
              {/if}
            </div>
            <div class="divide-y divide-divider" class:opacity-60={!config.shoko_enabled}>
              <div class="space-y-1.5 p-4.5">
                <Toggle
                  id="shoko_watch"
                  describedBy="shoko_watch-hint"
                  bind:checked={config.shoko_watch}
                  label={$locale && m.config_label_shoko_watch()}
                  inline={true}
                />
                <p id="shoko_watch-hint" class="text-caption text-subtle">{$locale && m.config_hint_shoko_watch()}</p>
                {#if config.shoko_enabled && config.shoko_watch && shokoStatus?.signed_in}
                  <p class="text-caption {shokoStatus.watching ? 'text-body' : shokoStatus.watch_error ? 'text-danger' : 'text-subtle'}" data-testid="shoko-watch-status">
                    {#if shokoStatus.watching}
                      {$locale && m.config_shoko_watching()}
                    {:else if shokoStatus.watch_error}
                      {$locale && m.config_shoko_not_watching({ error: shokoStatus.watch_error })}
                    {:else}
                      {$locale && m.config_shoko_connecting()}
                    {/if}
                  </p>
                {/if}
              </div>
              <div class="p-4.5">
                <Input
                  id="shoko_refresh_hours"
                  label={$locale && m.config_label_shoko_refresh()}
                  subtitle={$locale && m.config_hint_shoko_refresh()}
                  type="number"
                  bind:value={config.shoko_refresh_hours}
                  min="1"
                  inline={true}
                  suffix="h"
                />
              </div>
              <div class="p-4.5">
                <Input
                  id="shoko_full_resync_days"
                  label={$locale && m.config_label_shoko_full_resync()}
                  subtitle={$locale && m.config_hint_shoko_full_resync()}
                  type="number"
                  bind:value={config.shoko_full_resync_days}
                  min="0"
                  inline={true}
                  suffix={$locale && m.config_suffix_days()}
                />
              </div>
              <div class="space-y-1.5 p-4.5">
                <!-- The pass reads Shoko only while it is on in the saved config (shoko.go ForPass). -->
                <Button variant="ghost" disabled={!shokoStatus?.signed_in || !shokoStatus?.enabled} on:click={fullShokoSync}>{$locale && m.config_btn_shoko_full_sync()}</Button>
                {#if shokoStatus?.signed_in && !shokoStatus?.enabled}
                  <p class="text-caption text-subtle" data-testid="shoko-full-sync-off">{$locale && m.config_hint_shoko_full_sync_off()}</p>
                {/if}
                {#if shokoStatus?.last_full_sync && !shokoStatus.last_full_sync.startsWith("0001")}
                  <p class="text-caption text-body" data-testid="shoko-last-full">{$locale && m.config_shoko_last_full_sync({ when: new Date(shokoStatus.last_full_sync).toLocaleString() })}</p>
                {/if}
                <p class="text-caption text-subtle">{$locale && m.config_hint_shoko_full_sync()}</p>
              </div>
              <div class="space-y-1.5 p-4.5">
                <Toggle
                  id="shoko_full_packs"
                  describedBy="shoko_full_packs-hint"
                  bind:checked={config.shoko_full_packs}
                  label={$locale && m.config_label_shoko_full_packs()}
                  inline={true}
                />
                <p id="shoko_full_packs-hint" class="text-caption text-subtle">{$locale && m.config_hint_shoko_full_packs()}</p>
              </div>
              <div class="space-y-1.5 p-4.5" data-testid="shoko-folders">
                <p class="text-copy font-semibold text-heading">{$locale && m.config_label_shoko_folders()}</p>
                <p class="text-caption text-subtle">{$locale && m.config_hint_shoko_folders()}</p>
                {#if shokoStatus?.signed_in && !shokoStatus.import_folders?.length && !shokoStatus.import_folders_error}
                  <p class="text-caption text-subtle">{$locale && m.config_shoko_no_import_folder()}</p>
                {/if}
                {#if anyRootInShoko}
                  <p class="text-caption text-body" data-testid="shoko-roots-in">{$locale && m.config_shoko_roots_in({ folders: shokoRoots.filter((r) => r.in_shoko).map((r) => r.name).join(", ") })}</p>
                  {#if shokoStatus?.last_import_request}
                    <p class="text-caption text-body" data-testid="shoko-last-import">{$locale && m.config_shoko_last_import({ when: new Date(shokoStatus.last_import_request).toLocaleString() })}</p>
                  {/if}
                  {#if shokoStatus?.import_error}
                    <p class="text-caption text-danger">{$locale && m.config_shoko_import_error({ error: shokoStatus.import_error })}</p>
                  {/if}
                {/if}
                {#if shokoStatus?.import_folders?.length}
                  <p class="text-caption text-body">{$locale && m.config_shoko_import_folders()}</p>
                  <ul class="space-y-0.5" data-testid="shoko-import-folders">
                    {#each shokoStatus.import_folders as folder (folder.id)}
                      <li class="text-caption text-body">
                        <span class="break-all font-mono">{folder.path}</span>
                        · {$locale && shokoFolderKind(folder)}{#if folder.watched}, {$locale && m.config_shoko_folder_watched()}{/if}
                        {#if folder.app_path && trimSlash(folder.app_path) !== trimSlash(folder.path)}
                          · {$locale && m.config_shoko_folder_here()} <span class="break-all font-mono">{folder.app_path}</span>
                        {/if}
                      </li>
                    {/each}
                  </ul>
                {/if}
                {#if shokoStatus?.import_folders_error}
                  <p class="text-caption text-danger">{$locale && m.config_shoko_import_folders_error({ error: shokoStatus.import_folders_error })}</p>
                {/if}
              </div>
              <div class="space-y-2.5 p-4.5" data-testid="shoko-path-map">
                <div class="space-y-1">
                  <p class="text-copy text-body">{$locale && m.config_label_shoko_path_map()}</p>
                  <p class="text-caption text-subtle">{$locale && m.config_hint_shoko_path_map()}</p>
                </div>
                {#each config.shoko_path_map ?? [] as mapping, k (k)}
                  <div class="flex flex-col gap-2 md:flex-row md:items-end">
                    <div class="flex-1">
                      <Input id={`shoko_map_app_${k}`} label={(T && T.pathMapApp) || ""} bind:value={mapping.app} placeholder="/mnt/anime" />
                    </div>
                    <div class="flex-1">
                      <Input id={`shoko_map_shoko_${k}`} label={$locale && m.config_shoko_path_map_shoko()} bind:value={mapping.shoko} placeholder="/import" />
                    </div>
                    <Button variant="ghost" ariaLabel={(T && T.pathMapRemove) || ""} on:click={() => removeShokoPathMapping(k)}>✕</Button>
                  </div>
                {/each}
                <Button variant="ghost" on:click={addShokoPathMapping}>{T && T.pathMapAdd}</Button>
              </div>
            </div>
          {/if}

          {#if activeGroup === "client"}
            <div class="space-y-1.5 p-4.5">
              <p class="text-caption text-subtle" data-testid="client-intro">{T && T.hintClientIntro}</p>
            </div>

            <div class="p-4.5">
              <Input
                id="qbittorrent_url"
                label={(T && T.labelQBittorrentURL) || ""}
                subtitle={(T && T.hintQBittorrentURL) || ""}
                bind:value={config.qbittorrent_url}
                on:blur={() => (config.qbittorrent_url = withScheme(config.qbittorrent_url))}
                placeholder="http://127.0.0.1:8080"
              />
            </div>
            <div class="p-4.5">
              <Input
                id="qbittorrent_username"
                label={(T && T.labelQBittorrentUsername) || ""}
                bind:value={config.qbittorrent_username}
              />
            </div>
            <div class="p-4.5">
              <Input
                id="qbittorrent_password"
                type="password"
                label={(T && T.labelQBittorrentPassword) || ""}
                subtitle={(T && T.hintQBittorrentPassword) || ""}
                bind:value={config.qbittorrent_password}
              />
            </div>
            <div class="p-4.5">
              <Input
                id="qbittorrent_api_key"
                type="password"
                label={(T && T.labelQBittorrentAPIKey) || ""}
                subtitle={(T && T.hintQBittorrentAPIKey) || ""}
                bind:value={config.qbittorrent_api_key}
              />
            </div>
            <div class="p-4.5">
              <Input
                id="qbittorrent_category"
                label={(T && T.labelQBittorrentCategory) || ""}
                subtitle={(T && T.hintQBittorrentCategory) || ""}
                bind:value={config.qbittorrent_category}
              />
            </div>
            <div class="space-y-1.5 p-4.5">
              <Toggle
                id="qbittorrent_manage_settings"
                describedBy="qbittorrent_manage_settings-hint"
                bind:checked={config.qbittorrent_manage_settings}
                label={(T && T.labelQBittorrentManage) || ""}
                inline={true}
              />
              <p id="qbittorrent_manage_settings-hint" class="text-caption text-subtle">{T && T.hintQBittorrentManage}</p>
              <!-- What it applies, read-only (decisions/144): the queue from Max Concurrent Downloads (0 =
                   no limit), no ".!qB" extension, and simple disk I/O. Max Concurrent Downloads lives in
                   Downloads, next to the other download settings (UI review of 2026-11-25). The
                   disable-seeding upload limit doesn't depend on this switch, so it isn't named here. -->
              {#if config.qbittorrent_manage_settings}
                <p class="text-caption text-body" data-testid="qbittorrent-manage-summary">
                  {$locale && m.config_qbittorrent_manage_summary({ queue: (config.max_concurrent_downloads ?? 0) > 0 ? m.config_qbittorrent_queue_n({ count: config.max_concurrent_downloads ?? 0 }) : m.config_qbittorrent_queue_unlimited() })}
                  <button type="button" class="font-semibold text-accent hover:underline" on:click={() => (activeGroup = "downloads")}>{$locale && m.config_qbittorrent_manage_open_downloads()}</button>
                </p>
              {/if}
            </div>

            <div class="space-y-3 p-4.5">
              <div class="space-y-1">
                <p class="text-copy text-body">{T && T.labelQBittorrentPathMap}</p>
                <p class="text-caption text-subtle">{T && T.hintQBittorrentPathMap}</p>
              </div>
              {#each config.qbittorrent_path_map ?? [] as mapping, i (i)}
                <div class="flex flex-col gap-2 md:flex-row md:items-end">
                  <div class="flex-1">
                    <Input id={`path_map_app_${i}`} label={(T && T.pathMapApp) || ""} bind:value={mapping.app} placeholder="/mnt/anime" />
                  </div>
                  <div class="flex-1">
                    <Input id={`path_map_qbit_${i}`} label={(T && T.pathMapQBittorrent) || ""} bind:value={mapping.qbittorrent} placeholder="/downloads" />
                  </div>
                  <Button variant="ghost" ariaLabel={(T && T.pathMapRemove) || ""} on:click={() => removePathMapping(i)}>✕</Button>
                </div>
              {/each}
              <Button variant="ghost" on:click={addPathMapping}>{T && T.pathMapAdd}</Button>
            </div>

            <div class="space-y-2 p-4.5">
              <Button variant="ghost" disabled={qbitTesting} on:click={runQBitTest}>
                {qbitTesting ? (T && T.qbittorrentTesting) : (T && T.btnTestQBittorrent)}
              </Button>
              {#if qbitTestResult}
                <p class="text-caption text-body" data-testid="qbittorrent-test-result">
                  {$locale && m.config_qbittorrent_test_ok({ app: qbitTestResult.app_version, webapi: qbitTestResult.webapi_version })}
                  {#if qbitTestResult.sign_in === "api_key"}
                    {$locale && m.config_qbittorrent_test_signin_key()}
                  {:else if qbitTestResult.sign_in === "password"}
                    {$locale && m.config_qbittorrent_test_signin_password()}
                  {/if}
                  {#if qbitTestResult.library_visible && qbitTestResult.library_path}
                    {$locale && m.config_qbittorrent_test_library({ path: qbitTestResult.library_path })}
                  {/if}
                  {#if qbitTestResult.incomplete_visible && qbitTestResult.incomplete_path}
                    {$locale && m.config_qbittorrent_test_incomplete({ path: qbitTestResult.incomplete_path })}
                  {/if}
                  {#each (qbitTestResult.folders ?? []).filter((f) => f.visible) as folder (folder.name)}
                    {$locale && m.config_qbittorrent_test_folder({ name: folder.name, path: folder.path })}
                  {/each}
                  {#if qbitTestResult.queueing_enabled === false}
                    {$locale && m.config_qbittorrent_test_queue_off()}
                  {:else if qbitTestResult.queueing_enabled && (qbitTestResult.max_active_downloads ?? -1) < 0}
                    {$locale && m.config_qbittorrent_test_queue_unlimited()}
                  {:else if qbitTestResult.queueing_enabled}
                    {$locale && m.config_qbittorrent_test_queue({ count: String(qbitTestResult.max_active_downloads) })}
                  {/if}
                </p>
                {#if !config.qbittorrent_manage_settings && (qbitTestResult.disk_io_type === 0 || qbitTestResult.disk_io_type === 1)}
                  <p class="text-caption text-subtle" data-testid="qbittorrent-test-diskio">{$locale && m.config_qbittorrent_test_disk_io()}</p>
                {/if}
                {#if qbitTestResult.problem}
                  <p class="text-caption text-danger">{$locale && m.config_qbittorrent_test_problem({ problem: qbitTestResult.problem })}</p>
                {/if}
              {/if}
              {#if qbitTestError}
                <p class="text-caption text-danger" data-testid="qbittorrent-test-error">{qbitTestError}</p>
              {/if}
              </div>
          {/if}
        </div>
      </div>
    </form>
    {#if activeGroup === "logs"}
      <!-- The log viewer, under the Logs group but outside the form: its search and line count
           would submit Save on Enter, and their own validation could block it. Same columns as
           the group's card. -->
      <div class="mt-4 grid gap-3.5 md:grid-cols-[196px_1fr]">
        <div class="hidden md:block" aria-hidden="true"></div>
        <section class="flex h-[44rem] min-w-0 flex-col gap-2 md:h-[36rem]" aria-labelledby="config-log-viewer-title" data-testid="config-log-viewer">
          <h2 id="config-log-viewer-title" class="text-[14.5px] font-bold text-heading">{$locale && m.config_label_log_viewer()}</h2>
          <LogViewer />
        </section>
      </div>
    {/if}
  {/if}
</div>

<FolderPicker bind:open={pickerOpen} start={pickerStart} allowCreate={pickerCreate} on:select={(e) => pickerSet(e.detail)} />
