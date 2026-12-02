# A spin-off's season 2 pack matches the main series' season 2

Found on 2026-11-29 while building the WEB/BD rankings (decisions/195). Not started. Delete this file
when it is fixed or dropped.

## Symptom

For Sword Art Online II (AniList 20594), the pack list holds `[GunGirls] Sword Art Online
Alternative: Gun Gale Online Season 2 (BD Remux 1080p x264 8-bit FLAC) [Dual-Audio] | Sword Art
Online Alternative: Gun Gale Online II` (80.2 GiB), another anime. It has the same health tier and
codec as the pack that is picked; only the BD sources order (encodes before remuxes) keeps it
second. Before the families it was only kept out of first place by the codec tie
([codec-tie-makes-the-order-depend-on-the-input.md](codec-tie-makes-the-order-depend-on-the-input.md)).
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
