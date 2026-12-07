# 171. A name with no episode marker gets a second attempt of its own, and old release tags are no title words

**Location:** `internal/nyaa/nyaa_match.go` — `secondAttemptCandidates`, `unmarkedCandidates`,
`reCurlyGroup`, the old-release entries of `titleTechnicalTokens`, `reMatchVersion`,
`reMatchFrameSize`, `reCodecSplit`/`reBitSplit` in `titleWords` (behind `titleTokens`). Pinned by
`TestTitleMatchesQuery_OldUnmarkedReleases` (`src/tests/unit/nyaa_test.go`); measured with
`TestMatchReplayFlips` (`live_match_measure_test.go`).

**What it looks like:** #75's second attempt (one alternative title at a time) used to run only
after a marker. A name with **no** marker now gets one too: each of its `|` segments (tag-only
`(…)`/`{…}` groups left out first) and each group that holds title words, on its own. And DVD-era tags (`dvd`, `dvdrip`, `r2dvd`, `bd`, `bdmv`, `mkv`/`mp4`/`avi`, `hd`,
`seasons`, `v2`, `1024x576`) stop counting as title words, with "H.264", "x 265" and "10-bit" glued
into the one word the list already knew.

**Why it's right:** old anime looked dead on Nyaa while Nyaa had them alive. The TokyoTosho session
measured 65 old or niche titles on 2026-11-27: 14 had no candidate at 3+ seeders in
`ScrapNyaaForAnime`, and 12 of those had a live English-translated release the matcher rejected —
"[G_P] Blue Gender (Dual Audio, H.264)" (90 seeders: the split "h" was a title word),
"[BBT-RMX] Shingetsutan Tsukihime | Lunar Legend Tsukihime (DVD x264 10-bit …)" (35: no marker, so
the `|` title was never tried), "[Xanth]_Gilgamesh_DVDrip_x264_AAC" (23), "[Judas] Mahoromatic
(Automatic Maiden) (Seasons 1-2 + OVA) …" (49). Whole-series releases are exactly the names that
carry no episode marker, so the cut of #18 had nothing to cut and #75 never ran for them.

- **Two halves, two guarantees.** The unmarked candidates are a second attempt: they run only
  after the cut name failed, so a name that matched before matches the same way (#75's rule). The
  tag list is not: it is in `titleTokens`, so it changes the first attempt and the **query's** own
  words too (a title holding "HD", "BD", "DVD", "Seasons" or "v2" loses that word, and a 4-word
  title of that kind drops to the 0.8 bar of a 3-word one). What backs that half is the replay
  below, not #75.
- **Measured, nothing lost:** replaying the 2,700 live names of decisions/170's measurement (20
  anime, every (name, title) pair), 170 pairs went from rejected to matched (117 names) and
  **none** went the other way. The gains are BD packs and remuxes ("[Fussoir] Cowboy Bebop (BD 1080p)", "[ReinForce]
  Sousou no Frieren (BDRip 1920x1080 x264 FLAC)"), underscore episodes ("[Narutoverse]_NARUTO_
  Shippuden_293_[720p].mkv") and names that join both titles with a bar ("[MTBB] Your Name. (1080p
  BD) | Kimi no Na wa."). Of 197 near misses labeled by hand the same day, 29 right
  ones now match outright.
- **A group with title words stays in the name.** Dropping every group would turn "Kimetsu no
  Yaiba (Hashira Geiko-hen)" (a later arc) into a bare "Kimetsu no Yaiba"; only groups whose words
  are all tags go, the others are candidates of their own.

**Accepted trade-off:** what came along is mostly what other filters catch: movies under a series
title ("[Anime Time] Naruto Movie Collection (Naruto + Naruto Shippuden)", the movie markers drop
it on the series path), and, for a **movie** entry, its extras: "[Mori] Kimi no Na Wa (Your Name)
PV 1", a Suntory commercial ("… × Kimi no Na wa. Collab CM | …", a 4-word romaji passes the lax 0.4
bar of a long title, #18), a making-of. They join the movie's candidates behind the BD releases.

**Not fixed here:** "[Ureshii] Strait Jacket OVA [Vorbis-H.264]" (704 MiB, 3-episode OVA) matches
now, but has no number and is under `minUnlabeledPackBytes` (1 GiB), so it is still neither an
episode nor a pack: that floor is the pack path's, not the title match's. "Shion no Ou" and "Glass
Fleet (Garasu no Kantai)" still miss: AniList's titles carry a subtitle the releases don't ("Shion
no Ou: The Flowers of Hard Blood"); that is what aliases are for.

**Don't "fix" by:**
- Dropping every `(…)` group of an unmarked name: the arc case above.
- Running the unmarked candidates first: a name that matched on its whole text would be re-judged on
  a fragment.
- Adding "h", "bit" or "x" to `titleTechnicalTokens` instead of gluing the tag: "x" is a title word
  ("Sonic X", #166).
