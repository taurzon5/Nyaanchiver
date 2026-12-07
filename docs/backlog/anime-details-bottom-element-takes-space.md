Found on 2026-12-05 while the user looked at Hell Mode after adding it from Add anime. Not
started. Delete this file when it is fixed or dropped.

## Symptom

On Hell Mode's details page (`#/status/<id>`), the user saw an element at the bottom of the page
that takes up space. This was seen on the user's own instance, where Hell Mode is tracked. AniList
has two Hell Mode entries, 185262 (12 episodes) and one with 13. It is not known which of the two
was open.

It has not been reproduced yet. The test stack (port 8095) doesn't track Hell Mode: its details
page there shows only the panels and "No episodes found". Get a screenshot from the user, or track
the anime in a scratch instance, before fixing.

## Where

From the top of `src/internal/frontend/src/routes/AnimeDetail.svelte`, the page is:

1. the header;
2. the panels: accounts, Shoko match, folder, queue, filters, OP/ED and review;
3. the episodes section, where an opened pack row shows its `TorrentFiles` list;
4. last, `AnimeReleasesPanel` (around line 1424). It lists the releases downloaded for the anime,
   one card each with name, tags and dates, and appears only when there is at least one.

Under the content, `AppShell.svelte:61` adds the page's bottom padding: `pb-24` on a phone (room
for the bottom tab bar) and `md:pb-8` from 768px up.

## What to check

- Which element it is. The likely ones:
  - the Releases panel, which repeats every release with its full name and tags under the
    episodes;
  - an opened pack's file list;
  - the phone padding.
- Whether it shows on every anime or only on Hell Mode's: a hand-added anime, a pack download, a
  long release name.
