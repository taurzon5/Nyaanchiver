# Live action from Nyaa, in a section of its own

Found on 2026-11-27 while deciding the download procurement design. Not started. Delete this file
when it is fixed or dropped.

## What the user asked

- A **live action** section of the app, separate from anime, like the planned sections for books,
  pictures and OST ([procurement design](../superpowers/specs/2026-11-27-download-procurement-design.md),
  step 1).
- **Sourced from Nyaa**: its Live Action category (`4_x`: English-translated, Idol/Promotional
  Video, Non-English-translated, Raw). Asked whether Sonarr and Radarr should handle live action
  instead (they are built for ordinary TV and movies), the user chose Nyaa: "i want live action
  sourced from nyaa, we'll build it later".
- To be built later, after the anime work in progress; it gets its own design pass with the user,
  step by step, like the procurement design.

## What to check

- **What tracks it.** AniList has no live-action entries; the list a live-action title comes from
  (TMDB, TVDB, MyDramaList, a list made in the app) decides the matching and the metadata.
- **Numbering and seasons.** Live-action dramas usually number S01E05 and rarely use absolute
  numbers: how much of the anime machinery (series axis, packs, megapacks) applies.
- **What it shares with anime.** Nyaa search and parsing, the release filters and rankings, the
  queues, qBittorrent, the library layout settings: which are reused as they are and which need a
  live-action variant.
- **Library.** Its own root or folder (`TV/` and `Movies/` for media servers), apart from anime.
