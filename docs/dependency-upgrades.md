# Dependency upgrades — November 2026

Working checklist for bringing the toolchain and libraries current, split into
three tiers: **what shipped in `v2.9.0`**, **what is worth doing but waits for its
own cycle**, and **what is not worth doing**.

Audit date: **2026-11-07**. Versions below were the latest published that day.
This replaces the October 2026 checklist that lived on the
`chore/dependency-upgrades` branch (commit `b5ebff5`). That branch only held the
checklist; nothing in it was ever applied to `master`.

**IDs are stable** and match the October checklist (`G0`, `F3`, ...). Refer to
them in chat (`taking G1–G3`, `F4 is done`). Do not renumber. Claim a slice by
writing `in progress (YYYY-MM-DD)` next to it; check the box when it is on
`master`.

---

## Rules for every slice

1. One commit per slice (`G0`, `G1`, ...), so a bad slice can be reverted alone.
2. `go test ./...` after every Go slice. After a frontend slice, from
   `src/internal/frontend/`: `bun run test:unit`, `bun run test:component`,
   `bun run check`.
3. Pin the **language** version in `go.mod` and the **image / CI** version in
   the Dockerfiles and workflows in the same slice. Go embeds the stdlib in the
   binary: updating the host Go does not fix a daemon built with 1.25.
4. Before the release: `make sandbox` and check that the daemon built with the
   new toolchain starts, searches and downloads.

---

## Tier 1 — done in `v2.9.0`

G0–G4 and F1 shipped in `v2.9.0` on 2026-11-07.
Measured with rain 2.5.1 (the built-in client, since dropped for qBittorrent): when deleting a torrent's data fails, `Remove` returns the error and the
torrent stays in the session, stopped; `removeEpisodesAndLinks` only logs it and forgets the
records, so the torrent shows up as an orphan the user can delete by hand.

---

## Tier 2 — worth doing, but not in this release

Each one is a breaking major and deserves its own cycle, with a visual pass in
the sandbox. Do them right after 2.9.0, one per slice.

### C1 — GitHub Actions majors

Cheap, but it can only be validated on CI — breaking the release workflow right
when shipping is the worst moment. **First thing after 2.9.0.**

- [ ] `actions/checkout@v4` → v7, `actions/setup-go@v5` → v7 (Node 24)
- [ ] `docker/setup-buildx-action@v3`, `actions/upload-artifact@v4` /
      `download-artifact@v4` → current major
- [ ] Check whether `FORCE_JAVASCRIPT_ACTIONS_TO_NODE24` is still needed

### F2 — Vite 8 + vite-plugin-svelte 7 + Vitest 5

The three move together. Vite 8 uses Rolldown.

- [x] vite ^6 → ^8 (8.4.1), `@sveltejs/vite-plugin-svelte` ^5 → ^7 (7.3.2), vitest ^3 → ^5 (5.1.2)
- [x] Read the Vite 7 and 8 migration notes; review `vite.config.js` and `vitest.config.ts`:
      the plugin's `hot` option is gone, `vitest.config.ts` turns HMR off with `compilerOptions.hmr`
- [x] Test trio + production build (embedded in `src/internal/frontend/dist`)
- [x] `@testing-library/jest-dom` 6 → 8 came along from F5: jest-dom 8 peers `vitest >=5 <6`, and
      6's matcher types don't fit Vitest 5's two-parameter `Assertion` (`bun run check` fails). The
      setup file imports `@testing-library/jest-dom/vitest`

### F3 — Tailwind 3.4 → 4.3

CSS-first config rewrite (`bunx @tailwindcss/upgrade`). Touches `postcss.config.js`,
`src/app.css`, `src/lib/design/tokens.css`. Needs a full visual pass (desktop +
mobile) — bad timing right after the round of UI fixes going into 2.9.0.

- [x] tailwindcss ^3.4.19 → ^4.3.5 through `@tailwindcss/postcss` 4.3.5; autoprefixer dropped
      (Tailwind 4 prefixes itself). `tailwind.config.js` is gone: the theme is the `@theme` block
      in `src/app.css`, with the config's comments carried over
