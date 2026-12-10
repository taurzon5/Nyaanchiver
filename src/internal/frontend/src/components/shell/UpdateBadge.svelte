<script lang="ts">
  // Next to the version (NavRail on desktop, MoreMenu on mobile) when the daemon's update check
  // found a newer release. It opens the update dialog (AppShell's UpdateDialog): the release notes,
  // the channel, auto-update and Update now where this install can (decisions/280). No dismiss: it
  // goes away on its own once the update is installed, because /status stops reporting it.
  import * as m from '../../lib/i18n/messages.js'
  import { locale } from '../../lib/stores/locale.js'
  import { updateDialogOpen } from '../../lib/stores/updates.js'

  export let version = ''

  $: label = ($locale && version && m.update_badge_available({ version })) || ''
</script>

{#if version}
  <button
    type="button"
    title={label}
    aria-haspopup="dialog"
    on:click={() => updateDialogOpen.set(true)}
    class="max-w-[82px] rounded-full border border-accent-tint/28 bg-accent-tint/12 px-1.5 py-0.5 text-center text-[10.5px] font-semibold leading-tight text-accent hover:bg-accent-tint/20 transition-colors"
  >
    {label}
  </button>
{/if}
