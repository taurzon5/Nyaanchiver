# 273. Configuration's log viewer sits outside the settings form, under the Logs group's card

**Location:** `src/internal/frontend/src/routes/Config.svelte` — the `{#if activeGroup === "logs"}`
block after `</form>` (`data-testid="config-log-viewer"`), in a grid with the same two columns as
the group's card; `components/LogViewer.svelte`, shared with `routes/Logs.svelte`. Test:
`the Logs group shows the log viewer, and Enter in its search saves nothing`
(`tests/smoke/config.spec.ts`).

**What it looks like:** every other part of a group is inside the group's card, in `#config-form`.
The viewer is a second block below the form, with an empty first column on desktop so it lines up
with the card. It looks like it was left out of the card by mistake.

**Why it's right:** the user asked on 2026-12-09 for the log download and a viewer, live and old,
inside Configuration. The viewer has a search box, a line count (`min`/`max`/`step`) and buttons.
Inside the form:
- **Enter in the search box would save the settings.** A text field's Enter submits its form, and
  the page's Save (`form="config-form"`, in the pinned header) is that form's submit button. So
  searching the log would send `PUT /config` with whatever the user was halfway through editing.
- **The line count's validation would block Save.** The browser checks every field of a form before
  submitting it. A count like 150, off the 100 step, would stop Save with a bubble pointing at the
  viewer, in a group the user may not have open.

Outside the form, the viewer is a page of its own that happens to sit there. The unsaved-changes
guard never saw it anyway: it compares `configSnapshot(config)`, and the viewer's state isn't config
([#129](129-unsaved-changes-means-different-from-what-was.md)).

**Don't "fix" by:**
- moving the viewer into the card or anywhere in `#config-form`: Enter in its search box saves the
  settings, and its line count can block Save;
- stopping Enter with a `keydown` handler instead: the line count's validation still runs on
  every Save;
- giving the viewer its own `form` attribute to take its fields out of the form: a field whose
  `form` names no form still sits in a `<form>` in the markup, which reads as a bug to the next
  reader. Its own place is clearer.
