<script lang="ts">
  // The criteria lists the Priorities page edits, for one queue or for several queues edited
  // together. It never keeps the ranking: every edit goes back to the page as `change` with the
  // one list it touched, and the page gives that list to every queue being edited.
  //
  // A ranking has shared lists (resolutions, the families' order, the block list) and one ranking
  // per source family, BD, WEB and DVD & TV (decisions/195). The shared lists come first; the
  // family tabs below them pick which family's own lists show.
  import { createEventDispatcher } from "svelte";
  import type { Priorities } from "../lib/api/client.js";
  import Checkbox from "./ui/Checkbox.svelte";
  import { PRESETS } from "../lib/domain/priorityPresets.js";
  import {
    FAMILIES,
    FAMILY_CRITERIA,
    FAMILY_LISTS,
    familyKey,
    familyOf,
    getList,
    leaf,
    type Family,
    type ListKey,
  } from "../lib/domain/priorityLists.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";

  export let ranking: Priorities;
  export let defaults: Priorities | null;
  /** The ignore list is the default queue's alone: every queue shares it (decisions/164). */
  export let showIgnore = true;
  /** Lists that differ between the queues edited together, and the line that says so. */
  export let differs: ListKey[] = [];
  export let differsNote = "";
  /** A line under the block list: with several queues ticked, a change to it reaches one list. */
  export let ignoreNote = "";

  // `preset` is its own event: with several queues edited together, each queue's own list is
  // promoted, so a token one of them added by hand isn't lost (decisions/070).
  const dispatch = createEventDispatcher<{
    change: { key: ListKey; list: string[] };
    preset: { key: ListKey; first: string[] };
  }>();

  /** The family whose own lists show. */
  let family: Family = "bd";

  const LABELS: Record<string, () => string> = {
    resolutions: m.priorities_list_resolutions,
    families: m.priorities_list_families,
    ignore_list: m.priorities_list_ignore_list,
    criteria_order: m.priorities_list_criteria_order,
    sources: m.priorities_list_sources,
    fansubs: m.priorities_list_fansubs,
    codecs: m.priorities_list_codecs,
    audio: m.priorities_list_audio,
    languages: m.priorities_list_languages,
  };

  // A fixed line instead of a tooltip: tooltips don't exist on touch, and this screen is used on
  // the phone.
  const NOTES: Record<string, () => string> = {
    resolutions: m.priorities_note_resolutions,
    families: m.priorities_note_families,
    criteria_order: m.priorities_note_criteria_order,
    sources: m.priorities_note_sources,
    codecs: m.priorities_note_codecs,
    languages: m.priorities_note_languages,
  };

  const FAMILY_NAMES: Record<Family, () => string> = {
    bd: m.priorities_family_bd,
    web: m.priorities_family_web,
    dvd_tv: m.priorities_family_dvd_tv,
  };

  // Closed sets: the backend skips a criterion, a family or a source it doesn't know, and every
  // one already shows, checked or not, so there's nothing to add and free text would only produce
  // inert config. The languages are the three a release name reads as (decisions/233).
  const CLOSED = new Set(["criteria_order", "families", "sources", "languages"]);

  $: T = $locale && {
    resetList: m.priorities_reset_list(),
    addPlaceholder: m.priorities_add_placeholder(),
    shared: m.priorities_shared_title(),
    familyTitle: m.priorities_family_title(),
    familyHint: m.priorities_family_hint(),
    label: (key: ListKey) => LABELS[leaf(key)](),
    note: (key: ListKey) => NOTES[leaf(key)]?.() ?? "",
    familyName: (f: Family) => FAMILY_NAMES[f](),
    presets: (key: ListKey) => (PRESETS[leaf(key)] ?? []).map((p) => ({ ...p, label: p.label(), desc: p.desc() })),
  };

  $: sharedKeys = (["resolutions", "families", "ignore_list"] as ListKey[]).filter((k) => showIgnore || k !== "ignore_list");
  $: familyKeys = FAMILY_LISTS.map((l) => familyKey(family, l));
  $: familiesDiffering = new Set(differs.map(familyOf).filter((f): f is Family => f !== null));

  /** Replaces one list of the ranking. */
  function setList(key: ListKey, list: string[]) {
    dispatch("change", { key, list });
  }

  function move(key: ListKey, i: number, dir: -1 | 1) {
    const list = [...getList(ranking, key)];
    const j = i + dir;
    if (j < 0 || j >= list.length) return;
    [list[i], list[j]] = [list[j], list[i]];
    setList(key, list);
  }

  /** The canonical tokens of a list: what the defaults hold there, every criterion for an order. */
  function canonical(key: ListKey, def: Priorities | null): string[] {
    if (leaf(key) === "criteria_order") return FAMILY_CRITERIA;
    if (key === "families") return [...FAMILIES];
    return getList(def, key);
  }

  /**
   * The list's rows: what is saved (checked, in order) followed by the canonical tokens left out
   * (unchecked, at the end). A token missing from the list is already treated as the worst by the
   * backend (`priorityIndex` returns `len(list)`), so "unchecked at the end" is exactly what
   * unchecking means — and nothing disappears from the screen, which was the problem with the X.
   *
   * `custom` = not in the default: what the user typed, plus the inert leftovers of an old
   * config.json (`x265`, `4k`). Only those can be removed for good (decisions/070).
   */
  function rows(key: ListKey, list: string[], def: Priorities | null) {
    const canon = canonical(key, def);
    // The row's key is the token and which copy of it this is: a list set outside the page (the
    // CLI, config.json) can repeat a token, and a repeated key throws and blanks the page. Keyed
    // by token, not by position, so ↑/↓ keeps the focus on the row that moved.
    const copies = new Map<string, number>();
    const rowKey = (item: string) => {
      const copy = copies.get(item) ?? 0;
      copies.set(item, copy + 1);
      return `${copy}:${item}`;
    };
    return [
      ...list.map((item) => ({ key: rowKey(item), item, on: true, custom: !canon.includes(item) })),
      ...canon.filter((v) => !list.includes(v)).map((item) => ({ key: rowKey(item), item, on: false, custom: false })),
    ];
  }

  /** What a row shows: a family by its name, every other token as it is. */
  function shownItem(key: ListKey, item: string): string {
    if (key === "families" && (FAMILIES as readonly string[]).includes(item)) return FAMILY_NAMES[item as Family]();
    return item;
  }

  function toggle(key: ListKey, item: string, on: boolean) {
    const list = getList(ranking, key);
    setList(key, on ? [...list, item] : list.filter((v) => v !== item));
  }

  function remove(key: ListKey, i: number) {
    setList(key, getList(ranking, key).filter((_, idx) => idx !== i));
  }

  let newItem: Record<string, string> = {};

  function add(key: ListKey) {
    const v = (newItem[key] ?? "").trim().toLowerCase();
    const list = getList(ranking, key);
    if (!v || list.includes(v)) return;
    setList(key, [...list, v]);
    newItem[key] = "";
  }

  function preset(key: ListKey, first: string[]) {
    dispatch("preset", { key, first });
  }

  function resetList(key: ListKey) {
    if (!defaults) return;
    setList(key, [...getList(defaults, key)]);
  }
