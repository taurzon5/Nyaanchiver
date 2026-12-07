# 129. Unsaved changes means different from what was loaded, and a capture-phase hashchange listener vetoes the router

**Location:** `src/internal/frontend/src/lib/stores/unsavedChanges.ts` — `snapshot`,
`setUnsaved`, `installUnsavedGuard`; installed in `App.svelte`; used by `Config.svelte`,
`Priorities.svelte` (`baselines`, one per download queue, decisions/164) and `Notifications.svelte`
(`baseline`, plus `formBaseline` for the open
webhook form). Tests: `tests/unit/unsavedChanges.test.ts`, the "unsaved changes" blocks in
`tests/component/Priorities.test.ts` and `tests/component/Notifications.duplicate.test.ts`.

**What it looks like:** a JSON serializer that sorts keys and drops empty arrays, where a "dirty"
flag set on input would do; and a `hashchange` listener in the **capture** phase that calls
`stopImmediatePropagation` and rewrites the URL with `replaceState`, instead of a router guard.

**Why it's right:** the user asked that changing a field and changing it back must not warn. A
"touched" flag can't do that, so each page compares the current state with a snapshot taken after
load (after the load's own normalization, e.g. Config's legacy `anilist_username` fill-in) and
again after a successful save. The snapshot ignores what doesn't change what would be saved: key
order (Priorities' "reset" rebuilds objects from the defaults in another order) and
`undefined`/absent/`[]` (opening a webhook in the form turns a missing `anime_sources` into `[]`;
Go reads both as an empty list). Array order still counts — in Priorities it's the ranking.

svelte-spa-router has no "before leave" hook; it only listens to `hashchange` in the bubble
phase. Links, `push`, `replace` (it dispatches a synthetic `hashchange`) and the Back button all
reach it that way. A capture listener on `window` runs first: `window` is the event's target, and
at the target capture listeners run before bubble ones whatever the order they were added in
(version 5 adds its listener when its module loads, before the guard exists). So on cancel it
stops the event before the router unmounts the page (which would lose the data)
and puts the old URL back with `replaceState`, which fires no event. A query-only change on the
same route (`#/config?group=x`) is not leaving. Reload/close uses `beforeunload`, whose text the
browser ignores. The flag is a per-page set so one page unmounting can't clear another's.
Verified in Chromium in the sandbox: sidebar click, `location.hash`, Back; again with
svelte-spa-router 5 in Firefox on 2026-12-02. `tests/unit/unsavedChanges.test.ts` adds its stand-in
router before the guard, as version 5 does.

Trade-off: a cancelled push leaves a duplicate history entry for the current page (Back once more
returns to it). Accepted — the alternative, `history.back()` on cancel, can't tell a push from a
Back.

**Don't "fix" by:**
- Replacing the comparison with a dirty-on-input flag: undoing a change would still warn.
- Plain `JSON.stringify` for the snapshot: a reset or a reopened webhook reads as a change.
- Moving the listener to bubble phase: the router's listener, added earlier, runs first and the
  page is already gone when the confirm shows.
- Installing one guard per page instead of the one in `App.svelte`: capture would still run first,
  but every page with a Save button would add and remove its own listener (and a second page's
  could ask twice); the one install serves them all through the per-page dirty set.
- Saving the open webhook form as part of "dirty" only when the list changed: unconfirmed form
  edits are lost on leaving too, so they count.

**Amendment (2026-12-07, the user's request):** the question is the app's own dialog
(`components/UnsavedChangesDialog.svelte`), not `window.confirm`. It offers two buttons:
- **Save** runs every dirty page's Save, which the page gives with `setUnsaved(page, dirty, save)`,
  and leaves only when no page is dirty afterwards. A Save that fails validation or the request
  stays on the page, which shows why.
- **Exit anyway** leaves and drops the changes.

Escape or the backdrop stays on the page. Save shows only when every dirty page can save what is
dirty (`canSaveAll`): Notifications with a webhook form open gives no Save, since its Save keeps the
list and not the form's unconfirmed edits, and `setUnsaved(page, true)` without one forgets the
page's older Save.

A dialog can't answer synchronously, so the guard now always holds a leaving `hashchange`: it
stops the router, puts the old URL back, and sets `pendingLeave` to where the user was going.
Leaving afterwards is a new `hashchange`:
- after Save, nothing is dirty, so it passes;
- after Exit anyway, a one-shot `bypass` lets it through.

Reload and closing the tab still use `beforeunload`, the browser's own prompt: no page can show a
dialog there. Tests: `tests/unit/unsavedChanges.test.ts` (Exit anyway passes once, Save leaves
only when clean) and `tests/component/UnsavedChangesDialog.test.ts`.

Don't "fix" by:
- **Leaving before the Save resolves:** a failed save would lose the changes.
- **Making `bypass` stick:** the next leave from a still-dirty page would pass unasked.
