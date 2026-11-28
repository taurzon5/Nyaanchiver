# 26. Every verification pass probes that the library is writable, not just the config save, and a full disk passes

**Location:** `internal/daemon/verification.go` — the `files.ProbeWritable` gate right after
the incomplete-config check, which also creates a missing library folder (cause `errCauseLibraryUnwritable`, pass error `library_unwritable`), and the
`files.ProbeIncompleteFolder` gate after it; `internal/files/probe.go` — `ProbeWritable`,
`ProbeIncompleteFolder`, the `isDiskFull` case in both; `internal/api/endpoint_config.go` —
`PUT /config` probes the library and each download root with `ProbeWritable`. Pinned by
`TestProbeIncompleteFolder`, `TestIsDiskFull`, `TestPassErrorCode`.

**Reverses** what this entry said until 2026-11-27: the gate was a hardlink probe
(`Librarian.ProbePath`, a file written under `<library>/.torrents` and linked in place), because
hardlink mode needed the download folder and the library on one filesystem that supports
hardlinks. Hardlink mode is gone ([#21](021-embedded-torrent-client-hardlink-into-library.md)):
qBittorrent writes every torrent straight into the library, so the only thing left to check is
that the library can be written to. exFAT, FAT32 and SMB/NFS shares without hardlinks all work
now, and the pass error `library` (no hardlink support) is gone.

**What it looks like:** every pass writes and removes a probe file in the library, duplicating a
validation `PUT /config` already does.

**Why it's right:** the endpoint only covers configs saved through the API. `docker/entrypoint.sh`
writes `config.json` straight from environment variables, and a library can turn read-only after
the save (a remount, a permission change, a NAS share gone read-only). Without the gate the pass
would add torrents that qBittorrent can't write, and the web UI would show a healthy daemon and an
empty library. The probe aborts the pass instead of warning: downloading what can't land only
fails later, torrent by torrent. Cost: one small file written and removed per `check_interval`,
nothing next to the AniList and Nyaa requests in the same pass. The message is the one
`PUT /config` returns.

**A full disk passes.** A probe write refused because the disk is full is a reachable library:
`checkRootBudgetSpace` already refuses the downloads, and aborting the pass would skip the cleanup
that frees space ([#48](048-max-episodes-per-anime-never-limited-batches-the.md)). Every other
failure aborts. The incomplete folder's probe follows the same rule
([#141](141-staged-downloads-are-copied-into-the-library-while.md)).

**Don't "fix" by:**
- Removing the gate because "the endpoint already validates it" (it does not, for configs written
  by the entrypoint or a library that changed since).
- Downgrading it to a warning that lets the pass continue.
- Treating a full disk as unwritable: the pass that frees space would never run.
- Bringing back a hardlink probe: nothing links any more.
- Caching the result: legitimate only if the I/O ever shows up in a profile, and then it must be
  invalidated on a config change.
