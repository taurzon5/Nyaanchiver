<script lang="ts">
  // Found files (decisions/215): video files already on disk, from a folder the user scans, matched
  // to the Nyaa torrent each came from by exact size and bytes and adopted where they are. The
  // matching runs on the daemon's search queue worker; this page starts scans, shows each file's
  // state and fixes what didn't match: the anime by hand, a torrent by hand, retry, forget.
  import { onDestroy, onMount } from "svelte";
  import {
    forgetFoundFile,
    getFoundFiles,
    retryFoundFile,
    scanFoundFiles,
    setFoundAnime,
    setFoundTorrent,
    type FoundFile,
    type FoundScanStatus,
    type FoundState,
  } from "../lib/api/client.js";
  import Loading from "../components/Loading.svelte";
  import Input from "../components/Input.svelte";
  import Button from "../components/ui/Button.svelte";
  import Checkbox from "../components/ui/Checkbox.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import { toast } from "../lib/stores/toast.js";
  import { locale } from "../lib/stores/locale.js";
  import { formatBytes, type FormatLocale } from "../lib/domain/format.js";
  import * as m from "../lib/i18n/messages.js";

  let files: FoundFile[] = [];
  let scan: FoundScanStatus = { running: false, added: 0 };
  let loading = true;
  let failed = false;
  let folder = "";
  let scanning = false;
  let filter: FoundState | "" = "";
  let busy: Record<string, boolean> = {};
  /** The row whose anime or torrent form is open, and which. */
  let editing: { id: string; what: "anime" | "torrent" } | null = null;
  let animeId = "";
  let sameFolder = true;
  let nyaaRef = "";
  let forgetting: FoundFile | null = null;
  let forgetOpen = false;
  let timer: ReturnType<typeof setInterval> | null = null;

  const STATES: FoundState[] = ["no_anime", "waiting", "unmatched", "failed", "adopted"];
  const VARIANTS: Record<FoundState, "accent" | "ok" | "warn" | "danger" | "neutral"> = {
    no_anime: "warn",
    waiting: "accent",
    unmatched: "neutral",
    failed: "danger",
    adopted: "ok",
  };

  function stateLabel(s: FoundState): string {
    switch (s) {
      case "no_anime":
        return m.found_state_no_anime();
      case "waiting":
        return m.found_state_waiting();
      case "unmatched":
        return m.found_state_unmatched();
      case "failed":
        return m.found_state_failed();
      default:
        return m.found_state_adopted();
    }
  }

  async function load(): Promise<void> {
    try {
      // Silent: the page draws its own failure box (found_load_error).
      const resp = await getFoundFiles({ silent: true });
      files = resp.files;
      scan = resp.scan;
      failed = false;
    } catch {
      failed = true;
    } finally {
      loading = false;
    }
  }

  // Poll while something moves: a scan, or files waiting for their search.
  $: moving = scan.running || files.some((f) => f.state === "waiting");
  $: {
    if (moving && !timer) timer = setInterval(load, 5000);
    if (!moving && timer) {
      clearInterval(timer);
      timer = null;
    }
  }

  $: counts = STATES.reduce(
    (acc, s) => ({ ...acc, [s]: files.filter((f) => f.state === s).length }),
    {} as Record<FoundState, number>,
  );
  $: shown = filter ? files.filter((f) => f.state === filter) : files;

  async function startScan(): Promise<void> {
    if (!folder.trim()) return;
    scanning = true;
    try {
      scan = await scanFoundFiles(folder.trim());
      toast.success(m.found_scan_started());
      await load();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.found_scan());
    } finally {
      scanning = false;
    }
  }

  function openForm(f: FoundFile, what: "anime" | "torrent"): void {
    editing = { id: f.id, what };
    animeId = f.anime_id ? String(f.anime_id) : "";
    sameFolder = true;
    nyaaRef = f.nyaa_id ? String(f.nyaa_id) : "";
  }

  async function run(f: FoundFile, action: () => Promise<unknown>, done: string): Promise<void> {
    busy = { ...busy, [f.id]: true };
    try {
      await action();
      toast.success(done);
      editing = null;
      await load();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : String(error));
    } finally {
      busy = { ...busy, [f.id]: false };
    }
  }

  function saveAnime(f: FoundFile): void {
    const id = Number(animeId);
    if (!Number.isInteger(id) || id <= 0) return;
    void run(f, () => setFoundAnime(f.id, id, sameFolder), m.found_anime_set());
  }

  function saveTorrent(f: FoundFile): void {
    if (!nyaaRef.trim()) return;
    void run(f, () => setFoundTorrent(f.id, nyaaRef.trim()), m.found_torrent_set());
  }

  function askForget(f: FoundFile): void {
    forgetting = f;
    forgetOpen = true;
  }

  async function forget(): Promise<void> {
    const f = forgetting;
    if (!f) return;
    await run(f, () => forgetFoundFile(f.id), m.found_forgotten());
    forgetting = null;
  }

  function fileName(p: string): string {
    return p.split(/[\\/]/).pop() ?? p;
  }

  function dirName(p: string): string {
    const i = Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\"));
    return i > 0 ? p.slice(0, i) : p;
  }

  onMount(load);
  onDestroy(() => {
    if (timer) clearInterval(timer);
  });
