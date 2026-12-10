<script lang="ts">
  // UpdateDialog — what the update badge opens (decisions/280): the update panel with the channel
  // and auto-update, which save at once here (PUT /config/updates). Rendered once, by AppShell,
  // outside the rail's stacking context (lib/stores/updates.ts).
  import Modal from '../ui/Modal.svelte'
  import Button from '../ui/Button.svelte'
  import UpdatePanel from '../UpdatePanel.svelte'
  import * as m from '../../lib/i18n/messages.js'
  import { locale } from '../../lib/stores/locale.js'
  import { updateDialogOpen } from '../../lib/stores/updates.js'

  const titleId = 'update-dialog-title'

  function close() {
    updateDialogOpen.set(false)
  }
</script>

<Modal open={$updateDialogOpen} labelledBy={titleId} on:close={close}>
  <h3 id={titleId} class="text-card-title leading-snug text-heading">{$locale && m.update_dialog_title()}</h3>
  <div class="mt-3">
    <!-- Mounted only while open: each opening reads the status afresh. -->
    {#if $updateDialogOpen}
      <UpdatePanel showSettings={true} variant="solid" />
    {/if}
  </div>
  <div class="mt-5 flex justify-end">
    <Button variant="ghost" on:click={close}>{$locale && m.update_dialog_close()}</Button>
  </div>
</Modal>
