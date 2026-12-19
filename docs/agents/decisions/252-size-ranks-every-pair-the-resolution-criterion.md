# 252. Size ranks every pair the resolution criterion ties, whatever their resolution strings

**Location:** `internal/nyaa/priorities.go` — `sizeCompare`, reached from `compareReleases` after
`resCompare`. Pinned by `TestSize_RanksEveryPairTheResolutionTies` (`src/tests/unit/priorities_test.go`).

**What it looks like:** the size criterion compares two releases' sizes without looking at their
resolutions, so a 720p could seem to lose to a smaller 480p on size.

**Why it's right:** it can't happen. Resolution compares every release before the family criteria
([#195](195-a-release-is-ranked-by-uncensored-then-resolution.md)), so two releases reaching size
already rank the same on resolution. The check `sizeCompare` used to make, "only between two equal
resolution strings", came from when resolution could come after size in the user's order, and it
had become a bug: resolutions the list ranks alike are not one string. An unread resolution (`""`)
and an unlisted one (`540p`) both rank last; the two `""` releases compared sizes while each mixed
pair tied, which is not transitive, and `sort.SliceStable` then picked by input order (review of
2026-12-07, M14). Comparing every pair that reaches it is a plain order on size.

The other way out, sizes compared only between resolutions the list ranks, would also be
transitive, but it would quietly turn the size criterion off for every release whose resolution
isn't read: a rule the Priorities screen shows nowhere. An unread resolution is already ranked by
`resCompare`; size judges size only.

**An unread size comes last on size.** `parseSize` gives `0` for a size it couldn't read
([#54](054-seeders-floor-unreadable-seeders-are-discarded.md)), and as a number that is the
smallest: the unknown release won the criterion, and with the string check gone it would win it
against far more releases. It can't be shown smaller, so it ranks after every read size, and two
unread sizes tie. A tie with everything would not be transitive, which is why
[#69](069-codec-now-applies-to-episodes-and-a-name-with-no.md)'s untagged codec stopped being one
(it ranks as the first codec since 2026-12-12).
It only decides among releases every earlier criterion ties, and it is still a candidate.

**Don't "fix" by:**
- comparing the resolution strings again "so sizes of different resolutions aren't compared":
  `resCompare` already keeps them apart, and the string check is what broke the order;
- moving resolution into the family criteria, after size: it ranks first for every release
  (#195);
- letting an unread size (`0`) tie every release "so it isn't punished": the order breaks again.
