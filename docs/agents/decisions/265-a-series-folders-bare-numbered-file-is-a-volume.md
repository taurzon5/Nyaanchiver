# 265. A series folder's bare-numbered file is a volume only when every bare number fits AniList's volume count and the file is volume-sized

**Location:** `internal/daemon/books_check.go` — `ownedBookVolumes` (with `book_count_existing`),
`seriesFolderBareVolumes`, `volumeSized` (shared with `volumeFits`), `bareNumbersAreVolumes`
(shared with the pack's files). Test: `TestOwnedBookVolumes_BareNumberedFilesInTheSeriesFolder`.

Applies [#226](226-a-book-releases-bare-number-is-left-unmarked-the.md) to the files already on disk,
by the span rule of [#241](241-a-picked-book-pack-takes-its-files-by-volume-a.md).

**What it looks like:**
- `Title 01.cbz` in the series folder counts as volume 1 for a finished title, but not for a title
  AniList gives no volume count, not when the file is 5 MiB, and not when the folder also holds
  `Title 030.cbz` for a 12-volume title.
- One out-of-range file stops every bare-numbered file from counting, in all the title's series
  folders at once (in each books folder, the kind's subfolder and straight in it, and its
  placement's: [#295](295-books-folders-are-set-apart-from-anime-each-taking.md)): they are judged
  together, as one title's files.

**Why it's right:** found in the 2026-12-07 review. With `book_count_existing`, only marked names
(`v01`) were read, so a Komga library named `Title 01.cbz`, the way many packs name their files, was
downloaded again volume by volume. A bare number can be a chapter as well (#226), and the folder
has no release name to give a span, as a pack's has. AniList's volume count is the span the title
does have: the same count, and the same size floor, that the user chose on 2026-12-05 for reading a
release name's bare number as a volume (`volumeFits`).

- **Every number in the span, or none.** A folder of chapters runs past the volume count (a
  12-volume title has some 100 chapters), and then no bare number is read as a volume, as for a pack
  whose numbers fall outside its volumes. A side volume (0, or a decimal before the next whole
  one) is within the span.
- **Volume-sized.** A manga volume is at least 20 MiB a volume, a light novel's at most 60, per
  file. It catches a folder of a few early chapters, which stays inside the count.
- **No count, no volume.** A running title has no volume count on AniList, so its bare-numbered
  files don't count.

The trade-off is the safe side for the user's data: when unsure, a volume is downloaded again
rather than skipped. A duplicate in the folder is seen and removed. A volume read as owned from a
chapter's number is never downloaded, and nothing says so. What stays unsolved: a running title's
`Title 01.cbz` is downloaded again, and so is a folder of chapters 1–5 large enough to pass for
volumes, inside the count.

**Don't "fix" by:**
- **Reading every bare number as a volume**: a folder of chapters would mark volumes owned, and they
  would never download.
- **Using the offered releases' volumes as the span of a running title**: what Nyaa offers today is
  no count of what the title has, and chapters 1–5 fit any span that starts at 1.
- **Counting the files inside the span and ignoring the rest**: a number past the count is the sign
  the numbers are chapters, which is the case this guards against.

**Amendment (see [#226](226-a-book-releases-bare-number-is-left-unmarked-the.md)):** a file marked as one
chapter of a volume (`Vol.01 Ch.003.cbz`) doesn't count as that volume either. A folder with every
chapter of a volume, one file each, doesn't count as the volume: nothing says how many it has. The
volume downloads once more, and its record counts from then on.
