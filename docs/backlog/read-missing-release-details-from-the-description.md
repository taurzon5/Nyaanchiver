# Read a release's missing details from its Nyaa description

Found on 2026-12-07 while the user reviewed the release-name parser (the en/dual audio fix). Not
started. Delete this file when it is fixed or dropped.

## The idea

The user asked to backlog "parsing details from description to find missing info": when a release
name leaves something out, read it from the release's Nyaa description instead of assuming it.

Today the app reads the description for **one** thing only: a release's subtitle languages, when
its name doesn't say them and a filter needs them
([decisions/216](../agents/decisions/216-a-name-that-doesnt-say-its-subtitle-languages-is.md),
`internal/nyaa/description_subs.go`). Everything else comes from the name, and what the name
doesn't say is a default, listed in `ParseRelease`'s `Assumed`:
- `source`;
- `audio_languages`, read as Japanese when the name has no audio marker, which now decides the
  ranking first ([decisions/233](../agents/decisions/233-the-audio-language-ranks-first-in-every-family.md));
- `subtitle_languages`.

## What could come from the description

Candidates, each needing measurement on real descriptions first, as 216 did:
- **Audio languages:** "Audio: Japanese, English" or "Dual Audio" in the description of a release
  whose name has no marker. A dual-audio release named without a marker ranks last today.
- **Source, resolution, codec** when the name lacks them.
- **A pack's episode range** when the name gives none (decisions/084 falls back to the file list).
- **Hardsubs**, which names rarely state.

## What to check

- Cost: each read is one Nyaa page. 216 caps the reads per search (`maxDescriptionReads`) and keeps
  each reading for the run; the same limits would apply, and the Nyaa rate limits in
  [sources.md](../agents/sources.md).
- When to read: only for a release that is a candidate and whose name leaves the field assumed,
  and only for a field that changes the pick (a ranking criterion or a filter in use).
- Which descriptions are reliable: group templates differ, and a description can list the whole
  batch's tracks or the group's usual ones rather than this release's.
- Where the reading shows: the picker already marks assumed fields; a field read from the
  description should say so too.
