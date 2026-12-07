<script lang="ts">
  // PageHeader: a page's title, the line under it, and its actions (Save, Check, the page's
  // buttons), pinned to the top of the pane while the page scrolls, so they're never at the bottom
  // of a long form. The `below` slot is a second, full-width row that stays pinned too (an anime's
  // bulk-selection bar). The bar spans the main column's padding, so the content scrolling under it
  // is hidden; the border and shadow show once the page has scrolled.
  //
  // It must be a direct child of the page's own (tall) container: a sticky element sticks only
  // within its parent, so wrapped in a box of its own height it would scroll away with it.
  export let title = "";
  export let subtitle = "";
  /** Shows the `below` row; a page passes the slot always and switches it here. */
  export let belowVisible = true;

  let scrolled = false;
</script>

<svelte:window on:scroll|passive={() => (scrolled = window.scrollY > 0)} />

<header
  data-testid="page-header"
  class="sticky top-0 z-20 -mx-4 -mt-3 bg-window px-4 py-3 sm:-mx-6 sm:px-6 lg:-mx-8 lg:px-8 {scrolled
    ? 'border-b border-default shadow-elevation'
    : 'border-b border-transparent'}"
>
  <!-- `min-w-[240px]` on the title block, not `min-w-0` (decisions/038): `flex-1` is flex-basis 0%,
       and a `flex-wrap` row decides line breaks by each item's hypothetical size. With a zero floor
       the title counted as ~0, a wide neighbour (Downloads' 433px speed box) never moved to the next
       line, and the subtitle broke one word per line. The floor moves the actions down instead, at
       any width, with no breakpoint. -->
  <div class="flex flex-wrap items-center gap-3">
    <div class="min-w-[240px] flex-1">
      <slot name="title">
        <h1 class="text-screen-title text-heading">{title}</h1>
      </slot>
      {#if subtitle || $$slots.subtitle}
        <!-- On a phone the pinned bar keeps only the title and the actions once the page scrolls. -->
        <p class="mt-0.5 max-w-[70ch] text-caption text-subtle {scrolled ? 'max-sm:hidden' : ''}"><slot name="subtitle">{subtitle}</slot></p>
      {/if}
    </div>
    {#if $$slots.default}
      <div class="flex flex-wrap items-center gap-2" data-testid="page-actions">
        <slot />
      </div>
    {/if}
  </div>
  {#if $$slots.below && belowVisible}
    <div class="mt-3">
      <slot name="below" />
    </div>
  {/if}
</header>
