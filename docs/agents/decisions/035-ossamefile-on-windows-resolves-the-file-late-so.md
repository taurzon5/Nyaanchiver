# 35. `os.SameFile` on Windows resolves the file late, so a FileInfo is not a snapshot

**Location:** the one production use is `removeLinkedSeedingCopies` in
`internal/daemon/retire_rain.go` (`daemon.RetireRain`, which removes hardlink mode's seeding copies
that are another name of a library file, [#21](021-embedded-torrent-client-hardlink-into-library.md));
pinned by `TestRemoveLinkedSeedingCopies` (`internal/daemon/retire_rain_test.go`).

**What it looks like:** nothing odd in the production code today; the rule is for whoever writes a
test or a new use of `os.SameFile` and keeps a `FileInfo` from before a file changes, expecting it
to still describe the old file.

**Why it's right:** on Linux `os.Stat` records dev+inode immediately, so a `FileInfo` is a snapshot
of the file at that instant. On Windows it is not: `saveInfoFromPath` (`os/types_windows.go`)
stores **only the path**, and `SameFile` calls `loadFileId`, which opens that path again at
comparison time. A `FileInfo` taken from a path before the file there is replaced starts pointing
at the **new** file, and `os.SameFile(staleInfo, currentInfo)` is always `true`. That is how a
test of the hardlink-mode `Librarian.Organize` (which replaced a library file of the same name)
failed only in the `test-backend-windows` job, with the production code correct; the fix kept a
second hardlink to the old file and compared against it. `Organize` and that test were removed
with hardlink mode on 2026-11-27.

`removeLinkedSeedingCopies` is correct on both platforms: it stats the released records' library
files and compares them with each file found under `<library>/.torrents`, while both paths exist
and before anything is removed; it removes only the `.torrents` name of a match and never touches
the library file whose `FileInfo` it keeps.

**Don't "fix" by:** comparing against a `FileInfo` saved before the file at that path is removed or
replaced (it only breaks on Windows — keep a second name for the old file, or compare before the
change); marking a `SameFile` test `t.Skip` on Windows (hardlinks work on NTFS, and the Windows job
is what catches this).
