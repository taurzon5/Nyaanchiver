<script lang="ts">
  // SectionSwitcher: Anime | Books, at the top right of every page (the books spec, section 1). It
  // swaps the navigation's pages for the section's own (lib/stores/section.ts) and opens the
  // section's home. Downloads, Settings and the More menu are shared, so staying on them keeps the
  // page and only swaps the navigation.
  import { push } from 'svelte-spa-router'
  import * as m from '../../lib/i18n/messages.js'
  import { locale } from '../../lib/stores/locale.js'
  import { section, sectionHome, sectionOfPath, type Section } from '../../lib/stores/section.js'

  export let currentPath = ''

  $: options = $locale && [
    { id: 'anime' as Section, label: m.section_anime() },
    { id: 'books' as Section, label: m.section_books() },
  ]

  function choose(s: Section) {
    if (s === $section && sectionOfPath(currentPath) !== null) return
    section.set(s)
    // A shared page (Downloads, Settings) stays; a page of the other section goes to this one's home.
    if (sectionOfPath(currentPath) !== null) push(sectionHome(s))
  }
</script>

<div role="group" aria-label={($locale && m.section_switcher_label()) || ''} class="inline-flex rounded-full border border-default bg-card p-0.5" data-testid="section-switcher">
  {#each options || [] as option (option.id)}
    <button
      type="button"
      aria-pressed={$section === option.id}
      on:click={() => choose(option.id)}
      class="rounded-full px-3 py-1 text-caption font-semibold transition-colors {$section === option.id
        ? 'bg-accent-tint/16 text-nav-active'
        : 'text-subtle hover:text-heading'}"
    >
      {option.label}
    </button>
  {/each}
</div>
