# The codec criterion's tie makes the ranked order depend on the input order

Found on 2026-11-29 while building the WEB/BD rankings (decisions/195). Not started. Delete this file
when it is fixed or dropped.

## Symptom

Among releases of one family and health tier, which one comes first can change with the order Nyaa
returned them in, not with what they are. Seen in the golden case `sao-ii-roman-sequel`: Judas' HEVC
pack, MK-Pn8's and Netaro's untagged Hi10 packs, and KH's and GunGirls' x264 packs swapped places
when only the order before the sort changed.

## Cause

`codecCompare` (`nyaa/priorities.go`) calls two releases a tie when either name has no codec tag, so
an untagged release isn't punished (the comment there says why). The relation is then not
transitive: HEVC ties untagged, untagged ties H.264, but H.264 beats HEVC. `sort.SliceStable` with
a non-transitive comparator returns an order that depends on the input, the same trap the health
tiers avoid (the `healthTier` comment).

## What to check

- A transitive rule that still doesn't punish untagged names: for example an untagged name ranks as
  the family's first codec, or as a fixed place in the codec list ("untagged" as a token the user
  can move).
- The golden set: every case whose pick moves.
