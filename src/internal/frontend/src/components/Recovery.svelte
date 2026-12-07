<script lang="ts">
  // The recovery page (decisions/261): config.json can't be read, so the daemon waits here instead
  // of starting on the defaults. Restore a backup of the settings, or start fresh; the broken file is
  // kept either way. Then the daemon starts and the page reloads into the app.
  import { AlertTriangle } from "@lucide/svelte";
  import Button from "./ui/Button.svelte";
  import ConfirmDialog from "./ConfirmDialog.svelte";
  import { ApiError } from "../lib/api/client.js";
  import { chooseRecovery, waitForDaemon, type BackupInfo, type RecoveryStatus } from "../lib/api/backups.js";
  import { backupReasonLabel, formatBackupSize, formatBackupTime } from "../lib/domain/backups.js";
  import * as m from "../lib/i18n/messages.js";

  export let status: RecoveryStatus;

  let busy = false;
  let error = "";
  let starting = false;
  let slow = false;
  let confirmFor: BackupInfo | null = null;
  let confirmOpen = false;
  let freshOpen = false;

  async function choose(action: "restore" | "fresh", backup?: string) {
    if (busy) return;
    busy = true;
    error = "";
    try {
      await chooseRecovery(action, backup);
      starting = true;
      if (await waitForDaemon()) window.location.reload();
      else slow = true;
    } catch (e) {
      error = e instanceof ApiError || e instanceof Error ? e.message : m.auth_unreachable();
    } finally {
      busy = false;
    }
  }
</script>

<div class="flex min-h-screen items-center justify-center bg-window px-4 py-8 text-body">
  <div class="flex w-full max-w-2xl flex-col gap-4" data-testid="recovery-page">
    <div class="flex flex-col gap-2 rounded-card border border-warn-tint/32 bg-warn-tint/12 p-5">
      <h1 class="flex items-center gap-2 text-screen-title text-heading">
        <AlertTriangle class="h-6 w-6 shrink-0 text-warn" aria-hidden="true" />
        {status.missing ? m.recovery_title_missing() : m.recovery_title()}
      </h1>
      <p class="text-copy text-body">{m.recovery_intro()}</p>
      {#if status.path}
        <p class="font-mono text-caption text-subtle">{m.recovery_where({ path: status.path })}</p>
      {/if}
      {#if status.missing}
        <p class="text-caption text-body">{m.recovery_missing()}</p>
      {:else if status.empty}
        <p class="text-caption text-body">{m.recovery_empty()}</p>
      {:else if status.line}
        <p class="text-caption text-body">{m.recovery_where_line({ line: String(status.line), column: String(status.column ?? 0) })}</p>
      {/if}
      {#if status.problem}
        <p class="rounded-field bg-sunken px-3 py-2 font-mono text-caption text-danger">{status.problem}</p>
      {/if}
    </div>

    {#if starting}
      <div class="rounded-card border border-default bg-card p-5 text-copy text-body" role="status">
        {slow ? m.recovery_slow() : m.recovery_starting()}
      </div>
    {:else}
      <section class="flex flex-col gap-3 rounded-card border border-default bg-card p-5">
        <h2 class="text-card-title text-heading">{m.recovery_backups_title()}</h2>
        {#if !status.backups || status.backups.length === 0}
          <p class="text-copy text-subtle">{m.recovery_no_backups()}</p>
        {:else}
          <ul class="flex flex-col divide-y divide-divider" data-testid="recovery-backups">
            {#each status.backups as b (b.name)}
              <li class="flex flex-wrap items-center justify-between gap-3 py-2.5">
                <div class="min-w-0">
                  <p class="text-copy font-semibold text-heading">{formatBackupTime(b.created_at)}</p>
                  <p class="text-caption text-subtle">
                    {backupReasonLabel(b.reason)} · {b.version} · {formatBackupSize(b.size)}
                  </p>
                </div>
                <Button
                  variant="solid"
                  disabled={busy}
                  on:click={() => {
                    confirmFor = b;
                    confirmOpen = true;
                  }}
                >
                  {m.recovery_restore()}
                </Button>
              </li>
            {/each}
          </ul>
        {/if}
      </section>

      <section class="flex flex-wrap items-center justify-between gap-3 rounded-card border border-default bg-card p-5">
        <div class="min-w-0 flex-1">
          <h2 class="text-card-title text-heading">{m.recovery_fresh_title()}</h2>
          <p class="mt-1 text-caption text-subtle">{m.recovery_fresh_hint()}</p>
        </div>
        <Button variant="warn" disabled={busy} on:click={() => (freshOpen = true)}>{m.recovery_fresh()}</Button>
      </section>
    {/if}

    {#if error}
      <p class="text-caption text-danger" role="alert">{error}</p>
    {/if}
  </div>
</div>

<ConfirmDialog
  bind:open={confirmOpen}
  title={m.recovery_restore()}
  message={confirmFor ? m.recovery_restore_confirm({ when: formatBackupTime(confirmFor.created_at) }) : ""}
  confirmLabel={m.recovery_restore()}
  cancelLabel={m.common_cancel()}
  on:confirm={() => confirmFor && choose("restore", confirmFor.name)}
/>
<ConfirmDialog
  bind:open={freshOpen}
  title={m.recovery_fresh_title()}
  message={m.recovery_fresh_confirm()}
  confirmLabel={m.recovery_fresh()}
  cancelLabel={m.common_cancel()}
  on:confirm={() => choose("fresh")}
/>
