<script lang="ts">
  // The lists made in the app (decisions/199): what a filter applies to. A list holds the anime of
  // its sources (an account's status list, an AniList custom list, the anime added by hand), plus
  // anime picked one by one, minus its exceptions. Every change saves the whole list at once.
  import { onMount } from "svelte";
  import {
    createList,
    deleteList,
    getAnimes,
    getConfig,
    getLists,
    saveList,
    LIST_STATUSES,
    type AnimeInfo,
    type AnimeList,
    type Config,
    type ListSource,
  } from "../lib/api/client.js";
  import Button from "../components/ui/Button.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import Loading from "../components/Loading.svelte";
  import { toast } from "../lib/stores/toast.js";
  import { locale } from "../lib/stores/locale.js";
  import * as m from "../lib/i18n/messages.js";
  import PageHeader from "../components/shell/PageHeader.svelte";

  let lists: AnimeList[] = [];
  let config: Config | null = null;
  let animes: AnimeInfo[] = [];
  let loading = true;
  let failed = false;
  let newName = "";
  let deleting: AnimeList | null = null;
  let deleteOpen = false;
  let renaming: string | null = null;
  let renameValue = "";
  let busy: Record<string, boolean> = {};

  // The "add a source" form of each list.
  type Draft = { kind: "status" | "custom" | "hand"; account: string; status: string; custom: string };
  let drafts: Record<string, Draft> = {};
  let pick: Record<string, { anime: string; except: string }> = {};

  /** The accounts a source can name, as "anilist:<user>" / "mal:<user>". */
  function accountsOf(c: Config | null): string[] {
    return [...(c?.anilist_usernames ?? []).map((u) => `anilist:${u}`), ...(c?.mal_usernames ?? []).map((u) => `mal:${u}`)];
  }
  $: accounts = accountsOf(config);
  $: names = new Map(animes.map((a) => [a.anime_id, a.name]));
  $: customNames = [...new Set((config?.download_custom_lists ?? []).map((c) => c.custom_list))];

  async function load(): Promise<void> {
    try {
      const [l, c, a] = await Promise.all([getLists(), getConfig(), getAnimes().catch(() => [] as AnimeInfo[])]);
      lists = l;
      config = c;
      animes = a ?? [];
      for (const list of lists) ensureForms(list.id);
      failed = false;
    } catch {
      failed = true;
    } finally {
      loading = false;
    }
  }

  function ensureForms(id: string): void {
    if (!drafts[id]) drafts[id] = { kind: "status", account: accountsOf(config)[0] ?? "", status: "CURRENT", custom: "" };
    if (!pick[id]) pick[id] = { anime: "", except: "" };
  }

  function animeName(id: number): string {
    return names.get(id) ?? ($locale && m.lists_anime_unknown({ id })) ?? String(id);
  }

  function sourceLabel(s: ListSource): string {
    if (s.added_by_hand) return m.lists_source_hand();
    if (s.custom_list) return m.lists_source_custom({ account: s.account ?? "", list: s.custom_list });
    return m.lists_source_status({ account: s.account ?? "", status: statusLabel(s.status ?? "") });
  }

  function statusLabel(status: string): string {
    return (
      {
        CURRENT: m.lists_status_current(),
        PLANNING: m.lists_status_planning(),
        COMPLETED: m.lists_status_completed(),
        DROPPED: m.lists_status_dropped(),
        PAUSED: m.lists_status_paused(),
        REPEATING: m.lists_status_repeating(),
      }[status] ?? status
    );
  }

  /** A source naming a status the checks don't read holds nothing: say so beside it. */
  function unread(s: ListSource): boolean {
    return !!s.status && !(config?.download_statuses ?? []).includes(s.status);
  }

  async function save(next: AnimeList): Promise<void> {
    busy = { ...busy, [next.id]: true };
    try {
      const saved = await saveList(next);
      lists = lists.map((l) => (l.id === saved.id ? saved : l));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.lists_toast_error());
    } finally {
      busy = { ...busy, [next.id]: false };
    }
  }

  async function add(): Promise<void> {
    const name = newName.trim();
    if (!name) return;
    try {
      const created = await createList(name);
      lists = [...lists, created];
      ensureForms(created.id);
      drafts = drafts;
      pick = pick;
      newName = "";
      toast.success(m.lists_toast_created({ name: created.name }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.lists_toast_error());
    }
  }

  async function saveRename(l: AnimeList): Promise<void> {
    const name = renameValue.trim();
    renaming = null;
    if (!name || name === l.name) return;
    await save({ ...l, name });
  }

  async function confirmDelete(): Promise<void> {
    const l = deleting;
    deleting = null;
    if (!l) return;
    try {
      await deleteList(l.id);
      lists = lists.filter((x) => x.id !== l.id);
      toast.success(m.lists_toast_deleted({ name: l.name }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.lists_toast_error());
    }
  }

  async function addSource(l: AnimeList): Promise<void> {
    const d = drafts[l.id];
    let src: ListSource;
    if (d.kind === "hand") src = { added_by_hand: true };
    else if (d.kind === "custom") src = { account: d.account, custom_list: d.custom.trim() };
    else src = { account: d.account, status: d.status };
    if (d.kind !== "hand" && !d.account) return;
    if (d.kind === "custom" && !src.custom_list) return;
    if ((l.sources ?? []).some((s) => JSON.stringify(s) === JSON.stringify(src))) return;
    await save({ ...l, sources: [...(l.sources ?? []), src] });
  }

  async function removeSource(l: AnimeList, i: number): Promise<void> {
    await save({ ...l, sources: (l.sources ?? []).filter((_, idx) => idx !== i) });
  }

  /** A typed name, or a media id, as the media id to pick. */
  function resolveAnime(text: string): number | null {
    const t = text.trim();
    if (!t) return null;
    if (/^\d+$/.test(t)) return Number(t);
    const hit = animes.find((a) => a.name.toLowerCase() === t.toLowerCase());
    return hit ? hit.anime_id : null;
  }

  async function addId(l: AnimeList, field: "anime" | "except"): Promise<void> {
    const id = resolveAnime(pick[l.id][field]);
    if (id === null) {
      toast.error(m.lists_pick_unknown());
      return;
    }
    const current = l[field] ?? [];
    pick[l.id][field] = "";
    pick = pick;
    if (current.includes(id)) return;
    await save({ ...l, [field]: [...current, id] });
  }

  async function removeId(l: AnimeList, field: "anime" | "except", id: number): Promise<void> {
    await save({ ...l, [field]: (l[field] ?? []).filter((x) => x !== id) });
  }

  onMount(load);
</script>

<div class="flex flex-col gap-4">
  <PageHeader title={($locale && m.lists_title()) || ""} subtitle={($locale && m.lists_intro()) || ""} />

  <datalist id="lists-anime-names">
    {#each animes as a (a.anime_id)}<option value={a.name}></option>{/each}
  </datalist>
  <datalist id="lists-custom-names">
    <!-- No key: a name may repeat (two accounts' lists of the same name), and a keyed each throws on a
         duplicate key. -->
    {#each customNames as n}<option value={n}></option>{/each}
  </datalist>

  {#if loading}
    <Loading />
  {:else if failed}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" role="alert">{$locale && m.lists_load_error()}</div>
  {:else}
    <form class="flex gap-2" on:submit|preventDefault={add}>
      <input
        type="text"
        bind:value={newName}
        placeholder={$locale && m.lists_new_placeholder()}
        aria-label={$locale && m.lists_new_placeholder()}
        class="min-w-0 flex-1 rounded-field border border-default bg-control px-3 py-2 text-copy text-heading"
      />
      <Button variant="solid" type="submit" disabled={!newName.trim()}>{$locale && m.lists_add()}</Button>
    </form>

    {#if lists.length === 0}
      <div class="rounded-card border border-default bg-card p-4 text-copy text-body">{$locale && m.lists_empty()}</div>
    {/if}

    {#each lists as l (l.id)}
      {@const d = drafts[l.id]}
      {@const p = pick[l.id]}
      <section class="flex flex-col gap-3 rounded-card border border-default bg-card p-4" data-testid="list-card" aria-label={l.name}>
        <div class="flex flex-wrap items-center gap-2">
          {#if renaming === l.id}
            <input
              type="text"
              bind:value={renameValue}
              aria-label={$locale && m.lists_rename_label({ name: l.name })}
              class="min-w-0 flex-1 rounded-field border border-default bg-control px-2 py-1 text-copy text-heading"
              on:keydown={(e) => { if (e.key === "Enter") { e.preventDefault(); saveRename(l); } if (e.key === "Escape") renaming = null; }}
            />
            <Button variant="ghost" on:click={() => saveRename(l)}>{$locale && m.lists_rename_save()}</Button>
          {:else}
            <h2 class="min-w-0 flex-1 truncate text-card-title text-heading">{l.name}</h2>
            <span class="text-caption text-subtle">{$locale && m.lists_holds({ count: l.members.length })}</span>
            <Button variant="ghost" on:click={() => { renaming = l.id; renameValue = l.name; }}>{$locale && m.lists_rename()}</Button>
          {/if}
          <Button variant="ghost" on:click={() => { deleting = l; deleteOpen = true; }}>{$locale && m.lists_delete()}</Button>
        </div>

        <div class="space-y-1.5">
          <p class="text-sm font-semibold text-heading">{$locale && m.lists_sources()}</p>
          {#if (l.sources ?? []).length === 0}
            <p class="text-caption text-subtle">{$locale && m.lists_no_sources()}</p>
          {/if}
          <ul class="flex flex-col gap-1">
            {#each l.sources ?? [] as s, i (i)}
              <li class="flex flex-wrap items-center gap-2 rounded-md bg-control px-3 py-1.5 text-sm text-body">
                <span class="min-w-0 flex-1">{$locale && sourceLabel(s)}</span>
                {#if unread(s)}
                  <span class="text-caption text-warn">{$locale && m.lists_source_unread()}</span>
                {/if}
                <button type="button" class="text-xs font-medium text-subtle hover:text-danger" disabled={busy[l.id]} on:click={() => removeSource(l, i)}
                  aria-label={$locale && m.lists_source_remove({ source: sourceLabel(s) })}>✕</button>
              </li>
            {/each}
          </ul>
          {#if d}
            <div class="flex flex-wrap items-end gap-2">
              <select bind:value={d.kind} aria-label={$locale && m.lists_source_kind()} class="rounded-field border border-default bg-control px-2 py-1.5 text-sm text-body">
                <option value="status">{$locale && m.lists_kind_status()}</option>
                <option value="custom">{$locale && m.lists_kind_custom()}</option>
                <option value="hand">{$locale && m.lists_kind_hand()}</option>
              </select>
              {#if d.kind !== "hand"}
                <select bind:value={d.account} aria-label={$locale && m.lists_account()} class="rounded-field border border-default bg-control px-2 py-1.5 text-sm text-body">
                  {#each accounts.filter((a) => d.kind === "status" || a.startsWith("anilist:")) as a (a)}<option value={a}>{a}</option>{/each}
                </select>
              {/if}
              {#if d.kind === "status"}
                <select bind:value={d.status} aria-label={$locale && m.lists_status()} class="rounded-field border border-default bg-control px-2 py-1.5 text-sm text-body">
                  {#each LIST_STATUSES as st (st)}<option value={st}>{$locale && statusLabel(st)}</option>{/each}
                </select>
              {:else if d.kind === "custom"}
                <input type="text" list="lists-custom-names" bind:value={d.custom} placeholder={$locale && m.lists_custom_placeholder()}
                  aria-label={$locale && m.lists_custom_placeholder()} class="min-w-40 rounded-field border border-default bg-control px-2 py-1.5 text-sm text-body" />
              {/if}
              <Button variant="ghost" disabled={busy[l.id] || (d.kind !== "hand" && !d.account)} on:click={() => addSource(l)}>{$locale && m.lists_source_add()}</Button>
            </div>
            {#if accounts.length === 0 && d.kind !== "hand"}
              <p class="text-caption text-subtle">{$locale && m.lists_no_accounts()}</p>
            {/if}
          {/if}
        </div>

        {#each [{ field: "anime", title: m.lists_picked, hint: m.lists_picked_hint }, { field: "except", title: m.lists_except, hint: m.lists_except_hint }] as block (block.field)}
          {@const field = block.field as "anime" | "except"}
          <div class="space-y-1.5">
            <p class="text-sm font-semibold text-heading">{$locale && block.title()}</p>
            <p class="text-caption text-subtle">{$locale && block.hint()}</p>
            <div class="flex flex-wrap gap-1.5">
              {#each l[field] ?? [] as id (id)}
                <span class="inline-flex items-center gap-1 rounded-full bg-control px-2.5 py-0.5 text-sm text-body">
                  {animeName(id)}
                  <button type="button" class="text-subtle hover:text-danger" disabled={busy[l.id]} on:click={() => removeId(l, field, id)}
                    aria-label={$locale && m.lists_remove_anime({ name: animeName(id) })}>✕</button>
                </span>
              {/each}
            </div>
            {#if p}
              <form class="flex gap-2" on:submit|preventDefault={() => addId(l, field)}>
                <input type="text" list="lists-anime-names" bind:value={p[field]} placeholder={$locale && m.lists_pick_placeholder()}
                  aria-label={$locale && `${block.title()}: ${m.lists_pick_placeholder()}`}
                  class="min-w-0 flex-1 rounded-field border border-default bg-control px-2 py-1.5 text-sm text-body" />
                <Button variant="ghost" type="submit" disabled={busy[l.id] || !p[field].trim()}>{$locale && m.lists_pick_add()}</Button>
              </form>
            {/if}
          </div>
        {/each}

        <details class="group">
          <summary class="cursor-pointer text-sm font-semibold text-heading">{$locale && m.lists_holds_title({ count: l.members.length })}</summary>
          <p class="mt-1 text-caption text-subtle">{$locale && m.lists_holds_hint()}</p>
          <ul class="mt-1 flex flex-wrap gap-1.5">
            <!-- Keyed by position too: a list set from the CLI can hold an anime twice, and a keyed
                 each throws on a duplicate key. -->
            {#each l.members as id, i (i + ":" + id)}
              <li><a href="#/status/{id}" class="inline-block rounded-full bg-control px-2.5 py-0.5 text-sm text-body hover:underline">{animeName(id)}</a></li>
            {/each}
          </ul>
        </details>
      </section>
    {/each}
  {/if}
</div>

<ConfirmDialog
  bind:open={deleteOpen}
  title={($locale && deleting && m.lists_delete_title({ name: deleting.name })) || ""}
  message={($locale && m.lists_delete_msg()) || ""}
  confirmLabel={($locale && m.lists_delete()) || ""}
  cancelLabel={($locale && m.common_cancel()) || ""}
  on:confirm={confirmDelete}
/>
