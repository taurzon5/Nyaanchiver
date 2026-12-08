# 270. A found file Shoko recognized takes its anime from Shoko, mapped back to AniList by the Shoko match's own rules

**Location:** `internal/daemon/found_shoko.go` — `shokoFoundAnime`, `shokoFilesOf`, `pathEndsWith`,
`shokoResolver` (`prepare`, `animeOf`, `episodeNumbers`, `animeAt`, `handName`); `internal/daemon/found.go` —
`StartFoundScan` (its `byShoko`), `scanFoundFolder`; `internal/shoko/client.go` —
`RecognizedFiles`; `internal/anilist/shoko_facts.go` — `AnimeOfMALIDs`; `internal/api/endpoint_found.go`
passes the Shoko service. Tests: `TestScanFoundFolder_TakesTheAnimeShokoRecognized`,
`TestScanFoundFolder_ShokoNamesNothingWhileAniListIsDown`,
`TestRecognizedFilesNamesEachFilesPathAndSeries`, `TestAnimeOfMALIDsListsEveryAnimeOfAMALID`.

**What it looks like:**
- a scan reads Shoko's whole file list once, and a file is tied to a Shoko file by its path's
  tail and its size, not by Shoko's id or a hash;
- the app maps a Shoko series to an AniList anime, the opposite of what the Shoko match does
  everywhere else, and asks AniList for anime by MAL id;
- Shoko's answer comes before the names, and a file Shoko knows can still end up with no anime;
- an anime the user set the Shoko series of by hand is never reached through the MAL ids.

**Why it's right:** the user asked on 2026-12-07: when Shoko is on and has recognized a file, it
knows its series and episode, so use that to identify the anime where the app can map Shoko's
series to an AniList id. Shoko identifies a file by its hash, through AniDB: it is right where a
renamed file's name says nothing, and it tells a second season from the first where a title match
may not.

- **Which Shoko file it is.** Shoko's file list (`GET File` with `include=XRefs` and
  `exclude=Unrecognized`, the read the newer-only sync makes, measured on 5.3.3) gives each file's
  size, its locations' paths relative to their import folder, and its series. A found file is that
  Shoko file when its path ends with one of those relative paths, at a folder boundary, and its
  size is the same to the byte. No path map is needed: the import folder's own path is whatever
  each side mounts. One request per 1,000 files, once per scan; `File/PathEndsWith` per file
  would be one per file, and its absolute paths are empty before Shoko 6
  ([#208](208-find-again-keeps-the-old-release-until-the-new-one.md)).
- **Which episode.** The series' episode list (`OwnedEpisodes`, measured) names the regular
  episode the file is linked to, one request per series. A special, a credit or a trailer is not in
  it, and only regular episodes count, as in the match
  ([#146](146-an-anilist-entry-matches-a-shoko-series-through.md)).
- **Which anime: the match's rules, read backwards.** Shoko has no AniList id; the MAL id is the
  only bridge ([#146](146-an-anilist-entry-matches-a-shoko-series-through.md)). First a match the
  user set by hand on an anime page (`AnimeSettings.Shoko`: that series, the episode after its
  offset and within the anime's count; AniList not answering for the count names nothing, since an
  unknown count would hand a later cour's episode to the earlier one). Else each MAL id of the series goes through `MatchEntry`
  with AniList's episode counts, as the anime of that MAL id would: the one matched at an offset
  that covers the episode is the anime. Frieren's episode 3 is Frieren's, not its shorts' (the
  shorts don't add up, so they are Partial). This is what the forward match already trusts, for
  any anime, followed or not.
- **Anything that doesn't add up is unknown, never a guess.** A Partial (two series listing one
  MAL id, counts that don't add up, an unknown count), two anime covering the episode, a MAL id
  AniList lists twice, a file of several series or episodes pointing at different anime, a
  special, or Shoko or AniList not answering: the file is left to its names, as before. A wrong
  anime costs a search and may record the hashes' match under the wrong anime; a missing one
  costs only the name guess.
- **A hand setting wins both ways.** An anime whose series the user set by hand (or "Not in
  Shoko") is reached only through that setting, so the MAL ids never overrule the user.
- **Only after a full read of this server.** Seeing two series list one MAL id needs every series
  Shoko has: the store's last full sync, for the URL now configured. Before it, the names decide.
- **AniList asked once per scan, not per series.** `prepare` collects every MAL id of every series
  the scan met and every hand-matched anime of them first: one query per 50 ids for each, as
  [#65](065-anilist-budget-is-spent-by-the-orphan-refresh-not.md) asks of every fetch by id. These
  are Critical (the user started the scan), so a request per series would have been a burst that
  skips the budget floor.
- **Nothing written.** The lists are read in memory during the scan. AniList's answers by MAL id
  aren't cached, the counts sit in the in-memory Shoko facts cache, and a hand-matched anime's name
  is the last check's title or the Shoko series' name, never a `GetMediaByID`: the persisted AniList
  cache doesn't grow ([#225](225-the-app-writes-to-disk-only-what-it-needs-to-run.md)). The scan's entry keeps the
  anime as before, and the hashes still decide the match
  ([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)).

**Don't "fix" by:**
- matching a found file to a Shoko file by name alone, or without its exact size;
- taking Shoko's series name to an AniList title search: titles are what this replaces;
- mapping a series by its first MAL id, or picking one of two anime that cover the episode;
- letting a MAL id reach an anime the user set the Shoko series of by hand;
- using Shoko before a full read of the configured server: a MAL id two series share would look
  like a clean match;
- caching the MAL-id answers in the persisted AniList cache.
- asking AniList per series, or per file: a big library is a burst of Critical requests.