</script>

{#snippet listCard(key: ListKey)}
  {#if T}
    {@const list = getList(ranking, key)}
    {@const items = rows(key, list, defaults)}
    {@const presets = T.presets(key)}
    {@const label = T.label(key)}
    <div class="flex flex-col rounded-card border border-default bg-sunken" data-testid="list-{key}">
      <div class="flex flex-col gap-3 p-5">
        <div class="flex items-center justify-between">
          <h2 class="text-sm font-semibold text-subtle uppercase tracking-wider">{label}</h2>
          <button
            type="button"
            on:click={() => resetList(key)}
            class="text-xs font-medium text-subtle hover:text-heading transition-colors"
          >
            {T.resetList}
          </button>
        </div>

        {#if differsNote && differs.includes(key)}
          <p class="text-xs text-warn">{differsNote}</p>
        {/if}
        {#if ignoreNote && key === "ignore_list"}
          <p class="text-xs text-warn">{ignoreNote}</p>
        {/if}

        {#if presets.length > 0}
          <div class="flex flex-wrap gap-2">
            {#each presets as p (p.key)}
              <button
                type="button"
                on:click={() => preset(key, p.first)}
                title={p.desc}
                class="px-3 py-1.5 rounded-md border border-default text-body hover:bg-control text-xs font-medium transition-colors"
              >
                {p.label}
              </button>
            {/each}
          </div>
        {/if}

        {#if items.length > 0}
          <ol class="flex flex-col gap-1.5">
            {#each items as row, i (row.key)}
              {@const shown = shownItem(key, row.item)}
              <li class="flex items-center gap-2 bg-card rounded-md px-3 py-1.5 {row.on ? '' : 'opacity-50'}">
                <Checkbox
                  checked={row.on}
                  disabled={row.custom}
                  label={$locale && (row.custom ? m.priorities_item_custom({ item: shown }) : m.priorities_item_use({ item: shown }))}
                  labelHidden
                  on:change={() => toggle(key, row.item, !row.on)}
                />
                <span class="text-xs text-subtle w-5 text-right">{row.on ? i + 1 : ""}</span>
                <span class="flex-1 text-sm text-heading">{shown}</span>
                {#if row.on}
                  <button
                    type="button"
                    on:click={() => move(key, i, -1)}
                    disabled={i === 0}
                    aria-label={$locale && m.priorities_move_up({ item: shown })}
                    class="text-subtle hover:text-heading disabled:opacity-30 disabled:cursor-not-allowed transition-colors"
                  >
                    ↑
                  </button>
                  <button
                    type="button"
                    on:click={() => move(key, i, 1)}
                    disabled={i === list.length - 1}
                    aria-label={$locale && m.priorities_move_down({ item: shown })}
                    class="text-subtle hover:text-heading disabled:opacity-30 disabled:cursor-not-allowed transition-colors"
                  >
                    ↓
                  </button>
                {/if}
                {#if row.custom}
                  <button
                    type="button"
                    on:click={() => remove(key, i)}
                    aria-label={$locale && m.priorities_remove({ item: shown })}
                    class="text-subtle hover:text-danger transition-colors"
                  >
                    <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                      <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"/>
                    </svg>
                  </button>
                {/if}
              </li>
            {/each}
          </ol>
        {/if}

        {#if T.note(key)}
          <p class="text-xs text-subtle">{T.note(key)}</p>
        {/if}

        {#if !CLOSED.has(leaf(key))}
          <div class="flex gap-2">
            <input
              type="text"
              bind:value={newItem[key]}
              placeholder={T.addPlaceholder}
              aria-label={`${T.addPlaceholder} (${label})`}
              class="flex-1 block rounded-md border-default bg-control text-heading shadow-xs focus:border-accent sm:text-sm px-3 py-2"
              on:keydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); add(key); } }}
            />
            <button
              type="button"
              on:click={() => add(key)}
              aria-label={`${T.addPlaceholder} (${label})`}
              class="inline-flex items-center px-3 py-2 rounded-md border border-default text-body hover:bg-control text-sm font-medium transition-colors"
            >
              +
            </button>
          </div>
        {/if}
      </div>
    </div>
  {/if}
{/snippet}

{#if T}
  <div class="space-y-4">
    <h3 class="text-base font-semibold text-heading">{T.shared}</h3>
    {#each sharedKeys as key (key)}
      {@render listCard(key)}
    {/each}

    <div class="space-y-2 pt-2" data-testid="family-rankings">
      <h3 class="text-base font-semibold text-heading">{T.familyTitle}</h3>
      <p class="text-xs text-subtle">{T.familyHint}</p>
      <div role="radiogroup" aria-label={T.familyTitle} class="flex flex-wrap gap-2">
        {#each FAMILIES as f (f)}
          <button
            type="button"
            role="radio"
            aria-checked={family === f}
            on:click={() => (family = f)}
            class="px-3 py-1.5 rounded-md border text-sm font-medium transition-colors {family === f
              ? 'border-accent bg-accent-tint/16 text-heading'
              : 'border-default text-body hover:bg-control'}"
          >
            {T.familyName(f)}{#if familiesDiffering.has(f)}<span class="text-warn" aria-hidden="true"> •</span>{/if}
          </button>
        {/each}
      </div>
    </div>
    {#each familyKeys as key (key)}
      {@render listCard(key)}
    {/each}
  </div>
{/if}
