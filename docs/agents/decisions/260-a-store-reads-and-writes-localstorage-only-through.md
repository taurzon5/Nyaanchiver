# 260. A store reads and writes localStorage only through a guard that never throws, and with storage blocked a preference lives in memory for the tab

**Location:** `src/internal/frontend/src/lib/utils/browserStorage.ts` (`readStored`,
`writeStored`, `removeStored`), used by `lib/stores/theme.ts` and `lib/stores/onboarding.ts`;
`theme.ts`'s system-theme listener reads the store, not storage. Test:
`tests/unit/browserStorage.test.ts`.

**What it looks like:** three one-line wrappers around `localStorage` whose only job is a
`try`/`catch`, and a theme listener that asks the store for the current choice when the value is
"right there" in storage.

**Why it's right:** the 2026-12-07 review found that with the site's storage blocked, Firefox
(`dom.storage.enabled` off, or a cookie rule that blocks the site) throws a `SecurityError` on the
first touch of `localStorage`, not just on a write. `theme.ts` and `onboarding.ts` read it while
their modules load, every screen imports them through the shell, and the throw left a blank page.
`report.ts`, `locale.ts` and `Browser.svelte` already caught it; the two stores did not.

With storage blocked nothing can be saved, so the stores keep the choice they already hold: the
theme and the first-steps marks work for the tab and are forgotten on reload. That is the most a
blocked site can offer, and it beats refusing to render.

**Don't "fix" by:**
- Calling `localStorage` directly in a store "because the `isBrowser` guard is enough": the guard
  covers server rendering, not a browser that refuses storage.
- Reading storage again in the theme's system-change listener: with storage blocked it reads
  nothing and the listener would follow the system theme against the user's choice.
- Adding a second, in-memory map inside the guard: the stores already hold the values, and two
  copies can disagree.
