# 233. The audio language ranks first in every family, dual then en then ja, and a ranking stored before it gets it once, told by its missing languages list

**Location:** `internal/nyaa/priorities.go`:
- the `language` criterion in `FamilyCriteria` and `familyCompare`;
- `FamilyRanking.Languages`, `DefaultLanguages`, `LanguageDual`/`LanguageEN`/`LanguageJA`;
- `ReleaseLanguage`, which reads `audioLanguages` in `release.go` (with `audioTagLanguages` and
  `reAudioTag` there), and `subtitleLanguageList` in `subtitle_languages.go`, whose names and
  codes give a tag's other languages;
- `UpgradeLanguage` and `storedKey`;
- each family's order in `DefaultPriorities`.

Where the upgrade runs:
- `internal/files/filemanager.go` — `LoadConfigs`, which saves once;
- `internal/files/queues.go` — `QueueStore.loadLocked`, in memory until the next `Update`.

In the web UI:
- `lib/domain/priorityLists.ts` (`FAMILY_LISTS`, `FAMILY_CRITERIA`);
- `components/PriorityListsEditor.svelte`, where `languages` is a closed set.

The golden-set harness takes the criterion out of every family (`runGoldenPass` in
`daemon/golden_test.go`).

Tests:
- `TestReleaseLanguage`, `TestLanguageCriterion`, `TestUpgradeLanguage`,
  `TestUpgradeLanguageMatchesKeysAsTheDecoderDoes`, `TestDefaultFamilyOrders`;
- `TestAudioLanguageTags` (`nyaa/release_test.go`);
- `TestLoadConfigsAddsTheLanguageCriterionOnce`, `TestQueueStore_AddsTheLanguageCriterion`;
- the Priorities component test "orders the audio languages as a closed list".

**What it looks like:**
- **Language decides before health.** A dual-audio release with 5 seeders beats SubsPlease with 900
  at the same resolution and family. A release name with no audio marker counts as `ja`, the last
  of the three.
- **Releases that list several audio tracks read as dual.** MULTi and `Dual-Audio` both count,
  unless a tag lists the languages (next point).
- **A tag that names the audio languages is read for those, not for its DUAL or Dub word.**
  `[Dub - Japanese , English , Arabic]` is dual, not an English dub. `[DUAL JPN PT-BR]` is
  Japanese and Portuguese, so it ranks as `ja`, not as dual.
- **Saved rankings get the criterion added once.** The config and every queue's ranking get
  `language` first in each family, which reorders a criteria order the user saved. After that,
  unticking the criterion sticks.
- **A PUT body is not upgraded.** A `priorities set` file from before this change, with no
  `languages`, leaves `language` out of the criteria order it sets.
- **The golden set ranks without the criterion,** even though the real default has it first.

**Why it's right:** the user asked on 2026-12-06 for "a language priority with dual, en, ja". Asked
where it goes, they picked **first** in each family: dual audio wins even when poorly seeded. The
other options were "after health", "after fansub" and "unticked". Asked about rankings saved
before it, they picked **"add it to them"** over "leave them, I tick it".

How a release name reads:
- **dual:** the release has both Japanese and English audio. That covers `Dual Audio`, `DUAL` and
  `MULTi`, which `audioLanguages` reads as ja + en (+ multi), and an audio tag that names both.
- **en:** English without Japanese, an English dub.
- **ja:** anything else. Most names carry no audio marker, and that is the Japanese original.
  Treating no marker as unknown would put those releases below every dub, since `priorityIndex`
  ranks an unknown token as the worst.

