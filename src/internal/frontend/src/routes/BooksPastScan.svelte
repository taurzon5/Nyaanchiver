<script lang="ts">
  // The past scan (decisions/292): started by hand, it reads Nyaa's English Literature by seeders,
  // most first, and takes what passes the daily scan's filters, within a size budget. Start and Stop
  // live in the pinned header (decisions/235); while it runs the page reads its progress every two
  // seconds. What it judged is the daemon's memory, kept until it restarts.
  import { onDestroy, onMount } from "svelte";
  import {
    getPastScan,
    startPastScan,
    stopPastScan,
    type PastScanStatus,
    type BookScanRelease,
  } from "../lib/api/client.js";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import Loading from "../components/Loading.svelte";
  import Button from "../components/ui/Button.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { toast } from "../lib/stores/toast.js";
  import { formatRelative } from "../lib/utils/relativeTime.js";
  import { bookKindLabel, sizeText } from "../lib/domain/books.js";

  const POLL_MS = 2000;

  let status: PastScanStatus | null = null;
  let loadFailed = false;
  let busy = false;
  // The form; an empty number takes the daemon's default.
  let query = "";
  let pages: number | null = null;
  let minSeeders: number | null = null;
  let maxGB: number | null = null;
  let timer: ReturnType<typeof setInterval> | null = null;

  async function load(silent = false) {
    try {
      loadFailed = false;
      status = await getPastScan({ silent });
    } catch {
      if (!silent) loadFailed = true;
    }
  }

  function poll() {
    if (timer) return;
    timer = setInterval(async () => {
      await load(true);
      if (status && !status.running && timer) {
        clearInterval(timer);
        timer = null;
      }
    }, POLL_MS);
  }

  onMount(async () => {
    await load();
    if (status?.running) poll();
  });
  onDestroy(() => {
    if (timer) clearInterval(timer);
  });

  const positive = (n: number | null) => (n !== null && Number.isFinite(n) && n > 0 ? n : undefined);

  async function start() {
    busy = true;
    try {
      await startPastScan({ query: query.trim() || undefined, pages: positive(pages), min_seeders: positive(minSeeders), max_gb: positive(maxGB) });
      toast.success(m.books_past_started());
      await load(true);
      poll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_past_start_failed());
    } finally {
      busy = false;
    }
  }

  async function stop() {
    busy = true;
    try {
      await stopPastScan();
      toast.info(m.books_past_stopping());
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_past_stop_failed());
    } finally {
      busy = false;
    }
  }

  const verdictVariant = (r: BookScanRelease) => (r.verdict === "taken" ? "ok" : r.verdict === "failed" ? "danger" : "neutral");
  $: verdictLabel = (r: BookScanRelease) =>
    ($locale &&
      (r.verdict === "taken" ? m.books_daily_taken() : r.verdict === "failed" ? m.books_daily_failed() : m.books_daily_skipped())) ||
    "";
  $: endText =
    ($locale &&
      status &&
      !status.running &&
      ({
        finished: m.books_past_end_finished(),
        pages: m.books_past_end_pages(),
        budget: m.books_past_end_budget(),
        stopped: m.books_past_end_stopped(),
        error: m.books_past_end_error({ error: status.error ?? "" }),
      } as Record<string, string>)[status.end ?? ""]) ||
    "";
  $: listed = (status?.releases ?? []).filter((r) => r.verdict !== "skipped");
  $: skippedReasons = Object.entries(status?.skipped ?? {}).sort((a, b) => b[1] - a[1]);
</script>

