# 122. Opacity modifiers need no scale: Tailwind 4 generates any /N, so the 12/16/28/32 keys left

**Location:** `src/internal/frontend/src/app.css` — the `@theme` colors (`--color-ok:
rgb(var(--ok-rgb))` and the like). There is **no** `--opacity-*` key and no opacity guard test.

**Reversed on 2026-12-02 (Tailwind 3 → 4, dependency-upgrades F3).** This entry used to say: the
Tailwind opacity scale is extended with 12, 16, 28 and 32. Tailwind 3 only generated an opacity
modifier whose number was a key of the opacity scale (steps of 5 by default); `bg-ok-tint/12` or
`border-neutral/28` with no matching key was silently not in the CSS, so a chip had no fill and a
solid `currentColor` border. That is how every chip, alert card and active nav item looked from
the UI redesign (#39) until 2026-11-07, when the four keys and a guard test in
`tests/unit/designTokens.consistency.test.ts` (every `/N` in `src/` had to be a key) were added.

**What it looks like now:** `bg-ok-tint/12`, `border-neutral/45`, `bg-accent-tint/6` written
freely, with nothing in the config listing those numbers.

**Why it's right:** Tailwind 4 turns any integer modifier into
a `color-mix()` of the color with `transparent` at N% — the scale no longer gates anything, so the keys
and the guard test had nothing left to guard and were deleted with `tailwind.config.js`. The tint
steps still come from `tokens.css` (7–16% fills, 22–32% borders).

**Don't "fix" by:**
- Re-adding `--opacity-12`… keys "to be safe": they do nothing for color modifiers in Tailwind 4.
- Rounding the classes to steps of 5 (`/10`, `/30`) or turning them into arbitrary values
  (`bg-ok/[.12]`): that changes the designed tints or adds noise for no gain.
