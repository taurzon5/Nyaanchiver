<script lang="ts">
  // UpdatePanel — the built-in updater (decisions/280): what is installed, the newest release on
  // the channel, Update now (asked first, with the release notes), its progress through the
  // restart, and the last result. Used in the update dialog (the badge) and in Configuration →
  // General. Not a config field: it saves nothing of the page's form. The daemon is restarted in the
  // middle, so every state comes from GET /update, polled while an update is under way; a failed
  // poll then means "restarting". Once the daemon answers on the new version the page reloads, to
  // load the new web UI too, unless a page holds unsaved changes (decisions/129).
  import { onDestroy, onMount } from 'svelte'
  import {
    getUpdate,
    requestUpdate,
    updateUpdateSettings,
    type UpdateChannel,
    type UpdateStatus,
  } from '../lib/api/client.js'
  import Button from './ui/Button.svelte'
  import Toggle from './ui/Toggle.svelte'
  import ConfirmDialog from './ConfirmDialog.svelte'
  import * as m from '../lib/i18n/messages.js'
  import { locale } from '../lib/stores/locale.js'
  import { hasUnsavedChanges } from '../lib/stores/unsavedChanges.js'
  import { savedUpdateSettings } from '../lib/stores/updates.js'
  import { noteAppVersion } from '../lib/stores/appVersion.js'
  import { toast } from '../lib/stores/toast.js'

  /** When set, Update now is off and this says why (Configuration with unsaved changes). */
  export let blockedReason = ''
  /** The dialog shows the channel and auto-update and saves them at once; Configuration has its own. */
  export let showSettings = false
  /** At most one solid accent per screen (spec §4.1): Configuration's is its Save. */
  export let variant: 'solid' | 'ghost' = 'ghost'
  /** How often GET /update is read while an update is under way; the tests shorten it. */
  export let pollMs = 2000
  /** Loads the new web UI once the daemon is back on the new version; the tests watch it. */
  export let reload: () => void = () => window.location.reload()

  /** A request nothing picked up after this long: the path unit is probably not running. */
  const STUCK_MS = 60_000
  const RELOAD_DELAY_MS = 1500

  type Phase = 'idle' | 'requested' | 'running' | 'restarting' | 'back' | 'failed'

  let status: UpdateStatus | null = null
  let loadError = false
  let phase: Phase = 'idle'
  /** The version being installed, without the v, and the one this page saw before it. */
  let target = ''
  let fromVersion = ''
  let requestedSince = 0
  let stuck = false
  let failure = ''
  let requestError = ''
  let confirmOpen = false
  let requesting = false
  let timer: ReturnType<typeof setTimeout> | undefined
  let destroyed = false

  const bare = (v: string | undefined | null) => (v ?? '').replace(/^v/, '')
  const releaseNotesUrl = (version: string) => `https://github.com/taurzon5/Nyaanchiver/releases/tag/v${bare(version)}`
  /** A function, not a `$:`: schedule() runs right after a phase change, before reactivity does. */
  const isActive = (p: Phase) => p === 'requested' || p === 'running' || p === 'restarting'
  $: active = isActive(phase)

  onMount(() => {
    void refresh(true)
  })
  onDestroy(() => {
    destroyed = true
    clearTimeout(timer)
  })

  async function refresh(first = false) {
    if (destroyed) return
    try {
      const st = await getUpdate({ silent: true })
      status = st
      loadError = false
      // The rail's badge follows a channel changed here, or an update installed meanwhile.
      noteAppVersion(st.current, st.latest)
      follow(st, first)
    } catch {
      if (target && isActive(phase)) phase = 'restarting'
      else if (!status) loadError = true
    }
    schedule()
  }

  function schedule() {
    clearTimeout(timer)
    if (!destroyed && isActive(phase)) timer = setTimeout(() => void refresh(), pollMs)
  }

  /** Moves the progress on from what GET /update says. */
  function follow(st: UpdateStatus, first: boolean) {
    if (first && !target) {
      // A page loaded in the middle of an update (after the reload, or the dialog opened again).
      if (st.state === 'requested' && st.requested) {
        target = bare(st.requested)
        requestedSince = Date.parse(st.requested_at ?? '') || Date.now()
      } else if (st.state === 'running' && st.last_result) {
        target = bare(st.last_result.tag)
      }
      fromVersion = bare(st.current)
    }
    if (!target) {
      phase = 'idle'
      return
    }
    const result = st.last_result
    if (bare(st.current) === target && fromVersion !== target) {
      phase = 'back'
      onBack()
    } else if (st.state === 'failed' && result && bare(result.tag) === target) {
      phase = 'failed'
      failure = result.message
      target = ''
    } else if (st.state === 'done' && result && bare(result.tag) === target) {
      phase = 'idle'
      target = ''
    } else if (st.state === 'running') {
      phase = 'running'
    } else if (st.state === 'requested') {
      phase = 'requested'
      stuck = Date.now() - requestedSince > STUCK_MS
    }
  }

  function onBack() {
    if (!$hasUnsavedChanges) {
      setTimeout(() => !destroyed && reload(), Math.min(RELOAD_DELAY_MS, pollMs))
    }
  }

  async function confirmUpdate() {
    if (!status?.latest) return
    requesting = true
    requestError = ''
    failure = ''
    try {
      const res = await requestUpdate(status.latest)
      target = bare(res.tag)
      fromVersion = bare(status.current)
      requestedSince = Date.now()
      stuck = false
      phase = 'requested'
      schedule()
    } catch (err) {
      requestError = err instanceof Error ? err.message : String(err)
    } finally {
      requesting = false
    }
  }

  async function saveSettings(settings: { update_channel?: UpdateChannel; auto_update?: boolean }) {
    if (!status) return
    try {
      await updateUpdateSettings(settings)
      savedUpdateSettings.set({
        update_channel: settings.update_channel ?? status.channel_setting,
        auto_update: settings.auto_update ?? status.auto_update,
      })
      toast.success(m.update_settings_saved())
      await refresh()
      // A new channel is checked at once, in the background: read again once it had time.
      if (settings.update_channel !== undefined) setTimeout(() => void refresh(), 3000)
    } catch {
      await refresh()
    }
  }

  function channelName(channel: string): string {
    return channel === 'pre-release' ? m.update_channel_name_pre_release() : m.update_channel_name_stable()
  }

  function resultStatus(s: string): string {
    if (s === 'done') return m.update_last_result_status_done()
    if (s === 'failed') return m.update_last_result_status_failed()
    return m.update_last_result_status_running()
  }

  function when(iso: string | undefined): string {
    const t = iso ? Date.parse(iso) : NaN
    return Number.isNaN(t) ? '' : new Date(t).toLocaleString()
  }

  $: canClick = !!status?.can_update && !!status?.latest && !blockedReason && !active && phase !== 'back' && !requesting
  $: notesUrl = status?.latest ? status.latest_url || releaseNotesUrl(status.latest) : ''
