<script lang="ts">
  import { onDestroy, onMount, tick } from "svelte";
  import {
    getConfig,
    updatePriorities,
    getPriorityDefaults,
    getQueues,
    createQueue,
    renameQueue,
    orderQueues,
    deleteQueue,
    updateQueuePriorities,
    setQueueNyaaSections,
    setQueueRightAway,
    setQueueLimits,
    setQueueOPED,
    clearQueueNyaaSections,
    type Config,
    type Priorities,
    type Queue,
    type QueueLimits,
  } from "../lib/api/client.js";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import PriorityListsEditor from "../components/PriorityListsEditor.svelte";
  import { DEFAULT_QUEUE_ID } from "../lib/domain/queues.js";
  import Loading from "../components/Loading.svelte";
  import Checkbox from "../components/ui/Checkbox.svelte";
  import Toggle from "../components/ui/Toggle.svelte";
  import NyaaSectionsEditor from "../components/NyaaSectionsEditor.svelte";
  import { normalizeSections, summarizeSections, type NyaaCategory, type NyaaSections } from "../lib/domain/nyaaSections.js";
  import { toast } from "../lib/stores/toast.js";
  import { applyPreset } from "../lib/domain/priorityPresets.js";
  import { getList, LIST_KEYS, withList, type ListKey } from "../lib/domain/priorityLists.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { setUnsaved, snapshot } from "../lib/stores/unsavedChanges.js";
  import PageHeader from "../components/shell/PageHeader.svelte";

  $: T = $locale && {
    title: m.priorities_title(),
    subtitle: m.priorities_subtitle(),
    loading: m.priorities_loading(),
    resetAll: m.priorities_reset_all(),
    save: m.priorities_save(),
    saving: m.priorities_saving(),
  };

  let config: Config | null = null;
  let defaults: Priorities | null = null;
  let loading = true;
  let saving = false;

  // The download queues (decisions/164): each ranks with its own criteria. The default queue's are
  // config.json's priorities, saved through PUT /config/priorities as before; the others through
  // their queue. The page lists the queues first. A click on a queue opens its criteria; ticking
  // queues (or Select all) edits them together: a change to a list gives that list to every queue
  // ticked, and the lists left alone stay each queue's own. With a single queue (or none readable)
  // its criteria are open from the start.
  let queues: Queue[] = [];
  let selection: string[] = [DEFAULT_QUEUE_ID];
  let rankings: Record<string, Priorities> = {};
  // What was loaded (or last saved), per queue: dirty means "differs from it", so undoing a change
  // clears it.
  let baselines: Record<string, string> = {};
  let newQueueName = "";
  let renaming: string | null = null;
  let renameValue = "";
  let deleting: Queue | null = null;
  let deleteOpen = false;

  $: several = queues.length > 1;
  // The queues being edited, in the queues' order; the first one's lists are the ones shown.
  $: editing = queues.length > 0 ? queues.filter((q) => selection.includes(q.id)) : [];
  $: editingIds = queues.length > 0 ? editing.map((q) => q.id) : selection;
  $: current = editingIds.length > 0 ? (rankings[editingIds[0]] ?? null) : null;
  // What the editor shows: the first queue's lists, with the block list always the default
  // queue's. Another queue's copy is never read (decisions/164), and Default may sit below it.
  $: shown = current && editingIds.includes(DEFAULT_QUEUE_ID) ? { ...current, ignore_list: rankings[DEFAULT_QUEUE_ID].ignore_list } : current;
  $: differs = listsThatDiffer(editingIds, rankings);
  $: changedRankings = Object.keys(rankings).filter((id) => snapshot(rankings[id]) !== baselines[id]);

  // Each queue's own Nyaa categories (decisions/180): null follows the global setting, and the
  // default queue always does, so it has no entry. Saved with the rankings, per queue.
  let sections: Record<string, NyaaSections | null> = {};
  let sectionBaselines: Record<string, string> = {};
  $: changedSections = Object.keys(sections).filter((id) => snapshot(sections[id]) !== sectionBaselines[id]);
  // Each queue's own right-away download for airing anime (decisions/193): null follows the
  // global setting; saved with the rankings, per queue, like the categories.
  let rightAway: Record<string, boolean | null> = {};
  let rightAwayBaselines: Record<string, boolean | null> = {};
  $: changedRightAway = Object.keys(rightAway).filter((id) => rightAway[id] !== rightAwayBaselines[id]);
  // Each queue's own size ceilings and seeders floor (decisions/197): null follows every global
  // value, a field left out follows that one. Saved with the rankings, per queue.
  let limits: Record<string, QueueLimits | null> = {};
  let limitBaselines: Record<string, string> = {};
  $: changedLimits = Object.keys(limits).filter((id) => snapshot(limits[id]) !== limitBaselines[id]);
  $: shownLimits = sectionIds.length > 0 ? limits[sectionIds[0]] ?? null : null;
  type LimitKey = keyof QueueLimits;
  /** A change gives that one limit to every queue edited; an empty field follows the global one. */
  function setLimit(key: LimitKey, raw: string): void {
    const v = raw.trim() === "" ? undefined : Number(raw);
    for (const id of sectionIds) {
      const next: QueueLimits = { ...(limits[id] ?? {}), [key]: v };
      if (v === undefined) delete next[key];
      limits[id] = Object.keys(next).length > 0 ? next : null;
    }
    limits = limits;
  }
  // Each queue's own creditless opening/ending download (decisions/211), saved the same way.
  let opEd: Record<string, boolean | null> = {};
  let opEdBaselines: Record<string, boolean | null> = {};
  $: changedOpEd = Object.keys(opEd).filter((id) => opEd[id] !== opEdBaselines[id]);
  $: shownOpEd = sectionIds.length > 0 ? opEd[sectionIds[0]] ?? null : null;
  function setOpEd(value: string): void {
    const v = value === "on" ? true : value === "off" ? false : null;
    for (const id of sectionIds) opEd[id] = v;
    opEd = opEd;
  }
  $: changed = [...new Set([...changedRankings, ...changedSections, ...changedRightAway, ...changedLimits, ...changedOpEd])];
  $: shownRightAway = sectionIds.length > 0 ? rightAway[sectionIds[0]] ?? null : null;
  function setRightAway(value: string): void {
    const v = value === "on" ? true : value === "off" ? false : null;
    for (const id of sectionIds) rightAway[id] = v;
    rightAway = rightAway;
  }
  $: globalSections = normalizeSections(config?.nyaa_sections);
  $: globalSummary = ($locale && summarizeSections(globalSections, categoryLabel, m.nyaa_trusted_only())) || "";
  // The queues edited that can have their own; the first one's show.
  $: sectionIds = editingIds.filter((id) => id !== DEFAULT_QUEUE_ID && id in sections);
  $: shownSections = sectionIds.length > 0 ? sections[sectionIds[0]] : null;
  $: sectionsDiffer = sectionIds.some((id) => snapshot(sections[id]) !== snapshot(sections[sectionIds[0]]));
  $: sectionsSummary =
    ($locale &&
      (shownSections
        ? summarizeSections(shownSections, categoryLabel, m.nyaa_trusted_only())
        : `${m.queues_sections_global()}: ${globalSummary}`)) ||
    "";

  const categoryLabel = (c: NyaaCategory) =>
    ({ english: m.nyaa_category_english(), "non-english": m.nyaa_category_non_english(), raw: m.nyaa_category_raw() })[c];

  /**
   * Turned on, a queue edited that follows the global categories starts from them; one that has
   * its own keeps them. Turned off, every queue edited follows the global ones again.
   */
  function setOwn(on: boolean) {
    for (const id of sectionIds) sections[id] = on ? (sections[id] ?? { ...globalSections }) : null;
    sections = sections;
  }

  /**
   * A change gives only the part changed (the categories, or trusted-only) to every queue edited;
   * the other part stays each queue's own, as with the ranking lists (decisions/164).
   */
  function setSections(next: NyaaSections) {
    const first = shownSections ?? globalSections;
    const categoriesChanged = snapshot(next.categories) !== snapshot(first.categories);
    for (const id of sectionIds) {
      const own = sections[id] ?? { ...globalSections };
      sections[id] = categoriesChanged
        ? { ...own, categories: [...next.categories] }
        : { ...own, trusted_only: next.trusted_only };
    }
    sections = sections;
  }
  $: setUnsaved("priorities", changed.length > 0, save);
  onDestroy(() => setUnsaved("priorities", false));

  const clone = (p: Priorities): Priorities => JSON.parse(JSON.stringify(p));

  async function load() {
    try {
      loading = true;
      const [c, d] = await Promise.all([getConfig(), getPriorityDefaults()]);
      config = c;
      defaults = d;
      rankings = { [DEFAULT_QUEUE_ID]: clone(c.priorities) };
      try {
        queues = (await getQueues()) ?? [];
      } catch {
        queues = [];
      }
      for (const q of queues) {
        if (!q.default) rankings[q.id] = clone(q.priorities);
        if (!q.default) sections[q.id] = q.nyaa_sections ? normalizeSections(q.nyaa_sections) : null;
        if (!q.default) rightAway[q.id] = q.right_away ?? null;
        if (!q.default) limits[q.id] = q.limits ?? null;
        if (!q.default) opEd[q.id] = q.op_ed ?? null;
      }
      limitBaselines = Object.fromEntries(Object.entries(limits).map(([id, l]) => [id, snapshot(l)]));
      rightAwayBaselines = { ...rightAway };
      opEdBaselines = { ...opEd };
      sectionBaselines = Object.fromEntries(Object.entries(sections).map(([id, s]) => [id, snapshot(s)]));
      baselines = Object.fromEntries(Object.entries(rankings).map(([id, p]) => [id, snapshot(p)]));
      selection = queues.length > 1 ? [] : [DEFAULT_QUEUE_ID];
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.priorities_toast_load_error());
    } finally {
      loading = false;
    }
  }

  /**
   * The lists (the shared block list aside) whose value isn't the same in every queue edited. A
   * family's lists count one by one ("bd.fansubs"), so a family's tab can say which of its lists
   * differ (decisions/195).
   */
  function listsThatDiffer(ids: string[], all: Record<string, Priorities>): ListKey[] {
    if (ids.length < 2) return [];
    const first = all[ids[0]];
    if (!first) return [];
    return LIST_KEYS.filter(
      (key) => key !== "ignore_list" && ids.some((id) => all[id] && snapshot(getList(all[id], key)) !== snapshot(getList(first, key))),
    );
  }

  /**
   * Gives the list to every queue edited. The block list is the default queue's alone (every queue
   * shares it): it goes to that queue only.
   */
  function setList(key: ListKey, list: string[]) {
    for (const id of editingIds) {
      if (key === "ignore_list" && id !== DEFAULT_QUEUE_ID) continue;
      rankings[id] = withList(rankings[id], key, list);
    }
    rankings = rankings;
  }

  /** A preset promotes tokens in each queue's own list, so none loses one it added by hand. */
  function applyListPreset(key: ListKey, first: string[]) {
    for (const id of editingIds) {
      rankings[id] = withList(rankings[id], key, applyPreset(getList(rankings[id], key), first));
    }
    rankings = rankings;
  }

  /** Opens a queue's criteria alone, or closes them when they are the only ones open. */
  async function openQueue(id: string) {
    if (selection.length === 1 && selection[0] === id) {
      if (several) selection = [];
      return;
    }
    selection = [id];
    await tick();
    document.getElementById("queue-criteria")?.scrollIntoView?.({ block: "start", behavior: "smooth" });
  }

  function toggleQueue(id: string) {
    selection = selection.includes(id) ? selection.filter((x) => x !== id) : [...selection, id];
  }

  function selectAll(on: boolean) {
    selection = on ? queues.map((q) => q.id) : [];
  }

  async function addQueue() {
    const name = newQueueName.trim();
    if (!name) return;
    try {
      const q = await createQueue(name);
      queues = [...queues, q];
      rankings[q.id] = clone(q.priorities);
      baselines[q.id] = snapshot(rankings[q.id]);
      rankings = rankings;
      sections[q.id] = null;
      sectionBaselines[q.id] = snapshot(null);
      sections = sections;
      limits[q.id] = null;
      limitBaselines[q.id] = snapshot(null);
      limits = limits;
      newQueueName = "";
      selection = [q.id];
      toast.success(m.queues_toast_created({ name: q.name }));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.queues_toast_error());
    }
  }

  async function moveQueue(i: number, dir: -1 | 1) {
    const j = i + dir;
    if (j < 0 || j >= queues.length) return;
    const next = [...queues];
    [next[i], next[j]] = [next[j], next[i]];
    try {
      await orderQueues(next.map((q) => q.id));
      queues = next;
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.queues_toast_error());
    }
  }

  function startRename(q: Queue) {
    renaming = q.id;
    renameValue = q.name;
  }

  async function saveRename(q: Queue) {
    const name = renameValue.trim();
    renaming = null;
    if (!name || name === q.name) return;
    try {
      await renameQueue(q.id, name);
      queues = queues.map((x) => (x.id === q.id ? { ...x, name } : x));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.queues_toast_error());
    }
  }

  async function confirmDelete() {
    const q = deleting;
    deleting = null;
    if (!q) return;
    try {
      const { moved_to_default } = await deleteQueue(q.id);
      queues = queues.filter((x) => x.id !== q.id);
      delete rankings[q.id];
      delete baselines[q.id];
      rankings = rankings;
      delete sections[q.id];
      delete sectionBaselines[q.id];
      sections = sections;
      delete rightAway[q.id];
      delete rightAwayBaselines[q.id];
      rightAway = rightAway;
      delete limits[q.id];
      delete limitBaselines[q.id];
      limits = limits;
      delete opEd[q.id];
      delete opEdBaselines[q.id];
      opEd = opEd;
      selection = queues.length > 1 ? selection.filter((x) => x !== q.id) : [DEFAULT_QUEUE_ID];
      toast.success(m.queues_toast_deleted({ name: q.name, count: moved_to_default }));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.queues_toast_error());
    }
  }

  function resetAll() {
    if (!defaults) return;
    // A queue's ignore list is not its own: reset only touches what it ranks with.
    for (const id of editingIds) {
      rankings[id] = id === DEFAULT_QUEUE_ID ? clone(defaults) : { ...clone(defaults), ignore_list: rankings[id].ignore_list };
    }
    rankings = rankings;
  }

  async function save() {
    try {
      saving = true;
      // Only the lists: a full save would also run the folder and client checks (an unplugged
      // drive elsewhere would refuse a reorder). Every queue with a change is saved.
      for (const id of changedRankings) {
        if (id === DEFAULT_QUEUE_ID) await updatePriorities(rankings[id]);
        else await updateQueuePriorities(id, rankings[id]);
        baselines[id] = snapshot(rankings[id]);
      }
      baselines = baselines;
      for (const id of changedSections) {
        const own = sections[id];
        if (own) await setQueueNyaaSections(id, own);
        else await clearQueueNyaaSections(id);
        sectionBaselines[id] = snapshot(own);
      }
      sectionBaselines = sectionBaselines;
      for (const id of changedRightAway) {
        await setQueueRightAway(id, rightAway[id]);
        rightAwayBaselines[id] = rightAway[id];
      }
      rightAwayBaselines = rightAwayBaselines;
      for (const id of changedLimits) {
        await setQueueLimits(id, limits[id]);
        limitBaselines[id] = snapshot(limits[id]);
      }
      limitBaselines = limitBaselines;
      for (const id of changedOpEd) {
        await setQueueOPED(id, opEd[id]);
        opEdBaselines[id] = opEd[id];
      }
      opEdBaselines = opEdBaselines;
      toast.success(m.priorities_toast_saved());
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.priorities_toast_save_error());
    } finally {
      saving = false;
    }
  }

  onMount(load);
