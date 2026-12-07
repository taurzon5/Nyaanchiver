# 241. A picked book pack takes its files by volume: a bare number inside the release's volumes is one, and a side volume comes along unless owned

**Location:** `internal/daemon/books_check.go` — `pickBookReleases`, `bareNumbersAreVolumes`,
`takesBookFile`, `addSideVolumes`, `addRecordSideVolumes`, `ownedBookVolumes` (its `side` result).
Tests: `TestPickBookReleases_BareNumberedFilesSkipOwnedVolumes`,
`TestPickBookReleases_SideVolumesComeAlongUnlessOwned`,
`TestOwnedBookVolumes_SideVolumesFromTheRecordsFiles`.

Amends [#232](232-a-book-titles-missing-volumes-are-picked-by-the.md) (the fixed rule's skipped files)
and applies [#226](226-a-book-releases-bare-number-is-left-unmarked-the.md) to a pack's files.

**What it looks like:**
- Inside a pack, `Title 04 (Digital).cbz` is read as volume 4, though the parser leaves that bare
  number unmarked, and #232 reads one as a volume only with AniList's count and the size.
- A pick takes `Title v00.cbz` and `Title v10.5.cbz`, which no wanted volume asks for.
- The owned side volumes are read again from each record's file names, beside the volume ranges
  the record already holds.

**Why it's right:** found in the 2026-12-07 review (U4, U14).

- **Bare-numbered files.** Many packs name their files `Title 01.cbz`. The file list's numbers were
  only checked when marked (`v01`), so a pack like that took every file, the volumes the title
  already has included: they landed again in the series folder. The pack's own name has already
  said which volumes it holds. A file's bare number inside that span (a volume 0, or a decimal
  before the next whole volume, included) is that volume, read in its context, which #226 leaves
  to the caller. When some file's number falls outside the span, the numbers may be chapters
  (`v01-03` holding `001`–`025`). None of them is then read as a volume, and the files are taken as
  before.
- **Side volumes.** AniList's count is 1 to N, so a finished title never wants volume 0 or 10.5, and
  a picked pack skipped those files. They belong to the series in Komga, and the pack is downloaded
  anyway. A side volume now comes with a pack picked for its wanted volumes. It is not searched on
  its own: a release holding only side volumes still covers nothing wanted.
- **Not twice.** A later pack holding 10.5 again must skip it, so the owned side volumes are read
  file by file. Two sources: each record's file names (the record's `volumes` are merged ranges,
  where 10 and 10.5 become 10–10.5 and 10.5 is lost), and, with `book_count_existing`, the series
  folder's marked file names. A record's bare numbers are read by the same span rule, the record's
  `volumes` being the span (`addRecordSideVolumes`): a chapter pack's `000` or `015.5` is no side
  volume, and a hand pick's bare numbers count only inside the marked volumes its record holds.
  A pick also counts the side volumes it took, for the next pick of the same search.

**Don't "fix" by:**

- **Reading every bare number in a file list as a volume**: a pack's chapter files would become
  volumes, and owned volumes would be skipped or missed by chapter number.
- **Skipping a file whose bare number the release's span doesn't explain** while taking the others:
  a pack of chapters would download partly. When the numbers don't fit, every file is taken.
- **Wanting volume 0 or a decimal volume from AniList's count**, which leaves them out: a release
  holding only side volumes would then be searched and picked on its own.
- **Reading the owned side volumes from the records' merged `volumes`**, or every bare number of a
  record's files as one.

**Amendment (see [#265](265-a-series-folders-bare-numbered-file-is-a-volume.md)):** with
`book_count_existing`, the series folder's bare-numbered files (`Title 01.cbz`) count too, owned
volumes and side volumes alike, by this span rule with AniList's volume count as the span, and each
file volume-sized.
