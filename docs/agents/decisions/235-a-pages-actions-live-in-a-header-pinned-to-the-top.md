# 235. A page's actions live in a header pinned to the top of the pane, never at the bottom of the page

**Location:** `src/internal/frontend/src/components/shell/PageHeader.svelte`. It is used by every
route but Logs and the in-app browser's frame, whose own layouts already keep their controls in
view:
- Configuration: Check now and Save; Save submits the form from outside it, through the `form`
  prop of `components/ui/Button.svelte`.
- Priorities: Reset all and Save.
- Notifications: Save.
- Status: the daemon pill, Add anime, Check now, Start/Stop.
- Downloads: the speed summary.
- An anime's page: Delete, Find again, Choose/Replace, and the bulk-selection bar in the `below`
  row.
- The torrent picker: Download this.
- Report: Open issue, Download, Dismiss.
- Account: Sign out.
- Gathered: Clear. Browser: Full screen, Panel, Stop.
- Title only: Lists, Filters, Found, Blacklist, Review, Add anime.

Pinned by "Configuration's Save stays in view at the bottom of the page" (`tests/smoke/layout.spec.ts`,
1280px and 375px): Save is in the viewport after scrolling to the bottom, and the header is at the
top of the window. The title block's width floor is
[#38](038-in-a-flex-wrap-header-the-flex-1-item-gets-min-w.md)'s, now in PageHeader.

**What it looks like:** Save above the form it saves, outside the `<form>`; a header that spans
past the main column's padding with negative margins; a page's title moved into a component's
slot; the subtitle hidden on a phone once the page scrolls.

**Why it's right:** the user asked on 2026-12-07 that "the save, check and other options remain
visible on top of every pane, so there is no need to scroll to the bottom". Configuration's Save
sat under the longest group; Priorities' and Notifications' under their lists; "Download this"
under the whole candidate list.

The header's design:
- **One component** for every page, so the bar looks and behaves the same everywhere: sticky at
  `top-0`, `z-20` under the rail (`z-30`) and the dialogs.
- **An opaque `bg-window`:** a translucent one showed the text scrolling under it (Firefox
  draws no backdrop blur there).
- **Edge to edge:** it spans the main column's padding (`-mx-4 sm:-mx-6 lg:-mx-8`), so content
  scrolling under it never peeks out at the sides.
- **The border and shadow show once the window has scrolled.** It's a scroll listener, not an
  IntersectionObserver sentinel: a sentinel is one more child of the page, and pages that space
  children with `space-y-*` would push the header down by a gap.
- **On a phone, the subtitle hides once scrolled,** so the bar keeps the title and the actions:
  about 110px on Configuration and Priorities, about 200px on Status (its pill and three buttons
  wrap). The torrent picker (back link and cover) and an anime's page (breadcrumb, and the bulk bar
  while episodes are selected) are taller.
- **Configuration's Save stays a submit button** (`form="config-form"`), so Enter in a field and
  the button both go through `on:submit`, and the browser checks the `required` fields first.
  `saveConfig` doesn't depend on that: its `firstValidationError()` covers every required field
  (`requiredChecks`), which is why the leave dialog may call it directly
  ([#129](129-unsaved-changes-means-different-from-what-was.md)).

**Don't "fix" by:**
- **Putting Save back at the bottom of a page:** the reason for this entry.
- **Wrapping `PageHeader` in a box of its own** (a `<div class="mb-6">`): a sticky element sticks
  only within its parent, so it would scroll away with that box. It must be a direct child of the
  page's own container.
- **Giving the header a translucent background or a sentinel element:** see above.
- **Making Configuration's header Save an `on:click={saveConfig}`:** Enter in a field would no
  longer save the same way, and the browser's own field hints would go. A required field added to
  the form must still get its entry in `requiredChecks`, which is what the leave dialog relies on.