How an audio tag reads (`audioTagLanguages`, fixed on 2026-12-07 after the user asked for "the en
and dual problem" to be fixed):
- **The tag:** a `[…]` or `(…)` group with a dub, audio or DUAL word. A `[Sub - English ,
  Japanese]` list has none, so it stays subtitles.
- **What it names:** Japanese (`Japanese`, `JPN`, `JAP`), English (`English`, `ENG`), and any
  other language, which adds `multi`: the subtitle reader's language names and capital codes, plus
  Portuguese and Latin American Spanish (`PT-BR`, `Spanish`). The subtitle reader's other markers
  say subtitles (`VOSTFR`, `legendado`) and aren't read as audio. A Dual Audio or MULTi marker
  inside the tag keeps Japanese: `(English Dubbed Dual Audio)` is dual.
- **Read as before:** a tag that names no language (`[Dual Audio]`, `(2000s DUB)`), or that has a
  sub word too (`(Dual Audio, English Subs)`), where the languages can't be told apart.
- **Underscores read as spaces,** as for the other tags (`underscoresAsSpaces`): `\b` counts `_`
  as a word character, so `[Dual_Audio]` and `_DUAL_` read as nothing and a dual release ranked
  last, behind every untagged one.
- **"Dubs" is a dub word** for both readers: the plural reads as English for audio, and a language
  named right before it is audio, not subtitles
  ([#181](181-a-releases-subtitle-defaults-follow-its-nyaa.md)).
- **Measured** over the 857 release names in the test data: 8 changed. TekkenQ8's Your Name went
  from `en` to dual, the six Anitsu Dungeon Meshi episodes from dual to `ja`, and luchotaq's Cowboy
  Bebop kept dual with its languages in another order. The underscore reading, added the same day,
  changed one more: Daman's Cowboy Bebop (`[1448x1080_Blu_Ray_Dual_Audio_FLAC]`) went from `ja` to
  dual.

The three tokens are the only things the reader returns. That makes the list a closed set on the
Priorities page, like `sources`: free text would only produce inert config.

How a saved ranking is recognized, by shape ([#90](090-there-is-no-configjson-versioning-the-migration.md)):
- A family whose stored object has no `languages` list was saved before the criterion. A `null`
  list counts too: the one-time `queues.json` import decodes and re-encodes each queue, which
  writes `"languages": null`.
- Keys are read the way the decoder reads them (`storedKey`): the exact key, else one in other
  capitals. A hand-edited `"BD"` or `"Languages"` fills the ranking, so it counts as stored too.
- Every save after that writes the list, so the next load leaves the family alone. A family that
  had the criterion unticked keeps it unticked.
- **One exception: a PUT body that sends `"languages": null`.** It saves the list as null, so the
  next load treats that family as stored before the criterion. The web UI and the CLI never send a
  null (`dropNullLists`), so only a hand-written HTTP body can do it
  ([#161](161-priorities-and-notifications-save-only-their-part.md)).
- **A body that leaves `languages` out keeps the saved list.** Every PUT that writes a ranking
  decodes it over the saved one: the partial ones since #161, and the full `PUT /config` since the
  review of 2026-12-07 (`handleUpdateConfig`, pinned by
  `TestSaveConfig_KeepsTheSavedRankingABodyLeavesOut`). Before that, the full PUT decoded the body
  from zero, so a family without the key (an older CLI, a stale tab, a hand-written client) saved
  null and got `language` back first on the next load. A body without `priorities` at all keeps the
  saved ranking. The criteria order is still taken as sent.

Where the upgrade runs, and why:
- **`config.json`:** decoded over the defaults, then saved once, as the other `LoadConfigs`
  migrations are.
- **A queue's ranking:** decoded from zero, so the upgrade also fills in the default list. It stays
  in memory until the next `Update` writes every queue.
- **Never on a PUT body.** A body is the user's ranking as written. Upgrading it would put
  `language` back first every time a client sent a family without the list.

The golden set was recorded before the criterion. Its cases pin search and match, not the
language. With dual audio first, two of them moved:
- **space-mercenary:** a full-title dual-audio group took the place of Erai-raws. Erai-raws is
  found only through the search on the title cut at its comma, so the case would no longer catch a
  regression there.
- **Your Name, the movie:** the parser read TekkenQ8's dual-audio BD as an English dub then
  (fixed since, see above), and Judas's Dual-Audio release took its place.

The harness drops the criterion the same way it already pins the old 12-episode limit (#158).

**Don't "fix" by:**
- **Reading a name with no audio marker as unknown, or leaving it out:** every untagged release
  would rank below a dub.
- **Running `UpgradeLanguage` in `Priorities.UnmarshalJSON`:** every partial PUT would put
  `language` back first, so the criterion could never be unticked.
- **Telling stored data apart by `languages` being present rather than non-null:** queues
  imported from `queues.json` would never get the criterion.
- **Adding free text to the languages list:** a token the reader never returns is inert.
- **Reading DUAL as Japanese and English whatever its tag lists:** a Brazilian dual release
  (`[DUAL JPN PT-BR]`) would rank first for a user who wants English audio.
- **Reading the languages of a tag that names subtitles too:** `(Dual Audio, English Subs)` would
  lose its Japanese track and read as an English dub.
- **Putting the criterion back into the golden harness:** the two cases would stop pinning what
  they were recorded for. Language order has its own tests.
- **Moving `language` after health in the defaults:** that is not what the user chose. Changing
  where it ranks is a change to this decision.
