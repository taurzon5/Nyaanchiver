<script lang="ts">
  // The daily sweep and the search queue on the Status page (decisions/190, decisions/191): when
  // the app last read Nyaa's uploads, when it reads them next, how much of the search budget is
  // left and when the next search runs. Its own poll: the Status page's /status carries neither.
  import { onDestroy, onMount } from "svelte";
  import Button from "./ui/Button.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { toast } from "../lib/stores/toast.js";
  import { formatRelative } from "../lib/utils/relativeTime.js";
  import {
    ApiError,
    getSearchQueue,
    getSweep,
    runSweep,
    type SearchQueueEntry,
    type SearchQueueStatus,
    type SweepStatus,
  } from "../lib/api/client.js";

  const POLL_MS = 30_000;

  let sweep: SweepStatus | null = null;
  let queue: SearchQueueStatus | null = null;
  let now = Date.now();
  let starting = false;
  let timer: ReturnType<typeof setInterval> | undefined;

  async function load(): Promise<void> {
    now = Date.now();
    // Best effort: a daemon that's down is the shell's banner to report, not this card's.
    const [s, q] = await Promise.allSettled([
      Promise.resolve().then(() => getSweep({ silent: true })),
      Promise.resolve().then(() => getSearchQueue({ silent: true })),
    ]);
    if (s.status === "fulfilled") sweep = s.value;
    if (q.status === "fulfilled") queue = q.value;
  }

  async function sweepNow(): Promise<void> {
    starting = true;
    try {
      await runSweep();
      toast.success(m.procurement_sweep_started());
      await load();
    } catch (error) {
      if (error instanceof ApiError && error.code === "SWEEP_RUNNING") toast.info(m.procurement_sweep_running());
      else toast.error(error instanceof Error ? error.message : String(error));
    } finally {
      starting = false;
    }
  }

  onMount(() => {
    void load();
    timer = setInterval(() => void load(), POLL_MS);
  });
  onDestroy(() => clearInterval(timer));

  // Only an episode search carries episodes: the OP/ED and book entries send none (null).
  function reasonLabel(e: SearchQueueEntry): string {
    switch (e.reason) {
      case "new":
        return m.procurement_reason_new();
      case "op_ed":
        return m.procurement_reason_op_ed();
      case "book":
        return m.procurement_reason_book();
      default:
        return m.procurement_reason_missing({ count: e.episodes?.length ?? 0 });
    }
  }

  function rel(iso: string | null | undefined): string {
    return iso ? formatRelative(Date.parse(iso), now, $locale ?? "en") : "";
  }

  $: periodLabel = queue ? ({ day: m.procurement_period_day(), week: m.procurement_period_week(), month: m.procurement_period_month(), year: m.procurement_period_year() })[queue.period] : "";
  $: waiting = queue?.entries.length ?? 0;
  $: sweepErrors = Object.entries(sweep?.last?.errors ?? {});
</script>

<section data-testid="procurement-card" class="rounded-card border border-default bg-card p-4.5">
  <div class="flex items-start justify-between gap-3">
    <p class="font-mono text-mono-label uppercase text-subtle">{$locale && m.procurement_title()}</p>
    <Button variant="ghost" disabled={starting || sweep?.running} on:click={sweepNow}>
      {$locale && (sweep?.running ? m.procurement_sweeping() : m.procurement_sweep_now())}
    </Button>
  </div>

  <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-caption">
    <dt class="text-subtle">{$locale && m.procurement_last_sweep()}</dt>
    <dd data-testid="procurement-last-sweep" class="text-heading">
      {#if sweep?.last}
        {$locale && m.procurement_last_sweep_value({ when: rel(sweep.last.read_at), rows: sweep.last.rows, requests: sweep.last.requests })}
      {:else}
        {$locale && m.procurement_never()}
      {/if}
    </dd>
    <dt class="text-subtle">{$locale && m.procurement_next_sweep()}</dt>
    <dd class="text-heading">
      {#if sweep?.running}
        {$locale && m.procurement_sweeping()}
      {:else if sweep?.next_at}
        {rel(sweep.next_at)}
      {:else}
        <span class="text-subtle">—</span>
      {/if}
    </dd>
    <dt class="text-subtle">{$locale && m.procurement_queue()}</dt>
    <dd data-testid="procurement-queue" class="text-heading">
      {#if queue}
        {$locale && m.procurement_queue_value({ waiting, left: queue.budget_left, budget: queue.budget, period: periodLabel })}
      {:else}
        <span class="text-subtle">—</span>
      {/if}
    </dd>
    <dt class="text-subtle">{$locale && m.procurement_next_search()}</dt>
    <dd data-testid="procurement-next-search" class="text-heading">
      {#if queue?.running}
        {$locale && m.procurement_searching()}
      {:else if queue?.next_search_at}
        {rel(queue.next_search_at)}{#if !queue.open}<span class="text-subtle"> · {$locale && m.procurement_outside_windows()}</span>{/if}
      {:else if waiting === 0}
        <span class="text-subtle">{$locale && m.procurement_nothing_waiting()}</span>
      {:else}
        <span class="text-subtle">—</span>
      {/if}
    </dd>
  </dl>

  {#if sweepErrors.length > 0 || sweep?.last_error}
    <p class="mt-2 text-caption text-warn">
      {$locale && (sweep?.last_error ? m.procurement_sweep_failed({ error: sweep.last_error }) : m.procurement_sweep_partial({ categories: sweepErrors.map(([c]) => c).join(", ") }))}
    </p>
  {/if}

  {#if waiting > 0 && queue}
    <ul class="mt-2.5 space-y-0.5 border-t border-divider pt-2" data-testid="procurement-entries">
      <!-- An anime can wait for an episode search and its OP/ED search at once (decisions/211). -->
      {#each queue.entries.slice(0, 5) as e (e.reason + ":" + e.media_id)}
        <li class="flex justify-between gap-2 text-caption">
          {#if e.reason === "book"}
            <!-- A MANGA id: no anime page holds it. -->
            <span class="truncate text-heading">{e.name}</span>
          {:else}
            <a href={"#/status/" + e.media_id} class="truncate text-heading hover:underline">{e.name}</a>
          {/if}
          <span class="shrink-0 font-mono text-subtle">{$locale && reasonLabel(e)}</span>
        </li>
      {/each}
      {#if waiting > 5}
        <li class="text-caption text-subtle">{$locale && m.procurement_more({ count: waiting - 5 })}</li>
      {/if}
    </ul>
  {/if}
</section>
