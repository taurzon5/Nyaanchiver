# 262. A config.json that vanishes while the daemon runs is written back from the settings it last read, never from the defaults

**Location:** `internal/files/filemanager.go` — `FileManager.lastConfig` (set by `LoadConfigs` after a
successful parse and by `saveConfigsLocked` after a write), `LoadConfigs` (the `missing` branch),
`writeBackVanishedConfigLocked`. Tests: `TestConfigDeletedWhileRunningIsWrittenBackFromMemory`,
`TestConfigDeletedAfterASaveComesBackAsSaved`, `TestConfigDeletedAndFolderGoneIsAnError`
(`files/config_test.go`).

Refines [#254](254-an-unreadable-configjson-stops-the-daemon-and-is.md)'s "a missing file is
still the first run".

**What it looks like:** the file manager keeps a copy of config.json's bytes in memory, and a
`LoadConfigs` that finds the file gone writes that copy back instead of the defaults. A user who
deletes config.json while the daemon runs sees it come back, unchanged.

**Why it's right:** found in the review of 2026-12-07. Before, a missing file was always a first
run: the defaults were written and served. While the daemon runs, that is never a first run, and
the defaults cost what #254 describes for an unreadable file: every setting gone (the qBittorrent
password, the accounts, the download folders), and the default library `~/Animes`, a folder
without the library's root marker. The next connection reads it as a swapped library and clears
every record's library paths ([#34](034-a-download-folder-swap-is-detected-by-a-dual.md)).

So a missing file is a first run only before this manager has read or written one:
- **After that, the last copy comes back.** It is the file as last read (or as last saved by the
  daemon), byte for byte, so keys this version doesn't know survive too. It is written through the
  same atomic, flushed write as a save, then parsed as a read would, and a warning names the file.
- **"The last good one".** An empty or unparseable file is not copied (#254: it fails every
  reader); deleting it then brings back the last one that parsed.
- **Rather than serving the copy from memory only:** the daemon would run right, but a restart
  would find no file and write the defaults, the same damage one restart later.
- **The write fails** (the data folder is gone, or read-only): an error for every reader, as for an
  unreadable file, never the defaults. The folder is not created again.
- **A first-run daemon** whose file is deleted gets back the defaults it wrote and ran on: the
  library it already connected with, not a new one.
- **The read-only run** (`--debug-anime`) serves the copy without writing.

To start over with the default settings, stop the daemon first, or use the recovery page's
"Start fresh" ([#261](261-backups-are-one-zip-of-configjson-authjson-and.md)), which writes them
without a library. The empty-file error says "restore it from a backup, or start fresh" for that
reason; it used to say "delete it", which now brings the file back.

**A config.json deleted while the daemon is stopped** is covered by [#261](261-backups-are-one-zip-of-configjson-authjson-and.md)'s amendment: the
next start tells it from a first install by the records (state.db) next to it, and opens the
recovery page instead of writing the defaults.

**Don't "fix" by:**
- Writing the defaults when the file is missing and a copy is known: see #34 above.
- Serving the copy without writing it back: the next restart writes the defaults.
- Copying the file before it parsed: the copy would be the broken file #254 refuses.
- Recreating the data folder to write it back: a folder that vanished may be an unmounted share,
  and a config.json there would hide the real one when it comes back.

**Amendment (see [#290](290-a-library-folder-that-isnt-the-library-on-record.md)):** the next connection no longer reads such a folder as a swapped library: it is held until
the user adopts it, and nothing is cleared on its own. The rule here still holds.
