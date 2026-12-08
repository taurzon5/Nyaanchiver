# 181. A release's subtitle defaults follow its Nyaa category, and every language's subtitle markers are read

**Location:** `internal/nyaa/release.go` — `ParseRelease(name, category)`, the defaults block,
`subtitleLanguages`; `internal/nyaa/subtitle_languages.go` — `subtitleLanguageList`,
`subtitleLanguageMatcher.reads`; `internal/nyaa/categories.go` — `KnownCategory`;
`internal/daemon/releases.go` — `recordRelease`, `PickedRelease.Category`;
`internal/files/releases.go` — `ReleaseRecord.Category`; the `category` of the torrent candidates
and of the three add bodies (`POST /standalone-animes`, `POST /animes/{id}/replace`,
`POST …/episodes/{n}/replace`); the card's and the picker's category chip. Tests:
`TestParseRelease_DefaultsFollowTheCategory`, `TestSubtitleLanguages_ReadsEveryLanguage`,
`TestRecordedReleaseFollowsItsCategory`, the `AnimeReleasesPanel` and `TorrentPicker` component
tests.

**What it looks like:**
- the same name parses differently by where on Nyaa it came from: no subtitle marker is English
  subtitles in English-translated, nothing in Raw or Non-English-translated;
- in Non-English-translated a bare language name ("[Turkish]", "[Greek-Nakama]", "[ITA]") is read
  as the subtitles, anywhere else only next to "sub";
- the client sends the category back with an add, and the server keeps only a name it knows;
- a long hand-made list of languages, with some codes left out on purpose.

**Why it's right:** on 2026-11-27 the search started reading Nyaa's Raw and Non-English categories
([#180](180-nyaas-categories-are-a-fallback-in-a-fixed-order.md)), and the parser assumed English
subtitles for every release, so a raw's card said "Subs EN?". The user chose to have the parser
read every language now and to leave choosing by language to the filters (step 5 of the download
procurement spec).

- **Defaults by category.** Japanese audio and the WEB-DL source stay assumed everywhere (the
  ranking reads an empty source as WEB, [#107](107-source-ranks-finished-series-empty-source-is-web.md)).
  English subtitles are assumed only where Nyaa's category says English-translated. A raw has
  none; a non-English release's language is unknown when its name doesn't say it. `""` reads as
  English-translated: every record from before the categories came from there, and a pasted
  magnet has no category to go by.
- **Every language.** Measured on 345 Non-English names (sources.md): 91% carry a language marker,
  mostly French (VOSTFR) and Chinese (CHT/CHS, Chinese script); the parser now names 268 of them.
  On 330 raw and 420 English names it reads no language that isn't there: only real markers,
  "(Japanese Sub)" and "include JPsub" on raws, and "VOSTFR" beside Multi Subs on two English
  packs. The August spec's pt-br, es-la and fr aliases are kept as they were.
- **Bare names only in Non-English.** There a language named alone is the translation; in the
  other categories "Italian" can be a dub or a title word. A name right before "dub" or "audio"
  is the audio everywhere. The August spec's pt-br and es-la aliases stay substring markers, as
  that spec chose them, so "Spanish Dub" still reads as es-la subtitles: a known false positive.
  Asked on 2026-12-07 whether to fix it, the user chose to leave it: don't reopen it unasked.
- **Codes need "sub".** Short codes read only glued to or next to "sub" ("subITA", "GER-Sub").
  Codes that are words or tags are left out: "no" ("No Subs" is a raw), "hi" (hearing impaired),
  "fin" ("TV 01-26 Fin"), "it", "id".
- **The category comes back from the client.** The picker's row has it, and the release is
  parsed at add time from what the add carries ([#150](150-what-a-torrent-was-is-recorded-once-per-info-hash.md)).
  `KnownCategory` drops anything else, so an odd value parses as English-translated.

**Don't "fix" by:**
- Assuming English subtitles in every category: a raw would claim subtitles it doesn't have.
- Reading a bare language name in every category, or adding the left-out codes: see above.
- Letting the subtitle language decide the search or the ranking here: that is the filters' job
  (step 5); the parser only reads.
- Fetching the Nyaa page to learn a picked release's category: the picker already has it.

**Amendment (in-app browser, 2026-11-28):** a release sent from the gathered list carries its
category too. The add-on reads Nyaa's title for it ("Anime - Raw"), which `nyaaCategoryOf`
(`frontend/src/lib/domain/gathered.ts`) maps to `english`, `non-english` or `raw`; when the page gave
none, the picker keeps its search twin's category (`withGathered`). Without it a gathered raw would
be recorded as English-translated for good (decisions/150).

**Amendment (see [#216](216-a-name-that-doesnt-say-its-subtitle-languages-is.md)):** inside a release description's subtitle segment, and only
there, a language named alone and a short code in capitals (`FR`, `PT(BR)`, `ES(LA)`) are read in
every category: the segment's label already says they are subtitles. A name is still read as above.

**Amendment (see [#233](233-the-audio-language-ranks-first-in-every-family.md)):** "dubs" counts as a
dub word too, so a language named right before it is audio. The list's names and capital codes
also give the languages of an audio tag (`audioTagLanguages`), which decide the language ranking:
adding a name or a code to `subtitleLanguageList` changes how a `[DUAL GER]` tag ranks.
