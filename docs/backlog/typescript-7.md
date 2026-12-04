# TypeScript 7 for the frontend

Found on 2026-12-02 while finishing the dependency upgrades (the checklist that tracked them was
deleted when its last tier shipped). Not started. Delete this file when it is done or dropped.

## What waits

The frontend stays on TypeScript 6.0.3: `svelte-check` 4.7.9 declares the peer
`typescript: ^5 || ^6`. Move to 7 once a `svelte-check` release accepts it, then run
`bun run check`, `bun run test:unit` and `bun run test:component` from `src/internal/frontend/`.

## Not worth doing

Looked at in the same audit and left alone: Paraglide 3 (2.29 works, nothing to gain) and
Svelte 6 / SvelteKit 3 (Svelte 5 is current; the app is a Vite SPA, not SvelteKit). `@types/node`
26 is a major and can come with the next Node bump.
