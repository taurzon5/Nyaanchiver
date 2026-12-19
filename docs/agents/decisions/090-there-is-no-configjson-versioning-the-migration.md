# 90. There is no `config.json` versioning: the migration checks SHAPE, in one place

**Location:** `files/filemanager.go` — `LoadConfigs` (the two legacy-field migrations, the
`episode_retry_limit` floor, the `library_mode: "hardlink"` carry-over and the empty
`qbittorrent_url` default, ~40 lines); `FileManager.LegacyTorrentClient`. Negative fact: **there
is no** `config_version` field, migration chain, or lock that blocks the app with an old config.
And the migration lives in **one** place — `api/endpoint_config.go` deliberately does not repeat
it on `PUT`. One exception: an empty `qbittorrent_url` becomes `files.DefaultQBittorrentURL`
(`http://127.0.0.1:8080`) in both `LoadConfigs` and `handleUpdateConfig`
([#159](159-direct-is-the-default-library-mode-and-an-empty.md)), because the handler validates
and applies the decoded body before anything reloads it. The handler applies it **before**
`KeepSecrets`, which compares the address with the saved one (loaded with the same default): an
empty field must read as the saved default address, not as a new server that drops the password.
Pinned by `TestSaveConfig_EmptyQBittorrentURLSavesTheDefault` (`api/endpoint_config_test.go`)
and, for the `library_mode` carry-over, `TestHardlinkConfigLoadsAsDirectWithAutoDelete`
(`files/config_test.go`).

**What it looks like:** a lack of robustness. The project is distributed (GitHub releases) and an
old-version `config.json` loading wrong is a silent failure. The natural way out looks like
numbering the format, writing a v1→v2→v3 chain and locking the app with a big warning when the
migration does not go through.

**Why it does not exist:** because the format already solves two of the three cases on its own.
`LoadConfigs` unmarshals the JSON **over `DefaultConfig()`** (`filemanager.go`), so:

| Change on `Config` | Needs a migration? |
|---|---|
| **New** field | No — the default holds, an old config loads right |
| **Removed** field | No — JSON ignores an unknown key. Unless its value meant something another field must now carry: `library_mode: "hardlink"` (removed 2026-11-27) turns `auto_delete_downloads` on, saved once, which drops the key |
| **Renamed** field | **Yes** — the only case |
| **Range made stricter** | **Yes**, when the old value would make every save fail: `episode_retry_limit` 0 → 1 (2026-11-26), in `LoadConfigs` too |

A version chain would exist to serve only the third row, which happened **twice** in the life of
the project (`anilist_username` → `anilist_usernames` and `excluded_list` → `excluded_lists`, both
in April 2026).

And the version number would be **less** reliable than the check that is there. `if
config.ExcludedList != "" && len(config.ExcludedLists) == 0` is **derived from the data**; a
`config_version` is **metadata asserting something about the data**, and `config.json` is a file
the user opens in an editor. They edit a field and the version sits still; they restore a backup
and the version comes from another moment than the shape. Then the chain runs the wrong
migration — with confidence, which is what the shape check does not do.

The lock has the opposite problem: **no `config.json` that exists today has a version field**.
Either "no version" is treated as v1, and then the lock never protects the real case, or it fires
on everyone at debut. And for a rename, migrating is never *impossible* — if you can instruct the
user on screen, you can do it.

**The precedent that closes the subject:** `save_path` (#31, amendment of 24 Aug 2026) was exactly
this question with a **worse** consequence — without migrating, the built-in client (gone since
2026-11-27) found the derived path empty and re-downloaded the entire library. The decision was to remove the migration and document a
manual step. And what locked there was not a missing version field: the operation preserves the
inode, carries `torrents.RootMarkerName` with it and there is no way to know whether the user
already moved the folder by hand. No chain makes that safe.

Which is the general ruler: a config migration is either **pure shape** (rename — 3 lines, no
version needed) or **a change with an effect outside the config** (moving data on disk — a version
does not make it safe). The framework helps in neither.

**When to revisit:** if config migration becomes frequent (3+ in a year) or if one appears whose
old→new mapping is not mechanical. Today it is 2 in ~2 years, both mechanical.

**Don't "fix" by:**
- Adding `config_version` + a chain: see above; shape already answers, and the number can lie.
- Moving the empty `qbittorrent_url` default after `KeepSecrets` in the handler, or out of
  `LoadConfigs`: either side alone makes an unchanged form read as a new server.
- Dropping the `library_mode: "hardlink"` check "because the key is gone": a former hardlink
  install would load with keep forever, lose its episode limit and stop deleting anything.
- Treating `torrent_client` as a migration: `LegacyTorrentClient` only reads it raw at boot for
  `daemon.RetireRain` ([#21](021-embedded-torrent-client-hardlink-into-library.md)); nothing rewrites it, and JSON drops it on the next save.
- Locking the app when the config looks old: every config that exists today fires that lock.
- Repeating the migration on `PUT /config` "for the old client": that is what `endpoint_config.go`
  used to do, and the comment was wrong — no CLI version sent the singular key (the old switch's
  `case "anilist_username"` set `AnilistUsernames`, the plural). A body that still sends the
  singular key is persisted and cured on the next `LoadConfigs`; the copy in the handler only
  anticipated the cure by one cycle, at the cost of two migrations to diverge.
- Taking the ~22 lines out of `LoadConfigs` "because it's been months": an empty account list is
  **not** an error state (#49 — a standalones-only install never configures an account), so a
  pre-April config would load with no accounts, without complaining, and the daemon would simply
  download nothing from a list.

**Amendment (see [#195](195-a-release-is-ranked-by-uncensored-then-resolution.md)):** a third migration, of `priorities` from one ranking to the
source families, lives in the type, `nyaa.Priorities.UnmarshalJSON`, not in `LoadConfigs`. It is
still one place: every reader of a ranking decodes through it, so `config.json`, `queues.json`, the
partial `PUT /config/priorities` and `PUT /queues/{id}/priorities` bodies and a `priorities set`
file all migrate the same way, and the PUT handlers repeat nothing. It has to run on a PUT body
because an older tab or a saved CLI dump still sends the old keys; decoding them as unknown would
drop the user's lists. That makes three migrations in 2026 (episode_retry_limit, library_mode,
priorities): the "When to revisit" count is reached; versioning is still not needed while each
migration reads a shape no new config can have.

**Amendment (see [#223](223-an-address-typed-without-a-scheme-gets-http-when.md)):** a second load-time rule is repeated on `PUT`: an address
without a scheme (qBittorrent, Shoko, a webhook) gets one, in `LoadConfigs` and in
`handleUpdateConfig`, again **before** `KeepSecrets`, for the same reason as the empty address. The
connection test applies it too. The other migrations still live only in `LoadConfigs`.

**Amendment (see [#233](233-the-audio-language-ranks-first-in-every-family.md)):** a fourth migration, of `priorities`. A family stored with no
`languages` list gets the default list and `language` first in its criteria order
(`nyaa.UpgradeLanguage`, called from `LoadConfigs`, saved once). It is still told by shape: the
list's absence, with no version field. It does not run on `PUT`. The queues' rankings live
outside `config.json` and get the same upgrade in `QueueStore.loadLocked`.

**Amendment (see [#294](294-the-book-scans-file-a-release-by-its-kitsu-title.md)):** a fourth migration in 2026, by shape and saved once: a config with
`book_scan_unmatched: false` and no `book_scan_anilist` key (rc.4's daily scan, "only AniList's
matches") gets `book_scan_anilist: true`, since AniList matching became its own setting, off by
default (`TestLoadConfigsKeepsAniListOnlyScans`).