</script>

<section class="space-y-2" data-testid="update-panel" aria-live="polite">
  {#if loadError}
    <div class="flex flex-wrap items-center gap-2">
      <p class="text-caption text-danger">{$locale && m.update_status_unavailable()}</p>
      <Button variant="ghost" on:click={() => void refresh(true)}>{$locale && m.update_retry()}</Button>
    </div>
  {:else if status}
    <p class="text-copy text-body" data-testid="update-installed">{$locale && m.update_installed({ version: bare(status.current) })}</p>
    {#if status.latest}
      <p class="text-copy text-body" data-testid="update-newest">
        {$locale && m.update_newest({ channel: channelName(status.channel), version: bare(status.latest) })}
        <a href={notesUrl} target="_blank" rel="noopener noreferrer" class="ml-1 text-accent hover:underline">{$locale && m.update_release_notes()}</a>
      </p>
    {:else if !status.check_for_updates}
      <p class="text-caption text-subtle">{$locale && m.update_check_off()}</p>
    {:else}
      <p class="text-caption text-subtle">{$locale && m.update_none_newer({ channel: channelName(status.channel) })}</p>
    {/if}

    {#if showSettings}
      <div class="space-y-1.5 pt-1">
        <label for="update-dialog-channel" class="text-copy font-semibold text-heading">{$locale && m.config_label_update_channel()}</label>
        <select
          id="update-dialog-channel"
          value={status.channel_setting}
          on:change={(e) => saveSettings({ update_channel: e.currentTarget.value as UpdateChannel })}
          class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
        >
          <option value="">{$locale && m.config_update_channel_auto()} ({channelName(status.channel)})</option>
          <option value="stable">{$locale && m.config_update_channel_stable()}</option>
          <option value="pre-release">{$locale && m.config_update_channel_pre_release()}</option>
        </select>
        <Toggle
          id="update-dialog-auto"
          checked={status.auto_update}
          label={($locale && m.config_label_auto_update()) || ''}
          inline={true}
          on:change={(e) => saveSettings({ auto_update: (e.target as HTMLInputElement).checked })}
        />
      </div>
    {/if}

    {#if !status.can_update}
      <div class="rounded-field border border-default bg-control p-3" data-testid="update-why-not">
        <p class="text-copy font-semibold text-heading">{$locale && m.update_unavailable_title()}</p>
        <!-- Monospace: why_not carries commands to copy, and the body font draws | like I and -- like a dash. -->
        <p class="mt-1 select-text break-words font-mono text-caption text-body">{status.why_not}</p>
      </div>
    {:else}
      {#if phase === 'requested'}
        <p class="text-copy text-body" data-testid="update-progress">{$locale && m.update_state_requested({ version: target })}</p>
        {#if stuck}
          <p class="text-caption text-warn">{$locale && m.update_state_requested_stuck()}</p>
        {/if}
      {:else if phase === 'running'}
        <p class="text-copy text-body" data-testid="update-progress">{$locale && m.update_state_running({ version: target })}</p>
      {:else if phase === 'restarting'}
        <p class="text-copy text-body" data-testid="update-progress">{$locale && m.update_state_restarting()}</p>
      {:else if phase === 'back'}
        {#if $hasUnsavedChanges}
          <div class="flex flex-wrap items-center gap-2" data-testid="update-progress">
            <p class="text-copy text-ok">{$locale && m.update_state_back_unsaved({ version: target })}</p>
            <Button variant="ghost" on:click={() => reload()}>{$locale && m.update_reload()}</Button>
          </div>
        {:else}
          <p class="text-copy text-ok" data-testid="update-progress">{$locale && m.update_state_back({ version: target })}</p>
        {/if}
      {:else if phase === 'failed'}
        <p class="text-copy text-danger" data-testid="update-progress">
          {$locale && m.update_state_failed({ tag: status.last_result?.tag ?? '', message: failure })}
        </p>
      {/if}

      <div class="flex flex-wrap items-center gap-2 pt-1">
        <Button {variant} disabled={!canClick} on:click={() => (confirmOpen = true)}>{$locale && m.update_btn_now()}</Button>
        {#if blockedReason}
          <p class="text-caption text-subtle">{blockedReason}</p>
        {/if}
      </div>
      {#if requestError}
        <p class="text-caption text-danger" role="alert">{requestError}</p>
      {/if}
    {/if}

    {#if status.last_result && !active && phase !== 'back'}
      <div class="pt-1" data-testid="update-last-result">
        <p class="text-caption text-subtle">
          {$locale &&
            m.update_last_result({
              tag: status.last_result.tag,
              status: resultStatus(status.last_result.status),
              when: when(status.last_result.finished_at ?? status.last_result.started_at),
              message: status.last_result.message,
            })}
        </p>
        {#if status.last_result.output?.trim()}
          <details class="mt-1" open={phase === 'failed'}>
            <summary class="cursor-pointer text-caption text-accent">{$locale && m.update_output()}</summary>
            <pre class="mt-1 max-h-64 overflow-auto rounded-field bg-control p-2 font-mono text-[11.5px] text-body">{status.last_result.output}</pre>
          </details>
        {/if}
      </div>
    {/if}
  {/if}
</section>

{#if status?.latest}
  <ConfirmDialog
    bind:open={confirmOpen}
    title={($locale && m.update_confirm_title({ version: bare(status.latest) })) || ''}
    message={($locale && m.update_confirm_message({ version: bare(status.latest) })) || ''}
    confirmLabel={($locale && m.update_confirm_button()) || ''}
    cancelLabel={($locale && m.update_cancel()) || ''}
    on:confirm={confirmUpdate}
  >
    <a href={notesUrl} target="_blank" rel="noopener noreferrer" class="text-copy text-accent hover:underline">
      {$locale && m.update_release_notes()}
    </a>
  </ConfirmDialog>
{/if}
