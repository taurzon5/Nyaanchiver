# A spin-off's season 2 pack matches the main series' season 2

Found on 2026-11-29 while building the WEB/BD rankings (decisions/195). Not started. Delete this file
when it is fixed or dropped.

## Symptom

For Sword Art Online II (AniList 20594), the pack list holds `[GunGirls] Sword Art Online
Alternative: Gun Gale Online Season 2 (BD Remux 1080p x264 8-bit FLAC) [Dual-Audio] | Sword Art
Online Alternative: Gun Gale Online II` (80.2 GiB), another anime. It has the same health tier and
codec as the pack that is picked; only the BD sources order (encodes before remuxes) keeps it
second. Before the families it was only kept out of first place by the codec tie (gone since
2026-12-12: an untagged name ranks as the first codec, decisions/069).
The golden case `sao-ii-roman-sequel` carries it in its note.

## Cause

Not traced. The likely cause: every query word ("sword", "art", "online", "ii") is in the name, and
Jaccard over the cut title passes for the part after `|` ("Sword Art Online Alternative: Gun Gale
Online II"). The extra words ("Alternative", "Gun Gale") don't reject it.

## What to check

- `nyaa_match.go`: the Jaccard bar and the "every query word is present" check on that name, both
  title variants (`Sword Art Online II` and the English one).
- Whether AniList's relations could reject it: Gun Gale Online is a SPIN_OFF/ALTERNATIVE of SAO, not
  the entry itself.
- Pin the fix in `sao-ii-roman-sequel`: the GunGirls pack must not be in the ranked list at all.

## Tried on 2026-12-12, reverted

Giving every second-attempt title (`altTitleCandidates`, `unmarkedCandidates`) the strict 0.8 bar
rejects GunGirls (4/7 = 0.57) and moved no golden pick, but it was reverted:
- [decisions/075](../agents/decisions/075-truncation-at-the-marker-is-the-first-attempt-of.md)'s
  "Don't fix by" refuses a bar of its own for the second attempt;
- [decisions/171](../agents/decisions/171-a-name-with-no-episode-marker-gets-a-second.md)
  measured 170 real pairs that match only through the lax bar on a "|" segment; they can't be
  replayed offline (`TestMatchReplayFlips` needs a live measurement file);
- the unsure band ([decisions/172](../agents/decisions/172-a-close-but-unsure-name-is-held-for-review.md))
  still scores every attempt with the lax bar, so names that were sure would be held for review
  and never downloaded;
- it is half the problem: Erai-raws' "Sword Art Online Alternative - Gun Gale Online II - 01"
  matches through the cut (4/7 at the lax bar), not a second title.

The narrower way left is AniList's relations: Gun Gale Online is a SPIN_OFF/ALTERNATIVE of SAO, so
a name that matches a related entry's title better than the anime's own could be rejected. It needs
the relations' titles in the matching path, measured on the replay first.

