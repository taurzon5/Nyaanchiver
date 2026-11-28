# 159. There is no library_mode: an old "hardlink" turns auto_delete_downloads on once, and an empty qbittorrent_url means qBittorrent's default, filled in where config comes in

**Location:** `internal/files/filemanager.go` — `LoadConfigs` (the raw `library_mode: "hardlink"`
check, saved once; the empty `qbittorrent_url` fill-in), `DefaultQBittorrentURL`, `DefaultConfig`
(`QBittorrentURL`, `QBittorrentUsername: "admin"`), `Config.LiftsEpisodeLimit`;
`internal/api/endpoint_config.go` — `handleUpdateConfig` (the same fill-in, before `KeepSecrets`);
`internal/api/endpoint_torrent_client.go` — the connection test (the same fill-in for a form sent
with an empty address); `frontend/src/routes/Config.svelte` — the fallback config and the address
placeholder. Pinned by `TestHardlinkConfigLoadsAsDirectWithAutoDelete`,
`TestSaveConfig_EmptyQBittorrentURLSavesTheDefault`,
`TestUpdateConfig_PlaceholderWithAnotherAddressIsRefused`; the golden set (`runGoldenPass`) sets
`AutoDeleteDownloads` to keep the limit it was recorded with.

**Reverses** what this entry said from 2026-11-24 to 2026-11-27: `library_mode` defaulted to
`"direct"`, an empty mode became direct at the same two entry points, and `IsDirectMode` kept the
zero value as hardlink. Hardlink mode is gone ([#21](021-embedded-torrent-client-hardlink-into-library.md)),
so the key, `LibraryMode` and `IsDirectMode` are gone too. The entry-point pattern stays, for the
qBittorrent address.

**What it looks like:** a config field that no longer exists is still read from the raw file, and
two handlers repeat a default `LoadConfigs` already applies.

**Why it's right:**

- **An old `"hardlink"` keeps its limits.** A hardlink install ran with the usual deletion rules
  and `max_episodes_per_anime`. Without the mode, those follow `auto_delete_downloads` alone
  (`LiftsEpisodeLimit` = `!auto_delete_downloads`,
  [#137](137-direct-mode-deletes-through-the-torrent-and-keep.md)), and its default `false` (keep
  forever) would turn the limit off and stop every automatic deletion on that install. So
  `LoadConfigs` reads `library_mode` raw, and `"hardlink"` turns `auto_delete_downloads` on and
  saves the config, which drops the key: it happens once
  ([#90](090-there-is-no-configjson-versioning-the-migration.md): detected by shape, no version
  field). `"direct"`, or no key, loads as it is. The only install of this repo that predates
  direct mode, the user's own, had `"hardlink"` saved.
- **An empty address is qBittorrent's own default.** qBittorrent's WebUI listens on
  `http://127.0.0.1:8080` unless told otherwise, so a new install (and the settings form, whose
  address field may be left empty with that placeholder) connects with no address typed. The user
  name defaults to qBittorrent's `admin`; only the password or API key is the user's to type.
- **Filled in where config comes in, not where it is used.** `LoadConfigs` fills it, so GET
  /config and every reader see one address. `handleUpdateConfig` fills it before `KeepSecrets`:
  that compares the address with the saved one (loaded with the default) to decide whether a masked
  password may keep its saved value, and an empty address would not match and refuse it. The
  connection test fills it for a form sent with an empty address. It is one of the load-time rules
  `PUT` repeats, the exception [#90](090-there-is-no-configjson-versioning-the-migration.md) names.

A `files.Config{}` literal has `AutoDeleteDownloads` false, so it lifts the episode limit; a test
that means the limit sets `AutoDeleteDownloads: true`, as the golden set does. `auto_delete_downloads`
keeps its default `false` for a new install, as the user chose
([#158](158-the-episode-limit-stays-one-number-with-0-as-off.md): no episode limit); with it a new
install downloads every aired episode of every anime on its lists and deletes nothing on its own,
which is what `shoko_full_packs` defaulting to on was argued from
([#149](149-a-pack-chosen-for-the-missing-episodes-records-the.md)).

**Don't "fix" by:**
- Dropping the `"hardlink"` check because the key is gone: a former hardlink install would lose
  its episode limit and its automatic deletions on the upgrade.
- Re-applying it on every load, or turning `auto_delete_downloads` on for a config without the
  key: it would override what the user set since.
- Dropping the address fill-in from `handleUpdateConfig`, or moving it after `KeepSecrets`: a form
  sent with an empty address would lose the saved password.
- Leaving the address empty in `config.json` and defaulting it only where the connection is made:
  GET /config would show an empty address the daemon doesn't use.
- Bringing back `library_mode` or a mode switch: direct is the only way torrents are written.
