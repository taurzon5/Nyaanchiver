<script lang="ts">
  // Backups (decisions/261): back up now, download one, put the settings of one back while the daemon
  // runs. The login and the records come back with the daemon stopped (`nyaanchiver backup
  // restore`), which the page says.
  import { onMount } from "svelte";
  import { Download } from "@lucide/svelte";
  import Button from "../components/ui/Button.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import Loading from "../components/Loading.svelte";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import { backupDownloadUrl, createBackup, listBackups, restoreBackupSettings, type BackupInfo, type BackupsResponse } from "../lib/api/backups.js";
  import { backupPartsLabel, backupReasonLabel, formatBackupSize, formatBackupTime } from "../lib/domain/backups.js";
  import { toast } from "../lib/stores/toast.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";

  let data: BackupsResponse | null = null;
  let loadFailed = false;
  let working = false;
  let restoreFor: BackupInfo | null = null;
  let restoreOpen = false;

  async function load() {
    try {
      data = await listBackups();
      loadFailed = false;
    } catch {
      loadFailed = true;
    }
  }

  async function backUpNow() {
    if (working) return;
    working = true;
    try {
      await createBackup();
      toast.success(m.backups_made());
      await load();
    } catch {
      // apiRequest showed the error
    } finally {
      working = false;
    }
  }

  async function restore(b: BackupInfo) {
    try {
      const out = await restoreBackupSettings(b.name);
      toast.success(m.backups_restored({ name: out.safety_backup }));
      await load();
    } catch {
      // apiRequest showed the error
    }
  }

  onMount(load);
</script>

<div class="flex flex-col gap-4">
  <PageHeader title={($locale && m.backups_title()) || ""} subtitle={($locale && m.backups_subtitle()) || ""}>
    <Button variant="solid" disabled={working || !data} on:click={backUpNow}>
      {working ? m.backups_working() : m.backups_now()}
    </Button>
  </PageHeader>

  {#if !data && !loadFailed}
    <Loading />
  {:else if loadFailed}
    <div class="flex flex-wrap items-center gap-3 rounded-card border border-default bg-card p-4.5" role="alert">
      <p class="text-copy text-body">{m.account_load_error()}</p>
      <Button variant="ghost" on:click={load}>{m.auth_retry()}</Button>
    </div>
  {:else if data}
    <section class="flex flex-wrap items-center justify-between gap-3 rounded-card border border-default bg-card p-4">
      <p class="min-w-0 flex-1 text-copy text-body" data-testid="backup-schedule">
        {#if !data.enabled}
          {m.backups_schedule_off()}
        {:else if data.keep === 0}
          {m.backups_schedule_keep_all({ hours: String(data.interval_hours), folder: data.folder })}
        {:else}
          {m.backups_schedule_on({ hours: String(data.interval_hours), keep: String(data.keep), folder: data.folder })}
        {/if}
      </p>
      <a href="#/config?group=general" class="text-copy text-accent hover:underline">{m.backups_settings_link()}</a>
    </section>

    <section class="rounded-card border border-default bg-card">
      {#if data.backups.length === 0}
        <p class="p-4 text-copy text-subtle">{m.backups_empty()}</p>
      {:else}
        <ul class="flex flex-col divide-y divide-divider" data-testid="backups">
          {#each data.backups as b (b.folder + "/" + b.name)}
            <li class="flex flex-wrap items-center justify-between gap-3 p-4">
              <div class="min-w-0">
                <p class="text-copy font-semibold text-heading">{formatBackupTime(b.created_at)}</p>
                <p class="text-caption text-subtle">
                  {backupReasonLabel(b.reason)} · {b.version} · {formatBackupSize(b.size)} · {m.backup_parts({ parts: backupPartsLabel(b.files) })}
                </p>
                <p class="truncate font-mono text-[12px] text-subtle" title={b.folder + "/" + b.name}>{b.name}</p>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <Button href={backupDownloadUrl(b.name)}>
                  <Download size={15} strokeWidth={2} aria-hidden="true" />
                  {m.backups_download()}
                </Button>
                {#if b.files.includes("config.json")}
                  <Button
                    variant="warn"
                    on:click={() => {
                      restoreFor = b;
                      restoreOpen = true;
                    }}
                  >
                    {m.backups_restore_settings()}
                  </Button>
                {/if}
              </div>
            </li>
          {/each}
        </ul>
      {/if}
    </section>

    <p class="text-caption text-subtle">{m.backups_full_restore_hint()}</p>
  {/if}
</div>

<ConfirmDialog
  bind:open={restoreOpen}
  title={m.backups_restore_settings()}
  message={restoreFor ? m.backups_restore_settings_confirm({ when: formatBackupTime(restoreFor.created_at) }) : ""}
  confirmLabel={m.backups_restore_settings()}
  cancelLabel={m.common_cancel()}
  on:confirm={() => restoreFor && restore(restoreFor)}
/>
