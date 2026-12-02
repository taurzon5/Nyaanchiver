# 216. A name that doesn't say its subtitle languages is judged by its Nyaa description's listing, read a few at a time and kept

**Location:** `internal/nyaa/description_subs.go` — `DescriptionSubtitleLanguages` (the kept
readings, `fetchDescription`), `subtitleLanguagesInDescription` (the subtitle segments,
`descriptionCodes`); `internal/daemon/filters.go` — `animeFilters.subtitles`, `reads`,
`withReads`, `maxDescriptionReads`, `describedLanguages`, the call in `viewOf`, `withReads` in
`apply`; `internal/daemon/preview.go` — `withReads` in `filterGroups`. Tests:
`TestSubtitleLanguagesInDescription`, `TestDescriptionSubtitleLanguagesKeepsReadingsNotFailures`,
`TestFilters_ReadTheDescriptionWhenTheNameDoesntSayTheLanguages`.

**What it looks like:** a filter reads a release's subtitle languages from its name, except for
some releases, where the app opens the release's Nyaa page and greps its description. Only for a
few releases per search, only when a filter reads subtitles, and an English-translated release
whose name says nothing is never opened. A page read once is never read again in the run, and a
page that fails to load changes nothing.

**Why it's right:** a filter on subtitle language (say PT-BR) can't take most weekly releases from
the name: ToonsHub, Judas, DKB, VARYG and Ironclad write "Multi-Subs" without naming a language
(read as `en` + `multi`), and Nyaa doesn't index descriptions (`?q=Brazilian_CR` finds nothing). Their
descriptions list the languages. Measured on 2026-12-01 on four of that day's "Multi-Subs" episodes:
ToonsHub (`**Subtitles:** English, Arabic, …`), Judas (`**Subtitles**: English - French - …`),
VARYG (`` `Subtitles (9):` **English**, ASS │ … ``) and DKB (`| Subtitles | Multi-Subs : ENG(US)
ES(LA) FR PT(BR) ARA ITA GER RUS |`) all read in full: eight to twelve languages each, Portuguese
(Brazil) among them. The user asked for it on 2026-12-01 and dropped the August subtitle spec, whose
description reading this keeps, its other parts shipped differently (the `1_3` search is
[#180](180-nyaas-categories-are-a-fallback-in-a-fixed-order.md), the hard and preference modes are
filters and their tiers, [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)).

- **Only a name that doesn't say.** "Multi-Subs" (`multi`), or a Non-English-translated release
  naming no language. A name that names its languages is believed. A raw has no subtitles, and an
  English-translated name with no language, hardsub or not, is English by its category
  ([#181](181-a-releases-subtitle-defaults-follow-its-nyaa.md)): neither is read: SubsPlease and most fansubs publish no listing, and reading each of their rows
  would cost a request a release for nothing.
- **Only when a filter reads subtitles** (`subtitle_languages` or `subtitles`): nothing else uses the
  languages.
- **The listing replaces `multi`.** The name's named languages stay, the description's are added,
  `multi` goes. A description that lists none, or can't be read, leaves the name's reading, and the
  filter judges `multi` as before.
- **The subtitle segments only.** The rest of a line from its "Subtitles"/"Subs" label, and when the
  label stands alone the lines under it up to a blank line or the next "Label:". Inside a segment a
  language named alone is its subtitles, and so is a short code in capitals (`FR`, `PT(BR)`,
  `ES(LA)`), which in a name would be too risky to read. An "Audio:" line or chatter ("thanks to our
  Italian friends") is not read. A grep, not a parser: every uploader's format differs.
- **A few per search, kept for the run.** `apply` (the check, Find again, Get now, debug) fetches at
  most `maxDescriptionReads` (4) pages per judging, and the picker 4 per open (one budget for its
  packs and its above-ceiling packs), best ranked first since the
  results arrive ranked; the readings are kept in memory by Nyaa id, so each later search reads the
  next ones, and a release is read once per run. A listing doesn't change once uploaded. The
  pagination floor (`counts`) fetches nothing and uses only kept readings: it runs inside the
  scrape, page by page. A failed read is not kept (a timeout is no verdict) and the release is judged
  by its name. The page's file list is kept on the way, like any view page read
  ([#163](163-a-megapack-is-a-torrent-whose-files-map-onto-two.md)).

**Don't "fix" by:**
- Reading every row's description, or an English-translated row with no marker: hundreds of
  requests a day for pages that mostly list nothing.
- Fetching from the pagination floor: a scrape would open a page per row while it pages.
- Reading the whole description: an audio line or a credit would read as subtitles.
- Keeping a failed read as "no languages": a network blip would refuse a release for the run.
- Parsing each uploader's format: the next uploader's breaks it; the segment grep reads all four.
- Searching Nyaa for the language: it doesn't index descriptions.
