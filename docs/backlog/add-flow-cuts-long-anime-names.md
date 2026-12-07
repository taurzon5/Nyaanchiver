Found on 2026-12-05 while the user looked up Hell Mode in Add anime. Not started. Delete this file
when it is fixed or dropped.

The user wants the anime's full name shown in Add anime.

## Symptom

A long anime name is cut to one line ending in "…". A search for `hell mode` returns two cards that
both read `HELL MODE: The Hardcore Gamer Dominate…`. Only the meta line tells them apart (12 eps
against 13). Choosing "Download now" opens the release picker (AniList 185262), whose header is cut
the same way: `HELL MODE: The Hardcore Gamer Dominates in Another World with …`.

The full name is only in the link's hover tooltip (`title`), and a phone never shows that.

## Cause

`truncate` (one line, ellipsis) on:

- the card title: `src/internal/frontend/src/routes/AddAnime.svelte:372`
- the picker header `<h1>`: `src/internal/frontend/src/routes/TorrentPicker.svelte:485`

## What to check

- Wrap the name instead: all of it, or `line-clamp-2`/`-3` if very long names make a card too tall.
  The card grid is one column on a phone, two at `sm` and three at `xl`, and the cover is 92px
  tall. A name that wraps makes that row of cards taller.
- The link holds the name and the external-link icon. When the name wraps, the icon should stay
  after the last word rather than drop under it.
- At 375px wide, run the layout smoke test (`tests/smoke/layout.spec.ts`, see
  `docs/agents/testing.md#layout-regressions-testssmokelayoutspects`).
