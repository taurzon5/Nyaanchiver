# 285. A config save creates the library only when it sets it, and a missing folder it leaves as it is does not refuse the save

**Location:** `internal/api/endpoint_config.go` — `handleUpdateConfig`'s library probe,
`settingLibrary`, `incompleteKept`, and `validateDownloadRoots`' `libraryKept` and `saved` (the kept
download folders); `internal/files/probe.go` — `ProbeWritable` (creates), `CheckWritable(…, false)`
(never creates), `ErrLibraryMissing`'s message, `incompleteFolder` (its path checks before its
`os.Stat`); `internal/daemon/health.go` — `libraryGoneItem`. Pinned by
`TestUpdateConfig_CreatesTheLibraryOnlyWhenSettingIt` and `TestUpdateConfig_AKeptFolderMayBeMissing`
(`internal/api/config_library_test.go`).

**What it looks like:** `PUT /config` probes the library one of two ways: `ProbeWritable`, which
creates a missing folder, when the path changed or no library is on record, else `CheckWritable`
without creation, whose "missing" answer it then ignores. A save that refuses a library it can't
write to accepts one that isn't there at all.

**Why it's right:** every Configuration page save and every `config set`, of any field, is a full
`PUT /config`, and it used to run `ProbeWritable(completed_anime_path)`. With the library's drive
away, changing an unrelated setting (a webhook, the check interval) created the library under the
empty mount point, on the system disk. The next check found a folder without the library's
marker: a swap ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)), every record's
library paths cleared, and the downloads filling the system disk. #276 had accepted this as a limit
("the save is taken as the user's say-so"); the say-so is only real when the save sets the library.

- **Setting the library creates it.** A new path (compared cleaned, so a trailing slash is no
  change), or no library on record yet (`TorrentBackend.LibraryOnRecord` false: a first save, or no
  backend to ask), is the user picking that folder: `ProbeWritable` creates it and writes its probe,
  as before. A new path whose folder is on a drive that is away is still created there: the user
  named it.
- **Leaving it as it is never creates it.** The library on record is checked as the check does
  (`files.CheckWritable(…, false)`, [#276](276-a-library-on-record-that-is-missing-stops-the.md)).
- **A missing library does not refuse the save.** The drive being away is a passing state the
  settings can't fix, and the user must be able to change settings meanwhile (the qBittorrent
  address, a webhook, the books folders). The check already stops on it and told them once
  (`library_missing`); refusing every save on top of that would lock the whole Configuration page
  until the drive is back. The save goes through and the library stays missing. When the library
  is one of the Download Folders (its row, #154), that row follows the same rule
  (`validateDownloadRoots`' `libraryKept`): checked without being created, and missing it refuses
  nothing.
- **The same for the other download folders and the incomplete folder.** A Download Folder row
  whose path is one on record (`saved`, compared cleaned; a rename is no change of folder), or an
  incomplete folder at its saved path, may be missing: the save neither creates nor refuses it. One
  that is there is still checked (a folder, writable). A new or moved one must exist, as
  [#154](154-several-download-roots-each-placement-records-its.md) and
  [#141](141-staged-downloads-are-copied-into-the-library-while.md) require: the user is naming it.
  The incomplete folder's place (outside every download folder, and none inside it) is a check of
  paths, run before its `os.Stat`, so a missing kept folder still gets it. Nothing writes into a
  missing one meanwhile: a new torrent never picks it (`availableRoots`, `bookRootOrder`) and the
  poll holds the torrents already there (`guardStaging`,
  [#284](284-every-path-that-adds-a-torrent-into-the-library.md)).
- **A library that is there but can't be written to still refuses the save**: a folder that is
  mounted but read-only, or whose permissions changed, is a fault the user fixes in place, and it
  is the save's job to say so. Through `CheckWritable` the save asks `access(2)` between real probes
  ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)), as the check does. The partial saves (`PUT /config/priorities`,
  `/config/notifications`, `/config/updates` and the other parts) skip every folder check, as
  before, for the settings that have their own page.
- **The way back for a library gone for good** is creating the folder (the library picker's New
  folder, `folders create`, or by hand) or picking another path. Saving the Library Folder again
  with the same path no longer does it: a full save can't tell "picked it again" from "saved
  something else". `ErrLibraryMissing`'s message and the `library_missing` alert say so.

**Limits, accepted:**

- A Docker setup that changes `completed_anime_path` to a folder that doesn't exist yet, with an id
  on record, stops the check until the folder is created; saving the settings once no longer does
  it, since the save sees the path the entrypoint wrote as unchanged.
- A save that leaves the library as it is no longer probes it for real every time: a share its
  server made read-only (an SMB mount) passes such a save, as it passes the check, until the next
  real probe, up to 24 h (`reprobeEvery`, the ceiling #225 accepted). A save that sets the library
  still probes for real.

**Don't "fix" by:**
- Probing with `ProbeWritable` on every full save again: that is the bug.
- Refusing the save when the library, a download folder or the incomplete folder on record is
  missing: the settings would be locked for as long as the drive is away.
- Skipping the kept-folder rule for a row whose path changed: a new folder the user names must
  exist, or a typo would save a folder nothing can write to.
- Skipping the library check when the path is unchanged: an existing library that turned read-only
  would save silently, and the check would be the first to say.
- Telling the user to "save the Library Folder setting again" to get a missing library back: with
  the same path that no longer creates it.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** a save that sets a new library path also adopts that folder when it
isn't the library on record, so the next check takes it as the library (as before) instead of
holding it. "The way back for a library gone for good is creating the folder" now needs the
confirmation too: created at the same path, the folder has no marker and is held until **Use as new
library**.