- [x] The upgrade tool's class renames kept (`outline-none` → `outline-hidden`, `shadow-sm` →
      `shadow-xs`, `rounded` → `rounded-sm`, `break-words` → `wrap-break-word`, arbitrary values
      to bare ones); its `app.css` rewritten by hand (it had moved `html`/`#app` into the
      utilities layer and the tooltip into `@utility`, which changes which class wins)
- [x] Tailwind 3 defaults kept in `@layer base`: bare `border` color (#e5e7eb), placeholder color
      (#9ca3af), pointer cursor on buttons. `space-y-*` keeps Tailwind 3's rule
      ([decisions/219](agents/decisions/219-the-tailwind-4-build-keeps-tailwind-3s-look-space.md));
      the opacity scale keys and their guard test left ([decisions/122](agents/decisions/122-the-tailwind-opacity-scale-is-extended-with-12-16.md), reversed)
- [x] Visual pass: every route at 1280 and 375px in both themes, plus menus, hover, focus,
      tooltip and an open toggle, against the Tailwind 3 build — the same, down to anti-aliasing
      at rounded ring corners and one Config divider a few grey levels off. Behavior change kept:
      Tailwind 4's `hover:` only applies on devices that can hover, so a tap no longer leaves a
      sticky hover on phones. Tailwind 4 needs Safari 16.4+, Chrome 111+, Firefox 128+

### F4 — svelte-spa-router 4 → 5

Svelte 5 rewrite. Touches every route (`src/App.svelte`, `src/lib/navItems.ts`,
every `push(...)` and `params` reader) and the tests that set `window.location.hash`.

- [x] svelte-spa-router ^4.0.2 → ^5.1.1. `push`/`pop`/`replace`, the `routes` object and the
      `params` prop kept their API; `App.svelte` types its routes as `RouteDefinition`;
      `navItems.ts` needed nothing (plain paths)
- [x] The `location`/`querystring` stores are gone: `lib/stores/route.svelte.ts` rebuilds them over
      the router's runes, not with `toStore`, which goes stale after a screen unmounts
      ([decisions/220](agents/decisions/220-the-route-reaches-the-screens-as-stores-read.md))
- [x] Tests that set a route before rendering use `setHash` (`tests/route.ts`): version 5 only
      learns the route from the `hashchange` event, which jsdom fires later
- [x] The unsaved-changes guard still runs ahead of the router, which now adds its listener at
      module load: capture before bubble at the target
      ([decisions/129](agents/decisions/129-unsaved-changes-means-different-from-what-was.md));
      its unit test now adds the stand-in router first
- [x] Visual pass and navigation in the sandbox (every nav item, back/forward, an anime detail
      route, the unsaved-changes prompt) in Firefox

### F5 — test DOM stack

- [x] jsdom 25 → 31 (31.0.1; was 30 in October); `@testing-library/jest-dom` went to 8 with F2.
      jsdom 31 serializes `style.width` rounded to 6 significant digits, as browsers do
- [x] The rest to their latest minor/patch: svelte 5.59.2, svelte-check 4.7.9, `@lucide/svelte`
      1.85.0, `@playwright/test` 1.65.2 (same Firefox build, 1572), `@tsconfig/svelte` 5.0.9,
      `@types/node` 25.9.12 (26 is a major: it waits), autoprefixer 10.7.1, postcss 8.5.34.
      TypeScript 6.0.3 and Paraglide 2.29.3 were already the latest of their majors

---

## Tier 3 — not worth doing (for now)

| Item | Why not |
|---|---|
| **O1** — urfave/cli v2 → v3 | Different module and API; would rewrite the whole `src/cmd/cli/`. Nothing is broken on v2.27.7 (the last v2). Revisit only if v2 starts missing something we need. |
| **O2** — TypeScript 7 | Blocked: `svelte-check@4.7.8` still declares peer `typescript: ^5 \|\| ^6`. Revisit when that peer moves. |
| Paraglide 3 | New major that came out after the October audit. Paraglide 2 works and F1 already brings it to 2.29. No gain worth a migration. |
| Svelte 6 / SvelteKit 3 | Svelte 5 is the current major; we are a Vite SPA, not SvelteKit. |

---

## When this file is done

When Tier 2 is done too, delete this file — do not leave a finished checklist as
the source of truth.
