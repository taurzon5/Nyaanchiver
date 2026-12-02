# 201. A field the release name doesn't state reads as the smart default then the known group's, unless the filter says otherwise

**Location:** `internal/daemon/filters.go` — `animeFilters.viewOf`, `knownGroup`, `setPasses`,
`rangePasses`; `internal/files/filters.go` — `NotStatedModes`, `KnownGroup`, `DefaultKnownGroups`,
`Filter.WhenNotStated`; config `filters_when_not_stated`, `known_groups`; the Config page's
"Filters: when the name doesn't say" and **Known groups**. Test: `TestFilters_WhenTheNameDoesntSay`.

**What it looks like:** a filter asking for Crunchyroll accepts a SubsPlease release whose name
never says CR; a filter asking for Japanese audio accepts a name with no audio marker; one asking for
WEB-DL accepts a name with no source.

**Why it's right:** measured on 2026-11-23 (669 names, the release-filters spec): resolution is in
99.7% of names, but source, codecs, audio and subtitles in only about half, and SubsPlease (30% of
the sample) states none of them. A filter that failed every unstated field would refuse most weekly
releases; one that passed them all could not tell a dub from a sub. The user chose the four modes in
a menu (decided row 2), a default in Settings and per filter, the known-groups table shipped with
SubsPlease only.

- **Smart defaults then known groups** (the default): the parser's defaults (#181: no source is
  WEB-DL, no audio marker is Japanese, no subtitle marker in English-translated is English) count as
  stated, then a known group fills a field still empty or only assumed with its fixed value.
- **Smart defaults only**: the same without the table.
- **Not stated passes**: an assumed value is unstated, and an unstated field passes; a filter only
  refuses what the name contradicts.
- **Not stated fails**: an unstated field fails any check on it.
- Softsubs are what a release with subtitle languages and no hardsub marker has, as stated as those
  languages; the `other` tags are always stated (present or not).
- The table holds no group whose output varies: ToonsHub's subtitle languages change with the
  streaming region (August measurement), so an entry would be wrong a third of the time.

**Don't "fix" by:**
- Making unstated fail by default: most weekly releases would be refused.
- Treating the smart defaults as stated in the two `not_stated` modes: those modes exist to read only
  what the name says.
- Adding a group with a varying output to the shipped table.

**Amendment (see [#216](216-a-name-that-doesnt-say-its-subtitle-languages-is.md)):** the subtitle
languages a name leaves open ("Multi-Subs", or a Non-English-translated name naming none) are read
from the release's Nyaa description when a filter reads subtitles, a few per search; what it lists
counts as stated, in every mode. An English-translated name with none stays the smart default above.