</script>

<div class="flex flex-col gap-4">
  <div>
    <h1 class="text-screen-title text-heading">{$locale && m.found_page_title()}</h1>
    <p class="mt-0.5 max-w-[70ch] text-caption text-subtle">{$locale && m.found_intro()}</p>
  </div>

  <form class="flex flex-col gap-2 rounded-card border border-default bg-card p-4" on:submit|preventDefault={startScan}>
    <Input
      id="found-folder"
      label={($locale && m.found_folder_label()) || ""}
      subtitle={($locale && m.found_folder_hint()) || ""}
      placeholder={($locale && m.found_folder_placeholder()) || ""}
      bind:value={folder}
    />
    <div class="flex flex-wrap items-center gap-3">
      <Button variant="solid" type="submit" disabled={scanning || scan.running || !folder.trim()}>{$locale && m.found_scan()}</Button>
      <p class="text-caption text-subtle" data-testid="found-scan-status">
        {#if scan.running}
          {$locale && m.found_scanning({ folder: scan.folder ?? "" })}
        {:else if scan.error}
          {$locale && m.found_scan_failed({ folder: scan.folder ?? "", error: scan.error })}
        {:else if scan.finished_at}
          {$locale && m.found_scan_done({ count: scan.added, folder: scan.folder ?? "" })}
        {/if}
      </p>
    </div>
    <p class="text-caption text-subtle">{$locale && m.found_budget_hint()}</p>
  </form>

  {#if loading}
    <Loading />
  {:else if failed}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" role="alert">{$locale && m.found_load_error()}</div>
  {:else if files.length === 0}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body">{$locale && m.found_empty()}</div>
  {:else}
    <div class="flex flex-wrap gap-2" role="group" aria-label={($locale && m.found_page_title()) || ""}>
      <button
        type="button"
        aria-pressed={filter === ""}
        class="rounded-pill border px-3 py-1.5 text-caption font-semibold {filter === '' ? 'border-accent text-accent' : 'border-default text-body'}"
        on:click={() => (filter = "")}>{$locale && m.found_filter_all()} · {files.length}</button
      >
      {#each STATES as s}
        {#if counts[s]}
          <button
            type="button"
            aria-pressed={filter === s}
            class="rounded-pill border px-3 py-1.5 text-caption font-semibold {filter === s ? 'border-accent text-accent' : 'border-default text-body'}"
            on:click={() => (filter = s)}>{$locale && stateLabel(s)} · {counts[s]}</button
          >
        {/if}
      {/each}
    </div>

    <ul class="flex flex-col gap-2" data-testid="found-list">
      {#each shown as f (f.id)}
        <li class="flex flex-col gap-2 rounded-card border border-default bg-card p-3" data-testid="found-item">
          <div class="flex flex-col-reverse items-start gap-2 sm:flex-row sm:gap-3">
            <div class="min-w-0 flex-1 self-stretch">
              <p class="wrap-break-word text-copy font-semibold text-heading">{fileName(f.path)}</p>
              <p class="wrap-break-word text-caption text-subtle">{dirName(f.path)}</p>
              <p class="mt-0.5 text-caption text-subtle">
                {#if f.anime_id}
                  <a href="#/status/{f.anime_id}" class="hover:underline">{f.anime_name || `#${f.anime_id}`}</a>
                {:else}
                  {$locale && m.found_no_anime()}
                {/if}
                · {$locale && formatBytes(f.size, $locale as FormatLocale)}
                {#if f.episodes?.length}· {$locale && m.found_episodes({ episodes: f.episodes.join(", ") })}{/if}
              </p>
              {#if f.torrent_name}
                <p class="mt-0.5 wrap-break-word text-caption text-body">
                  {#if f.torrent_nyaa_id}
                    <a href="https://nyaa.si/view/{f.torrent_nyaa_id}" target="_blank" rel="noopener noreferrer" class="hover:underline"
                      >{$locale && m.found_torrent({ name: f.torrent_name })}</a
                    >
                  {:else}
                    {$locale && m.found_torrent({ name: f.torrent_name })}
                  {/if}
                </p>
              {/if}
              {#if f.reason}
                <p class="mt-0.5 wrap-break-word text-caption text-warn first-letter:uppercase" data-testid="found-reason">{f.reason}</p>
              {/if}
            </div>
            <Chip variant={VARIANTS[f.state]}>{$locale && stateLabel(f.state)}</Chip>
          </div>
          {#if f.state !== "adopted"}
            <div class="flex flex-wrap gap-2">
              <Button disabled={busy[f.id]} on:click={() => openForm(f, "anime")}>{$locale && m.found_set_anime()}</Button>
              {#if f.anime_id}
                <Button disabled={busy[f.id]} on:click={() => openForm(f, "torrent")}>{$locale && m.found_name_torrent()}</Button>
              {/if}
              {#if f.anime_id && (f.state === "unmatched" || f.state === "failed")}
                <Button disabled={busy[f.id]} on:click={() => run(f, () => retryFoundFile(f.id), m.found_retried())}>{$locale && m.found_retry()}</Button>
              {/if}
              <Button disabled={busy[f.id]} on:click={() => askForget(f)}>{$locale && m.found_forget()}</Button>
            </div>
          {:else}
            <div class="flex flex-wrap gap-2">
              <Button disabled={busy[f.id]} on:click={() => askForget(f)}>{$locale && m.found_forget()}</Button>
            </div>
          {/if}
          {#if editing?.id === f.id && editing.what === "anime"}
            <form class="flex flex-wrap items-end gap-3" on:submit|preventDefault={() => saveAnime(f)} data-testid="found-anime-form">
              <Input id="found-anime-{f.id}" label={($locale && m.found_anime_id_label()) || ""} type="number" min="1" bind:value={animeId} />
              <Checkbox bind:checked={sameFolder} label={($locale && m.found_same_folder()) || ""} />
              <Button variant="solid" type="submit" disabled={busy[f.id]}>{$locale && m.found_set_anime()}</Button>
            </form>
          {:else if editing?.id === f.id && editing.what === "torrent"}
            <form class="flex flex-wrap items-end gap-3" on:submit|preventDefault={() => saveTorrent(f)} data-testid="found-torrent-form">
              <Input id="found-nyaa-{f.id}" label={($locale && m.found_nyaa_label()) || ""} bind:value={nyaaRef} />
              <Button variant="solid" type="submit" disabled={busy[f.id]}>{$locale && m.found_name_torrent()}</Button>
            </form>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<ConfirmDialog
  bind:open={forgetOpen}
  title={($locale && m.found_forget_title()) || ""}
  message={($locale && forgetting && m.found_forget_msg({ path: forgetting.path })) || ""}
  confirmLabel={($locale && m.found_forget()) || ""}
  cancelLabel={($locale && m.common_cancel()) || ""}
  on:confirm={forget}
/>