</script>

<div class="space-y-6">
  <!-- Reset and Save sit in the pinned header, in reach from anywhere in the lists. -->
  <PageHeader title={(T && T.title) || ""} subtitle={(T && T.subtitle) || ""}>
    {#if !loading && config && rankings[DEFAULT_QUEUE_ID] && T}
      {#if current}
        <button
          type="button"
          on:click={resetAll}
          disabled={saving}
          class="inline-flex items-center gap-2 px-4 py-2 rounded-lg border border-default text-body hover:bg-control font-medium text-sm transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {T.resetAll}
        </button>
      {/if}
      <button
        type="button"
        on:click={save}
        disabled={saving}
        class="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-accent text-on-accent hover:opacity-90 font-medium text-sm transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
      >
        {saving ? T.saving : T.save}
      </button>
    {/if}
  </PageHeader>

  {#if loading}
    <Loading message={(T && T.loading) || ""} />
  {:else if config && rankings[DEFAULT_QUEUE_ID] && T}
    {#if queues.length > 0}
      <div class="flex flex-col gap-3 rounded-card border border-default bg-sunken p-5" data-testid="queues">
        <div>
          <h2 class="text-sm font-semibold text-subtle uppercase tracking-wider">{$locale && m.queues_title()}</h2>
          <p class="mt-1 text-xs text-subtle">{$locale && m.queues_hint()}</p>
        </div>
        {#if several}
          <div class="px-3">
            <Checkbox
              checked={editing.length === queues.length}
              indeterminate={editing.length > 0 && editing.length < queues.length}
              label={$locale && m.queues_select_all()}
              on:change={() => selectAll(editing.length !== queues.length)}
            />
          </div>
        {/if}
        <ol class="flex flex-col gap-1.5">
          {#each queues as q, i (q.id)}
            {@const open = editingIds.includes(q.id)}
            <li
              class="flex flex-wrap items-center gap-2 bg-card rounded-md border px-3 py-1.5 {open ? 'border-accent' : 'border-transparent'}"
            >
              {#if several}
                <!-- Ticking queues edits them together; the name below opens one queue alone. -->
                <Checkbox
                  checked={open}
                  label={$locale && m.queues_select({ name: q.name })}
                  labelHidden
                  on:change={() => toggleQueue(q.id)}
                />
              {/if}
              <span class="text-xs text-subtle w-5 text-right">{i + 1}</span>
              {#if renaming === q.id}
                <input
                  type="text"
                  bind:value={renameValue}
                  aria-label={$locale && m.queues_rename_label({ name: q.name })}
                  class="flex-1 min-w-0 rounded-md border-default bg-control text-heading text-sm px-2 py-1"
                  on:keydown={(e) => { if (e.key === "Enter") { e.preventDefault(); saveRename(q); } if (e.key === "Escape") renaming = null; }}
                />
                <button type="button" class="text-xs font-medium text-accent" on:click={() => saveRename(q)}>{$locale && m.queues_rename_save()}</button>
              {:else}
                {@const count = $locale && (q.default ? m.queues_default_count() : m.queues_count({ count: q.animes.length }))}
                <!-- The row's name opens the queue's criteria alone, below the list; the queues
                     being edited are the rows with the accent border. -->
                <button
                  type="button"
                  on:click={() => openQueue(q.id)}
                  aria-expanded={open}
                  aria-controls="queue-criteria"
                  aria-label={$locale && m.queues_open({ name: q.name })}
                  class="flex flex-1 min-w-0 items-center gap-2 text-left"
                >
                  <!-- On a phone the count and the Unsaved chip go under the name: beside it, "Every
                       anime not in another queue" left the name a few letters and ran over Rename. -->
                  <span class="min-w-0 flex-1">
                    <span class="flex min-w-0 items-center gap-2">
                      <span class="min-w-0 truncate text-sm text-heading">{q.name}</span>
                      {#if changed.includes(q.id)}
                        <span class="hidden shrink-0 rounded-full bg-control px-1.5 text-[11px] text-subtle sm:inline">{$locale && m.queues_unsaved()}</span>
                      {/if}
                    </span>
                    <span class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 sm:hidden">
                      <span class="min-w-0 text-xs text-subtle">{count}</span>
                      {#if changed.includes(q.id)}
                        <span class="shrink-0 rounded-full bg-control px-1.5 text-[11px] text-subtle">{$locale && m.queues_unsaved()}</span>
                      {/if}
                    </span>
                  </span>
                  <span class="hidden shrink-0 text-xs text-subtle sm:inline">{count}</span>
                  <span class="shrink-0 text-xs font-medium {open ? 'text-accent' : 'text-subtle'}" aria-hidden="true">
                    <span class="hidden sm:inline">{$locale && m.queues_criteria()}</span> {open ? "▾" : "▸"}
                  </span>
                </button>
                <button type="button" class="text-xs font-medium text-subtle hover:text-heading" on:click={() => startRename(q)}>{$locale && m.queues_rename()}</button>
              {/if}
              <button
                type="button"
                on:click={() => moveQueue(i, -1)}
                disabled={i === 0}
                aria-label={$locale && m.queues_move_up({ name: q.name })}
                class="text-subtle hover:text-heading disabled:opacity-30 disabled:cursor-not-allowed transition-colors"
              >↑</button>
              <button
                type="button"
                on:click={() => moveQueue(i, 1)}
                disabled={i === queues.length - 1}
                aria-label={$locale && m.queues_move_down({ name: q.name })}
                class="text-subtle hover:text-heading disabled:opacity-30 disabled:cursor-not-allowed transition-colors"
              >↓</button>
              {#if !q.default}
                <button
                  type="button"
                  on:click={() => { deleting = q; deleteOpen = true; }}
                  aria-label={$locale && m.queues_delete({ name: q.name })}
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
        <form class="flex gap-2" on:submit|preventDefault={addQueue}>
          <input
            type="text"
            bind:value={newQueueName}
            placeholder={$locale && m.queues_new_placeholder()}
            aria-label={$locale && m.queues_new_placeholder()}
            class="flex-1 block rounded-md border-default bg-control text-heading shadow-xs focus:border-accent sm:text-sm px-3 py-2"
          />
          <button
            type="submit"
            disabled={!newQueueName.trim()}
            class="inline-flex items-center px-3 py-2 rounded-md border border-default text-body hover:bg-control text-sm font-medium transition-colors disabled:opacity-50"
          >{$locale && m.queues_add()}</button>
        </form>
      </div>
    {/if}

    {#if current}
      {@const names = editing.map((q) => q.name)}
      <section
        id="queue-criteria"
        class="space-y-4 scroll-mt-4"
        aria-label={$locale && (names.length > 1 ? m.queues_criteria_title_many({ count: names.length }) : m.queues_criteria_title({ name: names[0] ?? "" }))}
      >
        {#if several && names.length > 0}
          <div class="flex items-center justify-between gap-2">
            <h2 class="min-w-0 truncate text-base font-semibold text-heading">
              {$locale && (names.length > 1 ? m.queues_criteria_title_many({ count: names.length }) : m.queues_criteria_title({ name: names[0] }))}
            </h2>
            <button
              type="button"
              on:click={() => (selection = [])}
              class="shrink-0 text-xs font-medium text-subtle hover:text-heading transition-colors"
            >{$locale && m.queues_criteria_close()}</button>
          </div>
        {/if}
        {#if names.length > 1}
          <!-- Loud on purpose: every click below changes several queues at once. -->
          <p role="status" class="rounded-card border border-warn-tint/28 bg-warn-tint/12 px-4 py-3 text-sm text-warn" data-testid="several-queues-note">
            {$locale && m.queues_several_note({ count: names.length, names: names.join(", ") })}
          </p>
        {/if}
        {#if several}
          <!-- Closed by default: most queues follow the global categories (decisions/180). -->
          <details class="group rounded-card border border-default bg-sunken p-4" data-testid="queue-nyaa-sections">
            <summary class="flex cursor-pointer list-none items-center justify-between gap-3">
              <span class="text-sm font-semibold text-heading">{$locale && m.queues_sections_title()}</span>
              <span class="flex min-w-0 items-center gap-2 text-xs text-subtle">
                <span class="truncate">{sectionsSummary}</span>
                <span aria-hidden="true" class="transition-transform group-open:rotate-90">▸</span>
              </span>
            </summary>
            <div class="space-y-3 pt-3">
              {#if editingIds.includes(DEFAULT_QUEUE_ID)}
                <p class="text-xs text-subtle">{$locale && m.queues_sections_default_note({ summary: globalSummary })}</p>
              {/if}
              {#if sectionIds.length > 0}
                <div class="space-y-0.5">
                  <Toggle
                    id="queue-sections-own"
                    describedBy="queue-sections-own-hint"
                    checked={shownSections !== null}
                    label={$locale && m.queues_sections_own()}
                    inline={true}
                    on:change={(e) => setOwn((e.target as HTMLInputElement).checked)}
                  />
                  <p id="queue-sections-own-hint" class="text-xs text-subtle">{$locale && m.queues_sections_own_hint({ summary: globalSummary })}</p>
                </div>
                {#if sectionsDiffer}
                  <p class="text-xs text-warn">{$locale && m.queues_sections_differs({ name: names[0] ?? "" })}</p>
                {/if}
                {#if shownSections}
                  <NyaaSectionsEditor idPrefix="queue-sections" sections={shownSections} on:change={(e) => setSections(e.detail)} />
                {/if}
                <div class="space-y-1">
                  <label for="queue-right-away" class="text-sm font-semibold text-heading">{$locale && m.priorities_right_away()}</label>
                  <select
                    id="queue-right-away"
                    class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                    value={shownRightAway === null ? "global" : shownRightAway ? "on" : "off"}
                    on:change={(e) => setRightAway(e.currentTarget.value)}
                  >
                    <option value="global">{$locale && m.priorities_right_away_global()}</option>
                    <option value="on">{$locale && m.priorities_right_away_on()}</option>
                    <option value="off">{$locale && m.priorities_right_away_off()}</option>
                  </select>
                </div>
                <div class="space-y-2" data-testid="queue-limits">
                  <p class="text-sm font-semibold text-heading">{$locale && m.queues_limits_title()}</p>
                  <p class="text-xs text-subtle">{$locale && m.queues_limits_hint()}</p>
                  {#each [
                    { key: "max_episode_torrent_size_gb", label: m.queues_limits_episode, global: config.max_episode_torrent_size_gb, unit: "GiB" },
                    { key: "max_batch_torrent_size_gb", label: m.queues_limits_pack, global: config.max_batch_torrent_size_gb, unit: "GiB" },
                    { key: "min_seeders", label: m.queues_limits_seeders, global: config.min_seeders, unit: "" },
                  ] as f (f.key)}
                    {@const own = shownLimits?.[f.key as LimitKey]}
                    <label class="flex flex-wrap items-center gap-2 text-sm text-body">
                      <span class="min-w-40 flex-1">{$locale && f.label()}</span>
                      <input
                        type="number"
                        min="0"
                        step={f.unit ? "0.1" : "1"}
                        value={own ?? ""}
                        placeholder={$locale && m.queues_limits_global({ value: String(f.global ?? 0) })}
                        on:change={(e) => setLimit(f.key as LimitKey, e.currentTarget.value)}
                        class="w-40 rounded-field border border-default bg-control px-3 py-1.5 text-copy text-body"
                      />
                      {#if f.unit}<span class="text-xs text-subtle">{f.unit}</span>{/if}
                    </label>
                  {/each}
                </div>
                <div class="space-y-1">
                  <label for="queue-op-ed" class="text-sm font-semibold text-heading">{$locale && m.priorities_op_ed()}</label>
                  <select
                    id="queue-op-ed"
                    class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
                    value={shownOpEd === null ? "global" : shownOpEd ? "on" : "off"}
                    on:change={(e) => setOpEd(e.currentTarget.value)}
                  >
                    <option value="global">{$locale && m.priorities_op_ed_global()}</option>
                    <option value="on">{$locale && m.priorities_op_ed_on()}</option>
                    <option value="off">{$locale && m.priorities_op_ed_off()}</option>
                  </select>
                </div>
              {/if}
            </div>
          </details>
        {/if}
        {#if !editingIds.includes(DEFAULT_QUEUE_ID)}
          <p class="text-xs text-subtle">{$locale && m.queues_ignore_shared()}</p>
        {/if}
        <PriorityListsEditor
          ranking={shown ?? current}
          {defaults}
          showIgnore={editingIds.includes(DEFAULT_QUEUE_ID)}
          {differs}
          differsNote={$locale && names.length > 1 ? m.queues_list_differs({ name: names[0] }) : ""}
          ignoreNote={$locale && names.length > 1 ? m.queues_block_list_one() : ""}
          on:change={(e) => setList(e.detail.key, e.detail.list)}
          on:preset={(e) => applyListPreset(e.detail.key, e.detail.first)}
        />
      </section>
    {:else if several}
      <p class="text-sm text-subtle">{$locale && m.queues_pick_one()}</p>
    {/if}

    <ConfirmDialog
      bind:open={deleteOpen}
      title={$locale && deleting ? m.queues_delete_title({ name: deleting.name }) : ""}
      message={$locale && m.queues_delete_msg()}
      confirmLabel={$locale && m.queues_delete_confirm()}
      cancelLabel={$locale && m.common_cancel()}
      on:confirm={confirmDelete}
    />
  {/if}
</div>
