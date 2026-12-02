# 219. The Tailwind 4 build keeps Tailwind 3's look: space-y's rule, the preflight defaults and the tooltip's layer

**Location:** `src/internal/frontend/src/app.css` — the `@utility space-y-*` block, the first
three rules of `@layer base` (border color, placeholder color, button cursor) and the `.tooltip*`
classes in `@layer components`.

**What it looks like:** leftovers of the Tailwind 3 → 4 upgrade. A custom utility that redefines a
core one, with a `:not(x-none)` that matches every element; two grey hex values outside
`tokens.css`; tooltip classes that `bunx @tailwindcss/upgrade` would turn into `@utility`.

**Why it's right:** the upgrade (dependency-upgrades F3, 2026-12-02) had to keep the look
unchanged, and most screens only render their full content with data the sandbox doesn't have, so
each Tailwind 4 change that alters pixels was undone at the source rather than screen by screen.
Checked by screenshots of every route at 1280 and 375px in both themes, plus menus, hover, focus,
tooltip and toggles, against the Tailwind 3 build: the same.

1. **`space-y-*`.** Tailwind 3 gave every child but the first a `margin-top`; Tailwind 4 gives
   every child but the last a `margin-bottom`. Both look the same only when every child is
   block-level, and about 20 `space-y` containers have an inline child: an inline `<label>` above
   a `<select>` or a hint (`AnimeQueuePicker`, `AnimeRootPicker`, six in `Config`, two in
   `Priorities`) ignores a vertical margin, so the gap under it vanishes; an inline-flex Toggle,
   Checkbox or Button between two blocks (`AddAnime`'s "Include unreleased",
   `TorrentDeleteDialog`, `SearchWindowsEditor`, several in `Config`) moves its margin inside the
   line box, and the next block sits about 3px higher (Add anime: the hint under the toggle went
   from y=208.87 to 205.75). The block restores Tailwind 3's `margin-top` with its selector and
   specificity, and zeroes Tailwind 4's `margin-bottom`: Tailwind 4 still emits its own rule (a
   custom utility with a core name adds to it, it doesn't replace it) inside `:where()`, which has
   no specificity. `:where(...):not(x-none)` (there is no `<x-none>` element) has a type
   selector's specificity: enough to beat `:where()` in any order, still below a child's own
   `mb-*`. `divide-y` changed the same way and was left on Tailwind 4's rule: the line lands in the
   same place, and restoring it would also need a `divide-<color>` override.
2. **Preflight defaults.** Tailwind 4 changed three: a bare `border` is `currentColor` (was
   gray-200, `#e5e7eb`), a placeholder is the text color at 50% (was gray-400, `#9ca3af`), and a
   button has the arrow cursor (was the pointer). The two greys are Tailwind 3's own values, not
   app colors, which is why they are hex in `app.css` and not tokens in `tokens.css`: they are
   what Tailwind 3 rendered without saying so, kept so nothing shifts.
3. **The tooltip stays plain classes in `@layer components`.** The upgrade tool rewrote it as
   `@utility tooltip`, which puts it in the utilities layer and sorts it among them, so it could
   beat a utility on the same element (`inline-flex` against its `display: inline-block`). In the
   components layer a utility wins, as in Tailwind 3.

**Don't "fix" by:**
- Deleting the `space-y-*` block "because Tailwind has `space-y`": labels touch their selects and
  inline controls shift. Dropping only its `margin-bottom: 0` rule doubles every gap. Raising that
  rule's specificity (a class, an id) overrides a child's own `mb-*`.
- Moving to Tailwind 4's `space-y` without first giving every inline child a block wrapper (or
  switching those containers to `flex flex-col gap-N`, which also stretches the children).
- Deleting the three preflight rules, or moving the two greys into `tokens.css` as if they were
  theme colors: borders without a color class turn the text color, placeholders and cursors change.
- Letting `@tailwindcss/upgrade` (or a hand edit) move the tooltip into `@utility`.
