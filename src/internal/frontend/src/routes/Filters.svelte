<script lang="ts">
  // The filters (decisions/200): named sets of conditions on a release, on the lists made in the
  // app. A release is taken by the highest-priority filter that accepts it; an anime with filters
  // takes nothing they all refuse; an anime in no list a filter uses downloads as before. Each card
  // edits a draft and saves the whole filter.
  import { onMount } from "svelte";
  import {
    createFilter,
    deleteFilter,
    getFilters,
    getLists,
    saveFilter,
    NOT_STATED_MODES,
    type AnimeList,
    type Filter,
    type NumberRange,
    type ValueSet,
  } from "../lib/api/client.js";
  import Button from "../components/ui/Button.svelte";
  import Checkbox from "../components/ui/Checkbox.svelte";
  import ChipsInput from "../components/ui/ChipsInput.svelte";
  import Toggle from "../components/ui/Toggle.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import Loading from "../components/Loading.svelte";
  import { toast } from "../lib/stores/toast.js";
  import { snapshot } from "../lib/stores/unsavedChanges.js";
  import { locale } from "../lib/stores/locale.js";
  import * as m from "../lib/i18n/messages.js";

  type SetKey =
    | "resolutions" | "sources" | "services" | "video_codecs" | "bit_depths"
    | "audio_codecs" | "audio_channels" | "audio_languages" | "subtitle_languages" | "subtitles"
    | "containers" | "release_groups" | "other";

  // The editor's groups, as autobrr's tabs. `logic` marks the fields a release can hold several of.
  const GROUPS: { title: () => string; fields: { key: SetKey; label: () => string; logic?: boolean; hint?: () => string }[] }[] = [
    {
      title: m.filters_group_quality,
      fields: [
        { key: "resolutions", label: m.filters_field_resolutions },
        { key: "sources", label: m.filters_field_sources },
        { key: "services", label: m.filters_field_services },
        { key: "video_codecs", label: m.filters_field_video_codecs },
        { key: "bit_depths", label: m.filters_field_bit_depths },
      ],
    },
    {
      title: m.filters_group_audio,
      fields: [
        { key: "audio_codecs", label: m.filters_field_audio_codecs },
        { key: "audio_channels", label: m.filters_field_audio_channels },
        { key: "audio_languages", label: m.filters_field_audio_languages, logic: true },
        { key: "subtitle_languages", label: m.filters_field_subtitle_languages, logic: true },
        { key: "subtitles", label: m.filters_field_subtitles, hint: m.filters_hint_subtitles },
      ],
    },
    {
      title: m.filters_group_release,
      fields: [
        { key: "release_groups", label: m.filters_field_release_groups, hint: m.filters_hint_wildcards },
        { key: "containers", label: m.filters_field_containers },
        { key: "other", label: m.filters_field_other, logic: true, hint: m.filters_hint_other },
      ],
    },
  ];

  /** A filter with every field the editor binds to present. */
  type Draft = Filter &
    Record<SetKey, ValueSet> & {
      releases: { match: string[]; except: string[]; regex: boolean };
      size_gb_per_episode: NumberRange;
      seeders: NumberRange;
      lists: string[];
    };

  let filters: Filter[] = [];
  let drafts: Record<string, Draft> = {};
  let baselines: Record<string, string> = {};
  let lists: AnimeList[] = [];
  let loading = true;
  let failed = false;
  let newName = "";
  let deleting: Filter | null = null;
  let deleteOpen = false;
  let busy: Record<string, boolean> = {};

  function draftOf(f: Filter): Draft {
    const d = JSON.parse(JSON.stringify(f)) as Draft;
    for (const g of GROUPS) for (const field of g.fields) {
      const v: ValueSet = d[field.key] ?? {};
      d[field.key] = { match: v.match ?? [], except: v.except ?? [], logic: v.logic ?? "any" };
    }
    d.releases = { match: d.releases?.match ?? [], except: d.releases?.except ?? [], regex: d.releases?.regex ?? false };
    d.size_gb_per_episode = d.size_gb_per_episode ?? {};
    d.seeders = d.seeders ?? {};
    d.lists = d.lists ?? [];
    d.kinds = d.kinds ?? [];
    d.when_not_stated = d.when_not_stated ?? "";
    return d;
  }

  /** The draft as the server takes it: empty fields left out. */
  function bodyOf(d: Draft): Filter {
    const out: Filter = { id: d.id, name: d.name, enabled: d.enabled, priority: Number(d.priority) || 0, lists: d.lists, kinds: d.kinds };
    if (d.when_not_stated) out.when_not_stated = d.when_not_stated;
    for (const g of GROUPS) for (const field of g.fields) {
      const v = d[field.key]!;
      if ((v.match?.length ?? 0) + (v.except?.length ?? 0) === 0) continue;
      out[field.key] = { match: v.match, except: v.except, ...(v.logic === "all" ? { logic: "all" } : {}) };
    }
    if ((d.releases?.match?.length ?? 0) + (d.releases?.except?.length ?? 0) > 0) out.releases = d.releases;
    const range = (r: NumberRange | undefined): NumberRange | undefined => {
      const clean: NumberRange = {};
      if (r?.min !== undefined && r.min !== null && String(r.min) !== "") clean.min = Number(r.min);
      if (r?.max !== undefined && r.max !== null && String(r.max) !== "") clean.max = Number(r.max);
      return clean.min === undefined && clean.max === undefined ? undefined : clean;
    };
    const size = range(d.size_gb_per_episode);
    const seeders = range(d.seeders);
    if (size) out.size_gb_per_episode = size;
    if (seeders) out.seeders = seeders;
    return out;
  }

  function track(f: Filter): void {
    drafts[f.id] = draftOf(f);
    baselines[f.id] = snapshot(bodyOf(drafts[f.id]));
  }

  $: dirty = Object.fromEntries(Object.entries(drafts).map(([id, d]) => [id, snapshot(bodyOf(d)) !== baselines[id]]));

  async function load(): Promise<void> {
    try {
      const [f, l] = await Promise.all([getFilters(), getLists()]);
      filters = f;
      lists = l;
      for (const x of filters) track(x);
      drafts = drafts;
      failed = false;
    } catch {
      failed = true;
    } finally {
      loading = false;
    }
  }

  async function add(): Promise<void> {
    const name = newName.trim();
    if (!name) return;
    try {
      const created = await createFilter(name);
      filters = [...filters, created];
      track(created);
      drafts = drafts;
      newName = "";
      toast.success(m.filters_toast_created({ name: created.name }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.filters_toast_error());
    }
  }

  async function save(id: string): Promise<void> {
    busy = { ...busy, [id]: true };
    try {
      const saved = await saveFilter(bodyOf(drafts[id]));
      filters = filters.map((f) => (f.id === id ? saved : f));
      track(saved);
      drafts = drafts;
      toast.success(m.filters_toast_saved({ name: saved.name }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.filters_toast_error());
    } finally {
      busy = { ...busy, [id]: false };
    }
  }

  async function confirmDelete(): Promise<void> {
    const f = deleting;
    deleting = null;
    if (!f) return;
    try {
      await deleteFilter(f.id);
      filters = filters.filter((x) => x.id !== f.id);
      delete drafts[f.id];
      drafts = drafts;
      toast.success(m.filters_toast_deleted({ name: f.name }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.filters_toast_error());
    }
  }

  // The editor changes a draft through edit, not with bind: a binding to drafts[f.id][field.key]
  // inside the each blocks breaks when the script reassigns drafts (Svelte 5's legacy mode
  // re-reads the binding's each-block names where they don't exist).
  function edit(id: string, change: (d: Draft) => void): void {
    change(drafts[id]);
    drafts = drafts;
  }

  const inputValue = (e: Event): string => (e.currentTarget as HTMLInputElement).value;
  const checkedOf = (e: Event): boolean => (e.target as HTMLInputElement).checked;
  /** A number field as a range end: empty is open. */
  const rangeEnd = (raw: string): number | undefined => (raw.trim() === "" ? undefined : Number(raw));

  function toggleIn<T>(list: T[] | undefined, item: T, on: boolean): T[] {
    const l = list ?? [];
    return on ? (l.includes(item) ? l : [...l, item]) : l.filter((x) => x !== item);
  }

  const modeLabel = (mode: string): string =>
    ({
      smart_and_groups: m.filters_mode_smart_and_groups(),
      smart: m.filters_mode_smart(),
      not_stated_passes: m.filters_mode_passes(),
      not_stated_fails: m.filters_mode_fails(),
    })[mode] ?? mode;

  onMount(load);
</script>

<div class="flex flex-col gap-4">
  <div>
    <h1 class="text-screen-title text-heading">{$locale && m.filters_title()}</h1>
    <p class="mt-0.5 max-w-[70ch] text-caption text-subtle">{$locale && m.filters_intro()}</p>
  </div>

  {#if loading}
    <Loading />
  {:else if failed}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" role="alert">{$locale && m.filters_load_error()}</div>
  {:else}
    <form class="flex gap-2" on:submit|preventDefault={add}>
      <input type="text" bind:value={newName} placeholder={$locale && m.filters_new_placeholder()} aria-label={$locale && m.filters_new_placeholder()}
        class="min-w-0 flex-1 rounded-field border border-default bg-control px-3 py-2 text-copy text-heading" />
      <Button variant="solid" type="submit" disabled={!newName.trim()}>{$locale && m.filters_add()}</Button>
    </form>
    {#if lists.length === 0}
      <p class="text-caption text-subtle">{$locale && m.filters_no_lists()} <a href="#/lists" class="underline">{$locale && m.nav_lists()}</a></p>
    {/if}
    {#if filters.length === 0}
      <div class="rounded-card border border-default bg-card p-4 text-copy text-body">{$locale && m.filters_empty()}</div>
    {/if}

    {#each filters as f (f.id)}
            {#if drafts[f.id]}
        <section class="flex flex-col gap-3 rounded-card border border-default bg-card p-4" data-testid="filter-card" aria-label={f.name}>
          <div class="flex flex-wrap items-center gap-3">
            <input type="text" value={drafts[f.id].name} on:input={(e) => edit(f.id, (d) => (d.name = inputValue(e)))} aria-label={$locale && m.filters_name_label()}
              class="min-w-0 flex-1 rounded-field border border-default bg-control px-2 py-1 text-card-title text-heading" />
            <Toggle id="filter-enabled-{f.id}" checked={drafts[f.id].enabled} on:change={(e) => edit(f.id, (d) => (d.enabled = checkedOf(e)))} label={($locale && m.filters_enabled()) || ""} inline={true} />
            <label class="flex items-center gap-2 text-sm text-body">
              {$locale && m.filters_priority()}
              <input type="number" step="1" value={drafts[f.id].priority} on:input={(e) => edit(f.id, (d) => (d.priority = Number(inputValue(e)) || 0))} class="w-20 rounded-field border border-default bg-control px-2 py-1 text-copy text-body" />
            </label>
            {#if dirty[f.id]}<span class="rounded-full bg-control px-1.5 text-[11px] text-subtle">{$locale && m.queues_unsaved()}</span>{/if}
            <Button variant="solid" disabled={busy[f.id] || !dirty[f.id]} on:click={() => save(f.id)}>{$locale && m.filters_save()}</Button>
            <Button variant="ghost" on:click={() => { deleting = f; deleteOpen = true; }}>{$locale && m.filters_delete()}</Button>
          </div>

          <div class="space-y-1">
            <p class="text-sm font-semibold text-heading">{$locale && m.filters_lists()}</p>
            {#if lists.length === 0}
              <p class="text-caption text-subtle">{$locale && m.filters_no_lists_short()}</p>
            {/if}
            <div class="flex flex-wrap gap-3">
              {#each lists as l (l.id)}
                <Checkbox checked={drafts[f.id].lists?.includes(l.id)} label={l.name} on:change={(e) => edit(f.id, (d) => (d.lists = toggleIn(d.lists, l.id, checkedOf(e))))} />
              {/each}
            </div>
            {#if (drafts[f.id].lists?.length ?? 0) === 0}
              <p class="text-caption text-warn">{$locale && m.filters_on_no_list()}</p>
            {/if}
          </div>

          <div class="flex flex-wrap items-center gap-4">
            <span class="text-sm font-semibold text-heading">{$locale && m.filters_kinds()}</span>
            {#each [["episode", m.filters_kind_episode], ["pack", m.filters_kind_pack], ["movie", m.filters_kind_movie]] as [kind, label] (kind)}
              <Checkbox checked={drafts[f.id].kinds?.includes(kind as "episode")} label={($locale && (label as () => string)()) || ""}
                on:change={(e) => edit(f.id, (d) => (d.kinds = toggleIn(d.kinds, kind as "episode", checkedOf(e))))} />
            {/each}
            <span class="text-caption text-subtle">{$locale && m.filters_kinds_hint()}</span>
          </div>

          <label class="flex flex-wrap items-center gap-2 text-sm text-body">
            <span class="font-semibold text-heading">{$locale && m.filters_when_not_stated()}</span>
            <select value={drafts[f.id].when_not_stated} on:change={(e) => edit(f.id, (d) => (d.when_not_stated = inputValue(e) as Draft["when_not_stated"]))} class="rounded-field border border-default bg-control px-2 py-1.5 text-sm text-body">
              <option value="">{$locale && m.filters_mode_default()}</option>
              {#each NOT_STATED_MODES as mode (mode)}<option value={mode}>{$locale && modeLabel(mode)}</option>{/each}
            </select>
          </label>

          {#each GROUPS as g (g.title)}
            <details class="rounded-card border border-default bg-sunken p-3">
              <summary class="cursor-pointer text-sm font-semibold text-heading">{$locale && g.title()}</summary>
              <div class="mt-2 grid grid-cols-1 gap-3 md:grid-cols-2">
                {#each g.fields as field (field.key)}
                                    {#if drafts[f.id][field.key]}
                    <div class="space-y-1.5">
                      <p class="text-sm font-semibold text-body">{$locale && field.label()}</p>
                      {#if field.hint}<p class="text-caption text-subtle">{$locale && field.hint()}</p>{/if}
                      <ChipsInput values={drafts[f.id][field.key].match ?? []} on:change={(e) => edit(f.id, (d) => (d[field.key].match = e.detail))} label={($locale && m.filters_match()) || ""} id="f-{f.id}-{field.key}-match" />
                      <ChipsInput values={drafts[f.id][field.key].except ?? []} on:change={(e) => edit(f.id, (d) => (d[field.key].except = e.detail))} label={($locale && m.filters_except()) || ""} id="f-{f.id}-{field.key}-except" />
                      {#if field.logic}
                        <label class="flex items-center gap-2 text-caption text-subtle">
                          {$locale && m.filters_logic()}
                          <select value={drafts[f.id][field.key].logic} on:change={(e) => edit(f.id, (d) => (d[field.key].logic = inputValue(e) as "any" | "all"))} class="rounded-field border border-default bg-control px-2 py-1 text-caption text-body">
                            <option value="any">{$locale && m.filters_logic_any()}</option>
                            <option value="all">{$locale && m.filters_logic_all()}</option>
                          </select>
                        </label>
                      {/if}
                    </div>
                  {/if}
                {/each}
                {#if g.title === GROUPS[2].title && drafts[f.id].releases}
                  <div class="space-y-1.5">
                    <p class="text-sm font-semibold text-body">{$locale && m.filters_field_releases()}</p>
                    <p class="text-caption text-subtle">{$locale && m.filters_hint_releases()}</p>
                    <ChipsInput values={drafts[f.id].releases.match} on:change={(e) => edit(f.id, (d) => (d.releases.match = e.detail))} label={($locale && m.filters_match()) || ""} id="f-{f.id}-releases-match" />
                    <ChipsInput values={drafts[f.id].releases.except} on:change={(e) => edit(f.id, (d) => (d.releases.except = e.detail))} label={($locale && m.filters_except()) || ""} id="f-{f.id}-releases-except" />
                    <Checkbox checked={drafts[f.id].releases.regex} on:change={(e) => edit(f.id, (d) => (d.releases.regex = checkedOf(e)))} label={($locale && m.filters_regex()) || ""} />
                  </div>
                {/if}
              </div>
            </details>
          {/each}

          <details class="rounded-card border border-default bg-sunken p-3">
            <summary class="cursor-pointer text-sm font-semibold text-heading">{$locale && m.filters_group_limits()}</summary>
            <p class="mt-1 text-caption text-subtle">{$locale && m.filters_limits_hint()}</p>
            {#each [{ key: "size_gb_per_episode", label: m.filters_field_size, unit: "GiB" }, { key: "seeders", label: m.filters_field_seeders, unit: "" }] as r (r.key)}
                            {#if drafts[f.id][r.key as "seeders"]}
                <div class="mt-2 flex flex-wrap items-center gap-2 text-sm text-body">
                  <span class="min-w-[10rem]">{$locale && r.label()}</span>
                  <input type="number" min="0" step="any" value={drafts[f.id][r.key as "seeders"].min ?? ""} on:input={(e) => edit(f.id, (d) => (d[r.key as "seeders"].min = rangeEnd(inputValue(e))))} aria-label={$locale && `${r.label()} ${m.filters_min()}`} placeholder={$locale && m.filters_min()}
                    class="w-28 rounded-field border border-default bg-control px-2 py-1 text-copy text-body" />
                  <input type="number" min="0" step="any" value={drafts[f.id][r.key as "seeders"].max ?? ""} on:input={(e) => edit(f.id, (d) => (d[r.key as "seeders"].max = rangeEnd(inputValue(e))))} aria-label={$locale && `${r.label()} ${m.filters_max()}`} placeholder={$locale && m.filters_max()}
                    class="w-28 rounded-field border border-default bg-control px-2 py-1 text-copy text-body" />
                  {#if r.unit}<span class="text-xs text-subtle">{r.unit}</span>{/if}
                </div>
              {/if}
            {/each}
          </details>
        </section>
      {/if}
    {/each}
  {/if}
</div>

<ConfirmDialog
  bind:open={deleteOpen}
  title={($locale && deleting && m.filters_delete_title({ name: deleting.name })) || ""}
  message={($locale && m.filters_delete_msg()) || ""}
  confirmLabel={($locale && m.filters_delete()) || ""}
  cancelLabel={($locale && m.common_cancel()) || ""}
  on:confirm={confirmDelete}
/>
