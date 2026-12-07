<script lang="ts">
  // Leaving a page with unsaved changes (decisions/129): Save (the page's own Save, then go on),
  // or Exit anyway (the changes are dropped). Escape or the backdrop stays on the page.
  import { AlertTriangle } from "@lucide/svelte";
  import Modal from "./ui/Modal.svelte";
  import Button from "./ui/Button.svelte";
  import { canSaveAll, leaveAnyway, pendingLeave, saveAndLeave, stayOnPage } from "../lib/stores/unsavedChanges.js";
  import * as m from "../lib/i18n/messages.js";

  const titleId = "unsaved-changes-title";
  let saving = false;

  async function save() {
    if (saving) return;
    saving = true;
    try {
      await saveAndLeave();
    } finally {
      saving = false;
    }
  }
</script>

<Modal open={$pendingLeave !== null} labelledBy={titleId} on:close={stayOnPage}>
  <div data-testid="unsaved-changes-dialog">
    <h3 id={titleId} class="flex items-center gap-2 text-card-title leading-snug text-heading">
      <AlertTriangle class="h-5 w-5 shrink-0 text-warn" aria-hidden="true" />
      {m.unsaved_dialog_title()}
    </h3>
    <p class="mt-3 text-copy font-normal text-body">{m.unsaved_dialog_message()}</p>
    <div class="mt-5 flex flex-wrap justify-end gap-2">
      <Button variant="warn" disabled={saving} on:click={leaveAnyway}>{m.unsaved_dialog_leave()}</Button>
      {#if $canSaveAll}
        <Button variant="solid" disabled={saving} on:click={save}>
          {saving ? m.unsaved_dialog_saving() : m.unsaved_dialog_save()}
        </Button>
      {/if}
    </div>
  </div>
</Modal>
