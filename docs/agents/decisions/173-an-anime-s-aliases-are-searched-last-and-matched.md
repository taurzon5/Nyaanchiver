# 173. An anime's aliases are searched after every other title and matched like its titles

**Location:** `files.AnimeSettings.Aliases` (`Alias`, `MatchAliases`, `AddAlias`, `RemoveAlias`);
`internal/daemon/search.go` — `defaultNyaaSearcherFor`, `matchNames`, `withAliasVariants` (the alias
variants of `searchNyaaWithVariants` and the pickers: an alias that equals a title but for case is
matched, not searched again, since Nyaa's search ignores case, #76); `verification.go` and `debug.go` build each anime's searcher with them;
the pickers get them from their handlers (`preview.go`, `previewSearchWithVariants`) and the manual
episode download loads them; `review.go` (`AcceptHeld` learns one, `AnimeAliases`); the anime page's names field in
`components/AnimeReviewPanel.svelte` and the Settings > Search switch (`typed_aliases`). Pinned by
`TestSearchNyaaWithVariants_AliasMatchesOutright` and `TestAcceptHeld_DownloadsAndLearnsAlias`.

**What it looks like:** an anime keeps extra names in its settings. Accepting a held release adds its
title (decisions/172) as a **learned** alias; the anime's page and `animes aliases add` add **typed**
ones while `typed_aliases` is on. An alias is a search title of its own, after every other variant,
and a title a row is matched against (a sure match on one downloads).

**Why it's right:** the procurement design, step 3: "Accepting downloads it and keeps its name as an
alias of that anime, so the next one matches outright", and "typed aliases are an option, off by
default". Some anime are released under a name no AniList title carries: "Shion no Ou" for AniList's
"Shion no Ou: The Flowers of Hard Blood", "Glass Fleet (Garasu no Kantai)" for "Glass no Kantai: La
legende du vent de l'univers" (measured on 2026-11-27, decisions/171).

- **Searched last:** after the native title (#170). Every variant is searched (#76), so an alias
  search runs on every pass, and its rows are ranked with the others.
- **Typed ones count only while the option is on;** learned ones always do. Turning the option off
  keeps the typed names stored, unused.
- **Kept as typed or learned, not as tokens:** the anime's page shows them as names, and the matcher
  tokenizes them like a title.

**Don't "fix" by:** dropping aliases from the search (a release named only by an alias is never
brought back by a title search, as Nyaa returns names holding every searched word), or matching
against the tokens of a whole release name (the episode, the tags and the group come along).
