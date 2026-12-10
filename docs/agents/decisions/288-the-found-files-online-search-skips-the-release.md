# 288. The found files' online search skips the release ignore list, which every other search applies inside the scrape

**Location:** `internal/nyaa/categories.go` — `Scope.noIgnoreList`, `WithoutIgnoreList`, `ignores`;
`internal/nyaa/nyaa.go` — the `scope.ignores` checks in `ScrapNyaa`, `ScrapNyaaForAnime` and
`ScrapNyaaForMovie`; `internal/daemon/search.go` — `categoryFallback.noIgnoreList`, applied in
`scopes`; `internal/daemon/found.go` — `searchFoundAnime` (`fallback.noIgnoreList = true`). Test:
`TestSearchFoundAnime_ReleasesOnTheIgnoreListAreCandidates`.

**What it looks like:**
- the ignore list is shared by every queue and applied inside the scrape
  ([#164](164-download-queues-search-in-their-order-and-rank.md)), yet one search turns it off
  through its scope;
- with the Raw category on, the default list's `[raw]` still drops releases tagged `[Raw]` from
  every search but this one;
- a category whose only packs are `[Dub]` or `[Raw]` now ends the found files' walk in that slot,
  where it used to be walked past to the next category at once.

**Why it's right:** found on 2026-12-09 while reviewing the found files (open items of 2026-12-10,
item 5). The default ignore list holds `[dub]` and `[raw]` (`nyaa.DefaultPriorities`), and
`ScrapNyaaForAnime` dropped those rows before anything else, so a file downloaded from a release
tagged `[Raw]` or `[Dub]` could never become an online candidate, even with the Raw category on.
[#269](269-the-found-files-search-ignores-the-download-limits.md) already says the found files'
search ignores the download limits: they say what to download, and matching files already on disk
downloads nothing. The ignore list is one more of them: it says which releases the user never wants
downloaded, not which ones the user's files can't come from.

- **Only the found files.** `searchFoundAnime` is the one search that sets
  `categoryFallback.noIgnoreList`, which `scopes` turns into `Scope.WithoutIgnoreList` for each
  category. The check, the search queue's searches, the pickers, the debug run, the stored sweep's
  rematch and the OP/ED search keep the list, as before. The stored sweeps' rows the found files
  read (`sweepCandidates`) never went through it.
- **In the scope, not a second scrape.** #164 keeps the list inside the scrape because the scrape
  doesn't know the anime or its queue. A flag on the scope is the same kind of thing as the pack
  ceiling and the counts it already carries
  ([#197](197-the-pack-ceiling-is-a-queues-own-when-it-has-one.md),
  [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)): set by the caller, read where
  the rows are parsed. All three scrapers read it, so a scope means the same everywhere, though the found files
  use only the anime and movie searches.
- **What the walk and the pages see.** An ignore-listed pack now counts, toward the pagination floor
  and as found for the walk, like any pack of the found search
  ([#278](278-the-found-files-online-search-keeps-the-singles-of.md)). So a descent can stop a page
  sooner than it did, and a category whose only packs were ignore-listed stops the walk in that slot;
  when its torrents match none of the files, the next category is searched in a later slot
  ([#279](279-the-found-files-category-walk-goes-on-while-a.md)). Never more requests per category
  than before; at most the categories' slots, the bound #279 already has.
- **The hashes decide.** An ignore-listed release is only a candidate: it is adopted only when a
  file of exactly the user's file's length hashes right
  ([#215](215-a-file-already-on-disk-is-tied-to-its-nyaa.md)), and adopting downloads nothing.

**Don't "fix" by:**
- applying the ignore list to the found files' search again: a `[Raw]` or `[Dub]` download never
  matches;
- setting `noIgnoreList` anywhere else, or making `WithoutIgnoreList` the default: the check would
  download what the user blocked;
- calling `ShouldIgnore` directly again in `ScrapNyaa`, `ScrapNyaaForAnime` or `ScrapNyaaForMovie`
  instead of `scope.ignores`. `ScrapNyaaForOPED` takes no scope and calls it itself: right, since
  the OP/ED search keeps the list.
