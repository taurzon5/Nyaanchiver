<script lang="ts">
  // The search queue's time windows (decisions/191): the hours it may search in, local time. No
  // window = any time. A window ending before it starts runs past midnight; days empty = every day.
  import { createEventDispatcher } from "svelte";
  import Button from "./ui/Button.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import type { SearchWindow } from "../lib/api/client.js";

  export let windows: SearchWindow[] = [];
  export let idPrefix = "search-windows";

  const dispatch = createEventDispatcher<{ change: SearchWindow[] }>();
  const DAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];

  function update(next: SearchWindow[]): void {
    windows = next;
    dispatch("change", next);
  }

  function setField(i: number, field: "from" | "to", value: string): void {
    update(windows.map((w, k) => (k === i ? { ...w, [field]: value } : w)));
  }

  function toggleDay(i: number, day: string): void {
    update(
      windows.map((w, k) => {
        if (k !== i) return w;
        const days = w.days ?? [];
        const next = days.includes(day) ? days.filter((d) => d !== day) : [...days, day];
        return { ...w, days: DAYS.filter((d) => next.includes(d)) };
      }),
    );
  }
</script>

<div class="space-y-2" data-testid={idPrefix}>
  {#if windows.length === 0}
    <p class="text-caption text-subtle">{$locale && m.config_search_windows_none()}</p>
  {/if}
  {#each windows as w, i (i)}
    <div class="flex flex-wrap items-center gap-2 rounded-field border border-default p-2">
      <label class="sr-only" for={`${idPrefix}-from-${i}`}>{$locale && m.config_search_window_from()}</label>
      <input id={`${idPrefix}-from-${i}`} type="time" class="rounded-field border border-default bg-control px-2 py-1 text-copy text-body" value={w.from} on:change={(e) => setField(i, "from", e.currentTarget.value)} />
      <span class="text-caption text-subtle">–</span>
      <label class="sr-only" for={`${idPrefix}-to-${i}`}>{$locale && m.config_search_window_to()}</label>
      <input id={`${idPrefix}-to-${i}`} type="time" class="rounded-field border border-default bg-control px-2 py-1 text-copy text-body" value={w.to} on:change={(e) => setField(i, "to", e.currentTarget.value)} />
      <span class="flex flex-wrap gap-1">
        {#each DAYS as d}
          <label class="flex items-center gap-0.5 text-caption text-body">
            <input type="checkbox" checked={(w.days ?? []).includes(d)} on:change={() => toggleDay(i, d)} />{d}
          </label>
        {/each}
      </span>
      <Button variant="ghost" on:click={() => update(windows.filter((_, k) => k !== i))}>{$locale && m.config_search_window_remove()}</Button>
    </div>
  {/each}
  <Button variant="ghost" on:click={() => update([...windows, { from: "08:00", to: "23:00" }])}>{$locale && m.config_search_window_add()}</Button>
  <p class="text-caption text-subtle">{$locale && m.config_search_windows_hint()}</p>
</div>
