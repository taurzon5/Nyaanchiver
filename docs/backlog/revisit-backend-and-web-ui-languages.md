# Revisit the backend and web UI languages once the app's structure is settled

Found on 2026-11-27 while the procurement design was being built in parallel sessions. Not
started. Delete this file when it is decided.

## What the user said

- "you don't have to keep using go, we can use other languages for backend, switch to another
  language for webui", then "should we wait till the basic structure of app is fixed". Agreed:
  **wait**. The choice is made once the structure settles, not during the rebuild.

## When

After the structural work of the
[procurement design](../superpowers/specs/2026-11-27-download-procurement-design.md) has landed:
qBittorrent only, matching and review, the sources and categories, the daily sweep and search
queue, lists and filters, the library layout settings. The natural point is the v1.0.0 UI/UX
overhaul and visual identity ([v1.0.0](../v1.0.0.md)), when the pages and the API have stopped
moving and a rewrite becomes a port.

## What to decide then

- **Web UI** (Svelte 5 + TypeScript today, built into the Go binary): keep Svelte and redesign it,
  or move to React + TypeScript (largest component ecosystem), Vue 3 + TypeScript, or pages rendered
  by the backend (HTMX). First ask what the switch should achieve: a better look and UX, a bigger
  component ecosystem, one language end to end, or a framework the user has in mind.
- **Backend** (Go today): the tuned matching, parsing and pack logic, its golden tests, the
  recorded decisions and the single-file builds for Windows, Linux, LXC and Docker argue for
  staying. Another language is worth it only if a goal needs it: one language with the web UI
  (TypeScript), or a library only another ecosystem has.
- Whatever moves, the golden set (`src/internal/daemon/testdata/golden/`) and the API contract are
  what a port must keep passing.
