<script lang="ts">
  // AppShell — rail + content grid (spec §5, Phase 1 of the UI redesign). Picks NavRail
  // (desktop) vs NavTabBar (mobile) at the 768px breakpoint and hosts <Toasts />. Replaces
  // components/Layout.svelte, which wrote the six nav links twice (desktop block + mobile
  // block) — the list now lives once in lib/navItems.ts.
  //
  // The rail-vs-tab-bar choice is made in JS (matchMedia), not with a pair of
  // `hidden md:flex` / `md:hidden` blocks always present in the DOM: NavRail and NavTabBar
  // each mount their own MoreMenu (which hosts <select id="theme-select-mobile"> on mobile,
  // and the rail has its own <select id="theme-select"> fixed in the footer) — with both
  // blocks always in the DOM, both would exist at once (only hidden via CSS), which would
  // duplicate those ids and leave two identical interactive elements for screen readers /
  // role tests. With the JS swap, only one of the two is mounted at a time.
  import { onDestroy, onMount } from 'svelte'
  import { location } from '../../lib/stores/route.svelte.js'
  import SystemBanner from './SystemBanner.svelte'
  import Toasts from '../Toasts.svelte'
  import NavRail from './NavRail.svelte'
  import NavTabBar from './NavTabBar.svelte'
  import UpdateDialog from './UpdateDialog.svelte'
  import SectionSwitcher from './SectionSwitcher.svelte'
  import { section, sectionOfPath } from '../../lib/stores/section.js'
  import { ensureWsConnected } from '../../lib/websocket/shared.js'

  const DESKTOP_QUERY = '(min-width: 768px)' // = Tailwind `md:`, as the spec asks
  const isBrowser = typeof window !== 'undefined'
  const desktopMql = isBrowser ? window.matchMedia(DESKTOP_QUERY) : null

  let isDesktop = desktopMql ? desktopMql.matches : true

  function handleBreakpointChange(event: MediaQueryListEvent) {
    isDesktop = event.matches
  }

  onMount(() => {
    desktopMql?.addEventListener('change', handleBreakpointChange)
    // The connection dot is on every screen, so the connection opens here, not per screen.
    ensureWsConnected()
  })

  onDestroy(() => {
    desktopMql?.removeEventListener('change', handleBreakpointChange)
  })

  $: currentPath = $location
  $: wide = currentPath === '/' || currentPath === '/status'
  // A page of one section selects it: a link to a book opens the Books section's navigation.
  $: {
    const own = sectionOfPath(currentPath)
    if (own && own !== $section) section.set(own)
  }
</script>

<div class="flex min-h-screen bg-window text-body">
  {#if isDesktop}
    <NavRail {currentPath} />
  {/if}

  <div class="flex min-w-0 flex-1 flex-col">
    <!-- System banner: above the content and outside <main>, because it talks about the
         whole page (the daemon is down, AniList is down), not about the current route. -->
    <SystemBanner />

    <!-- The section switcher, top right (the books spec, section 1). Not sticky: the page's own
         header pins its title and actions. -->
    <div class="mx-auto flex w-full {wide ? 'max-w-[1440px]' : 'max-w-7xl'} justify-end px-4 pt-3 sm:px-6 lg:px-8">
      <SectionSwitcher {currentPath} />
    </div>

    <!-- Page Content — no {#key $locale} here; each route handles its own reactivity -->
    <!-- The dashboard is wider than the other screens: its anime toolbar (search, Unwatched, five
         type segments, user filter) needs ~1200px to stay on one line, and its table has the
         columns to use the room. The other screens are forms and lists that read worse wider. -->
    <main
      class="mx-auto w-full min-w-0 {wide ? 'max-w-[1440px]' : 'max-w-7xl'} flex-1 px-4 pb-24 pt-3 sm:px-6 md:pb-8 lg:px-8"
    >
      <slot />
    </main>
  </div>

  {#if !isDesktop}
    <NavTabBar {currentPath} />
  {/if}

  <!-- The update badge's dialog, here and not in the rail: the rail's stacking context would put it
       under the page (lib/stores/updates.ts). -->
  <UpdateDialog />

  <Toasts />
</div>
