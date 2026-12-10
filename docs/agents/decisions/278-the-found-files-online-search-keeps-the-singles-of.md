# 278. The found files' online search keeps the singles of the files' own episodes, and only its packs count toward the pagination floor

**Location:** `internal/daemon/found.go` — `searchFoundAnime` (its `episodes`, `packsOnly`),
`foundFileEpisodes`, the calls in `foundStep` (a late file's episodes:
[#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)); `internal/daemon/search.go` —
`categoryFallback.packsOnly`, `countsRow`, `scopes`, `found`, the `packsOnly` branch of `run`.
Tests: `TestFoundStep_OnlineSearchOffersTheFilesOwnEpisodes`,
`TestFoundStep_TheFilesEpisodesKeepTheSearchsPages`,
`TestFoundStep_ACategoryWithOnlyTheFilesSinglesIsWalkedPast`.

**What it looks like:**
- the found files' search hands `searchAnime` episode numbers read from the names of files the
  user may have renamed, when [#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md) says names
  never decide;
- it is the check's anime search, yet three singles on page 1 don't end its descent the way they
  end the check's: only its packs count toward the floor of 3 (`enoughCandidates`);
- a category that returned singles is "nothing" for its category walk, which goes on to the next
  category, and yet those singles come back as candidates;
- a renamed file with no number in its name gets no single at all.

**Why it's right:** found on 2026-12-09 while reviewing the found files: the online search called
`searchAnime(ml.Media, nil)`, and `ScrapNyaaForAnime` keeps a single-episode row only for an
episode it is asked for, so the search offered packs alone. An old single-episode download
matched only through the stored sweeps (a day or a month of uploads) or a torrent the user named
by hand.

- **The files' own numbers, once.** `foundFileEpisodes` reads each unmatched file's name
  (`nyaa.ExtractEpisodeNumber`), the way the check passes the episodes it wants
  (`episodeNumbers(sel.toDownload)`). Still one search per anime, through the same `searchAnime`;
  the per-episode search (`searchSingleEpisode`) is not used, which would be one search per file. A
  number only picks which singles become candidates: the exact length and the piece hashes still
  decide, so a wrong number costs nothing but a candidate. A file whose name holds no number
  (renamed to `third.mkv`) still matches through a pack.
- **The same requests as with packs alone.** Counted, the singles would end the descent sooner
  (three releases of episode 3 on page 1) and stop the category walk at a category with no pack,
  so the packs on the next pages (One Piece's useful packs sit on page 3, sources.md) and in the
  next categories would never be seen: the case [#269](269-the-found-files-search-ignores-the-download-limits.md)
  guards against. `packsOnly` narrows what counts, for the floor and for the walk alike
  (`countsRow`), to packs, so the search asks Nyaa for exactly the pages and categories it asked
  for before. The singles ride along instead: a category walked past hands its sure rows to the
  result like its unsure ones (`run`). The movie search doesn't set it: its rows aren't packs.
- **Only the found files.** The check, the pickers and the debug run don't set `packsOnly` and pass
  their own episodes, as before.
- **Known limit: a set answers for 12 hours** ([#271](271-an-animes-found-file-candidates-live-in-the-found.md)).
  The singles in it are those of the files that were waiting when it was searched. A file of
  another episode that joins the anime while the set is fresh (a scan of another folder, Set
  anime) is matched against the set as it is. While the category walk goes on
  ([#279](279-the-found-files-category-walk-goes-on-while-a.md)), the next category's search asks
  for its episode too; once the walk is over (a file matched, or no category left), it shows as
  unmatched, its own singles never asked for. Nothing puts it back to waiting when the 12 hours run
  out: only Retry, or a new scan of its folder once the set is older than 12 hours, gets it a new
  search. Accepted for now: the set has the same limit for any late file, whose candidates already
  read aren't read again for it.

**Don't "fix" by:**
- passing `nil` episodes again: the old single-episode downloads never become candidates;
- searching each file's episode with `searchSingleEpisode`: one search per file instead of per
  anime, against the search queue's budget ([#191](191-the-search-queue-runs-the-online-searches-on-its.md));
- letting the singles count toward the floor or as found for the walk: the descent and the walk
  stop before packs the search used to read;
- dropping the singles of a category walked past: they are the candidates this entry is for;
- setting `packsOnly` on the movie search, or on the check's: a movie's rows would never count and
  every movie search would read all its pages and categories.

**Amendment (2026-12-09, see [#287](287-a-file-that-joins-a-fresh-candidate-set-is-read.md)):**
the known limit is gone. A file that joins the anime while its set is fresh is read against every
candidate already read, from the kept `.torrent` files. Once they are all read, each walked
category that didn't ask for its episode is searched again for it, the same one anime search with
`packsOnly`, one category per slot, before the walk goes on. The set's row holds, per category, the
episodes asked for (`asked`). A scan of the folder within the 12 hours retries its files the same
way; Retry still asks for a whole new search. Still never `searchSingleEpisode`, never one search
per file.
