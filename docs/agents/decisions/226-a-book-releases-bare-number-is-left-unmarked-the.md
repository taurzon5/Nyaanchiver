# 226. A book release's bare number is left unmarked: the parser never guesses whether it is a volume or a chapter

**Location:** `internal/nyaa/book.go` — `ParseBookRelease`, `bookBareNumber`, the `Unmarked` field
of `BookRelease`. The golden set `internal/nyaa/testdata/book-names.json`, read by
`TestParseBookRelease_Golden`; the forms in `TestParseBookRelease_Forms`.

**What it looks like:**
- `One Piece 1150` comes out with `unmarked: ["1150"]` rather than chapter 1150.
- `Bakuman 001` and `[EHJR] Liar Liar 01 (LN)` come out the same way, though one is a chapter and
  the other a volume.
- `Dementia 21` comes out titled "Dementia" with `unmarked: ["21"]`.

A parser that leaves a number unread looks unfinished.

**Why it's right:** the measured names (the books spec, 2026-12-04) write a bare number for
both, and nothing in the name tells which:

| Name | What the file list showed |
|---|---|
| `One Piece 1150` | a chapter |
| `Bakuman 001 (Colored) (Digital) (PZG)` | chapter 1: one 55 MiB file, where a colored volume is about 160 MiB |
| `NeuN 01-49 (Digital)` | 49 chapters |
| `Tanya the Evil — Die deutsche Manga-Gesamtausgabe 01-30` | 30 volumes |
| `[EHJR] Liar Liar 01 (LN)` | volume 1 |
| `Dementia 21` | no number at all: 21 is part of the title |

Whoever reads the release next knows what the name doesn't:
- AniList says whether the title is serialized and how many volumes it has. The spec's §4 reads
  `One Piece 1201` as a chapter for that reason.
- The size per item tells a volume from a chapter.
- The AniList title says whether it ends with the number.

So the parser hands the number over as unmarked, and the caller decides.

The parser reads a bare number only when the name marks no volume and no chapter. It skips a
number at the very start (`86 Eighty-Six`). It also skips one after Season, Part, Arc, Episode,
Phase, Stage, Act, No. or `#` (`Boys Over Flowers - Season 2`). Those are the title's, and saying
so needs nothing from outside.

Three shapes give a number its kind with no word for it. Each is read from where the number sits,
and each held in every measured name that has it:

- **A bracket that holds only a range is volumes:** `Demon Slayer (01-23)`, `[LR] RAINBOW (01-22)`.
  The 382 measured names have 24 of them, 9 kept in the golden set, and every one is a volume range
  by its file list. A bracket holding a single number (`Bakuman (001)`) is not read: a range is what
  the measured names show, and one number could be either.
- **A bare range joined with `+` after the volumes is the chapters past them:**
  `One Piece v001-111 + 1134-1176`, `Elden Ring - Distant Tales Between v01 + 006-013` (2 of 2).
- **A decimal after a comma, past the volumes, is a side volume (an extra):**
  `Adachi and Shimamura v01-13, SS1-2, 99.9`, whose file is `Adachi and Shimamura 99.9.m4b` (1 of 1).

Once the name marks volumes, `Unmarked` stays empty, so a number these shapes didn't read is lost
rather than guessed.

**Don't "fix" by:**

- **Reading a bare number as a chapter** because most of them are (One Piece's weekly uploads fill
  the feed). `Liar Liar 01` and the Tanya volumes would become chapters, and a volume would then be
  judged against the chapters it "covers".
- **Reading it as a volume.** The weekly chapters would each become a new volume.
- **Telling them apart by size inside the parser.** The size isn't in the name, and the rule
  needs the title's volume count to mean anything.
- **Dropping the three shapes above** "because the parser never guesses". They read the number's
  place, not its size, and the measured names hold them every time. Without them, the chapters
  past a pack's volumes are lost: `Unmarked` is not filled when the name marks volumes.
- **Keeping the number in the title** so that `Dementia 21` reads right. Every chapter release
  would then be titled `One Piece 1150` and match no AniList title. The caller puts the number back
  when the AniList title ends with it.

**Amendment (see [#241](241-a-picked-book-pack-takes-its-files-by-volume-a.md)):** the parser still
reads a file name alone. A pack's file `Title 04.cbz` comes out unmarked, and the fixed rule reads
it as volume 4 only because the pack's name already gave the span it falls in.

**Amendment (2026-12-19):** two marked forms read live on One Piece's releases, both pinned in the
golden set and the forms:
- **A version in braces is stripped before anything is read** (`reBookVersionTag`): `{v1.0}`,
  `{2.0}`, `{r3}`. `… v012-023 … {v1.0}` read as volumes 1 and 12-23. Only braces: they hold a
  release's own tags (`{Alabasta}`, `{East Blue}`), never its volumes, while `v1.5` in a name or a
  parenthesis can be a side volume.
- **A closed list after a volume marker is every volume in it** (`reBookVolumeList`): `(Volumes 1,
  2, 3, 76, …, 82)` read as volume 1 only. Only that measured shape: single whole numbers of up to
  three digits, the list closing its bracket or ending the name. A range or a word after a comma
  stays out, as the body's third shape wants: `Kingdom v01-70, 760-780` (chapters), `Vol. 3, 10th
  Anniversary` (an edition), `v01-13, 99.9` (a side volume, `reBookCommaExtra`). A fourth marked
  shape, then, next to the three above, and as narrow as the one name it was read on.
- **A brace is the group only when nothing else names one** (`bookToken.brace`, `braceGroups` in
  `ParseBookRelease`, `TestParseBookRelease_BraceGroup`): `… (Digital) (VLT) {Alabasta} {v1.0}` read
  the arc tag `{Alabasta}` as the group, the last group-like token, and lost `(VLT)`. A parenthesis,
  a bracket after the title or a trailing tag wins, then a leading bracket (`[Grp] Title v01 {Arc}`
  reads `grp`), and only then the last brace. A release that writes everything in braces still has
  its group there: `{2021-2025} {Digital} {Coco}` reads `coco`. Don't drop braces from the group
  reading altogether: that name would have none.

**Amendment (2026-12-19, a live dry run of the book scans):** three more readings, pinned in the
golden set:
- **A chapter number must end its word** (`reBookChapter`): `(c2c)`, cover to cover, read as
  chapter 2, so `Akira (35th Anniversary Edition) (2017) (c2c)` was skipped as a chapter release.
- **An author's collection that lists its titles, and the many-series light novel packs, are
  bundles** (`reBookBundle`): `Akira Toriyama Complete Collection … [Dr. Slump, Dragon Ball, …]`
  was taken as one title into `Manga/Akira Toriyama`, 17 GiB; `Officially Translated Light Novels
  (LNs) v24.02` read its version as volume 24. Only a "complete collection" with a bracketed list,
  so `Berserk Complete Collection` stays one title.
- **What follows " + " in a title is side books** (`Extras`): `Ascendance of a Bookworm + Fanbooks
  + Royal Academy Stories + Short Stories` kept them all in its title and missed its AniList match.
  `Jujutsu Kaisen + Modulo scanlations` now reads `Jujutsu Kaisen` (Modulo is its own one-shot). A
  `+` before a number is still the chapters past the volumes (`v001-111 + 1134-1176`).
