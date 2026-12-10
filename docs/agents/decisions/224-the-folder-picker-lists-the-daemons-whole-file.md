# 224. The folder picker lists the daemon's whole file system without writing, and offers New folder only for the library

**Location:** `internal/api/endpoint_folders.go` — `handleFolders`, `listFolders`;
`internal/files/canwrite_unix.go` / `canwrite_windows.go` — `CanWriteDir`; `cmd/cli/folders.go`;
`frontend/src/components/FolderPicker.svelte` (`allowCreate`) and the **Browse…** buttons in
`routes/Config.svelte`. Tests: `TestFolders_ListAndCreate` and `tests/component/FolderPicker.test.ts`.

**What it looks like:**

- `GET /api/v1/folders` lists any folder of the daemon's machine, not only the configured ones.
- `writable` comes from `access(2)`, not from writing a file as `files.ProbeWritable` does.
- The picker offers **New folder** for the library and not for the incomplete folder or the
  download folders, though `POST /folders` would create either.

**Why it's right:** the user asked for a folder picker instead of typing the library's path
(2026-12-03). The folder lives on the daemon's machine, which in Docker or an LXC is the
container's, a file system the browser can't see.

- **The whole file system.** The library can be anywhere, and a picker limited to the configured
  folders couldn't pick a first one. Whoever reaches the app can already set the library, the
  incomplete folder and qBittorrent's paths to anything (behind the login of
  [#234](234-the-app-has-one-login-account-in-authjson-signed.md), but the same person; see also
  [#143](143-the-qbittorrent-password-and-api-key-come-back.md)), so folder names give nothing more away. Hidden folders are left out to keep the list readable, not as a barrier.
- **Listing writes nothing.** A probe file written into every folder the picker passes through
  would touch folders the user only looked at: network shares, other apps' folders, read-only
  mounts that log the attempt. `access(2)` answers without writing. Saving a folder picked here
  still probes for real (a library the save sets, [#285](285-a-config-save-creates-the-library-only-when-it.md)),
  which is the check that counts. On Windows, where ACLs decide and `access` says
  little, it answers "exists".
- **New folder only for the library.** The library is already created when missing
  (`ProbeWritable`'s `MkdirAll`). The incomplete folder
  ([#141](141-staged-downloads-are-copied-into-the-library-while.md)) and the download folders
  ([#154](154-several-download-roots-each-placement-records-its.md)) must already exist: a drive
  that isn't mounted leaves an empty mount point on the system disk, and creating the folder there
  would quietly fill that disk. One click in a picker is easier to get wrong than typing a path, so
  the picker doesn't offer it there. `POST /folders` and `folders create` stay for an explicit
  request.

**Don't "fix" by:**

- **Limiting the listing to the configured folders.** No first folder could be picked.
- **Writing a probe file to fill in `writable`.**
- **Offering New folder for the incomplete folder or the download folders.**
- **Listing the browser's file system with a browser file input.** It is the wrong machine.

**Amendment (see [#285](285-a-config-save-creates-the-library-only-when-it.md)):** "the library is
already created when missing" now holds for a save that sets it (a new path, or no library on
record). A library on record that is gone for good, at the same path, is no longer brought back by
saving the setting again: the library picker's New folder (or `folders create`) is the way, and it
starts a new, empty library there.