<div class="flex min-w-0 flex-col gap-4.5">
  <PageHeader title={($locale && m.books_past_title()) || ""} subtitle={($locale && m.books_past_subtitle()) || ""}>
    {#if status?.running}
      <Button variant="warn" disabled={busy} on:click={stop}>{$locale && m.books_past_stop()}</Button>
    {:else}
      <Button variant="solid" disabled={busy || !status} on:click={start}>{$locale && m.books_past_start()}</Button>
    {/if}
  </PageHeader>

  <section class="rounded-card border border-default bg-card p-4" data-testid="past-scan-form">
    <p class="text-caption text-subtle">
      {$locale && m.books_past_filters()}
      <a href="#/config?group=books" class="text-accent hover:underline">{$locale && m.books_daily_settings()}</a>
    </p>
    <div class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
      <label class="flex flex-col gap-1 text-caption text-subtle sm:col-span-2">
        {$locale && m.books_past_query()}
        <input type="search" bind:value={query} disabled={status?.running} placeholder={$locale && m.books_past_query_placeholder()}
          class="rounded-field border border-default bg-control px-3 py-2 text-copy text-body" />
      </label>
      <label class="flex flex-col gap-1 text-caption text-subtle">
        {$locale && m.books_past_pages()}
        <input type="number" min="1" max="100" bind:value={pages} disabled={status?.running} placeholder="10"
          class="rounded-field border border-default bg-control px-3 py-2 text-copy text-body" />
      </label>
      <label class="flex flex-col gap-1 text-caption text-subtle">
        {$locale && m.books_past_min_seeders()}
        <input type="number" min="1" bind:value={minSeeders} disabled={status?.running} placeholder={$locale && m.books_past_default()}
          class="rounded-field border border-default bg-control px-3 py-2 text-copy text-body" />
      </label>
      <label class="flex flex-col gap-1 text-caption text-subtle">
        {$locale && m.books_past_max_gb()}
        <input type="number" min="0" step="any" bind:value={maxGB} disabled={status?.running} placeholder="50"
          class="rounded-field border border-default bg-control px-3 py-2 text-copy text-body" />
      </label>
    </div>
  </section>

  {#if loadFailed}
    <div class="flex flex-col items-start gap-2">
      <p role="alert" class="text-copy text-danger">{$locale && m.books_past_load_failed()}</p>
      <Button on:click={() => load()}>{$locale && m.books_retry()}</Button>
    </div>
  {:else if !status}
    <Loading message={$locale && m.books_loading()} />
  {:else if !status.started_at}
    <p class="text-copy text-subtle" data-testid="past-scan-none">{$locale && m.books_past_none()}</p>
  {:else}
    <section class="rounded-card border border-default bg-card p-4" data-testid="past-scan-status">
      <p class="text-copy text-heading">
        {#if status.running}
          {$locale && m.books_past_running({ when: formatRelative(Date.parse(status.started_at), Date.now(), $locale) })}
        {:else}
          {endText}
        {/if}
      </p>
      <p class="mt-1 text-caption text-subtle">
        {$locale &&
          m.books_past_progress({
            pages: status.pages_read,
            of: status.request?.pages ?? 0,
            judged: status.judged,
            taken: status.taken,
            size: sizeText(status.taken_bytes) || "0 MiB",
            budget: sizeText((status.request?.max_gb ?? 0) * 2 ** 30) || "0 MiB",
          })}
        {#if status.request?.query}· “{status.request.query}”{/if}
      </p>
    </section>

    {#if listed.length > 0}
      <ul class="flex flex-col gap-2" data-testid="past-scan-list">
        {#each listed as r (r.nyaa_id + r.name)}
          <li class="flex flex-col gap-1.5 rounded-card border border-default bg-card p-3">
            <div class="flex flex-wrap items-center gap-1.5">
              <Chip variant={verdictVariant(r)}>{verdictLabel(r)}</Chip>
              {#if r.kind === "manga" || r.kind === "light_novel"}
                <Chip>{$locale && bookKindLabel(r.kind)}</Chip>
              {/if}
              <span class="text-caption text-subtle">{sizeText(r.size_bytes)}</span>
            </div>
            <a href={`https://nyaa.si/view/${r.nyaa_id}`} target="_blank" rel="noopener noreferrer"
              class="text-copy text-heading hover:underline [overflow-wrap:anywhere]">{r.name}</a>
            {#if r.title}
              <p class="text-caption text-subtle [overflow-wrap:anywhere]">
                {#if r.media_id && r.verdict === "taken"}
                  <a href="#/books/{r.media_id}" class="text-accent hover:underline">{r.title}</a>
                {:else if r.media_id}
                  {$locale && m.books_daily_anilist({ title: r.title })}
                {:else}
                  {$locale && m.books_daily_unmatched({ title: r.title })}
                {/if}
              </p>
            {/if}
            {#if r.reason}
              <p class="text-caption text-subtle [overflow-wrap:anywhere]">{r.reason}</p>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}

    {#if skippedReasons.length > 0}
      <section class="rounded-card border border-default bg-card p-4" data-testid="past-scan-skipped">
        <h2 class="text-card-title text-heading">{$locale && m.books_past_skipped()}</h2>
        <ul class="mt-2 flex flex-col gap-1">
          {#each skippedReasons as [reason, count] (reason)}
            <li class="flex items-baseline gap-3 text-caption text-body">
              <span class="w-12 shrink-0 text-right font-mono text-subtle">{count}</span>
              <span class="min-w-0 [overflow-wrap:anywhere]">{reason}</span>
            </li>
          {/each}
        </ul>
      </section>
    {/if}
  {/if}
</div>
