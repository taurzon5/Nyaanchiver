<script lang="ts">
  // The gathered list (the in-app browser spec, step 4): the releases and pages the browser's
  // gathering add-on read, searchable, kept browser_gathered_days days. A release is sent to an
  // anime through the torrent picker (SendToAnimeDialog). Updates live as pages arrive.
  import { onDestroy, onMount } from "svelte";
  import {
    clearGathered,
    getConfig,
    getGathered,
    getGatheredPage,
    removeGatheredRelease,
    updateGatheredRelease,
    type Gathered,
    type GatheredPage,
    type GatheredRelease,
  } from "../lib/api/client.js";
  import { ensureWsConnected, onWsMessage } from "../lib/websocket/shared.js";
  import GatheredReleaseRow from "../components/GatheredReleaseRow.svelte";
  import SendToAnimeDialog from "../components/SendToAnimeDialog.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import Button from "../components/ui/Button.svelte";
  import Loading from "../components/Loading.svelte";
  import { toast } from "../lib/stores/toast.js";
  import { locale } from "../lib/stores/locale.js";
  import { formatDate, type FormatLocale } from "../lib/domain/format.js";
  import * as m from "../lib/i18n/messages.js";

  let data: Gathered | null = null;
  let loading = true;
  let failed = false;
  let query = "";
  let tab: "releases" | "pages" = "releases";
  let days: number | null = null;
  let sending: GatheredRelease | null = null;
  let clearOpen = false;
  let openPages: Record<string, GatheredPage | "loading"> = {};
  let abort: AbortController | undefined;
  let refreshTimer: ReturnType<typeof setTimeout> | undefined;

  $: fmtLocale = ($locale ?? "en") as FormatLocale;

  async function load(): Promise<void> {
    abort?.abort();
    const controller = new AbortController();
    abort = controller;
    try {
      data = await getGathered(query, 0, controller.signal);
      failed = false;
    } catch {
      if (controller.signal.aborted) return;
      failed = true;
    } finally {
      if (!controller.signal.aborted) loading = false;
    }
  }

  function onSearch(): void {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(load, 250);
  }

  function replace(r: GatheredRelease): void {
    if (!data) return;
    data = { ...data, releases: data.releases.map((x) => (x.id === r.id ? r : x)) };
  }

  async function star(r: GatheredRelease): Promise<void> {
    try {
      replace(await updateGatheredRelease(r.id, { starred: !r.starred }));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    }
  }

  async function remove(r: GatheredRelease): Promise<void> {
    try {
      await removeGatheredRelease(r.id);
      if (data) data = { ...data, releases: data.releases.filter((x) => x.id !== r.id), total_releases: data.total_releases - 1 };
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    }
  }

  async function clearAll(): Promise<void> {
    clearOpen = false;
    try {
      await clearGathered();
      toast.success(m.gathered_cleared());
      openPages = {};
      await load();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    }
  }

  async function togglePage(url: string): Promise<void> {
    if (openPages[url]) {
      const { [url]: _, ...rest } = openPages;
      openPages = rest;
      return;
    }
    openPages = { ...openPages, [url]: "loading" };
    try {
      openPages = { ...openPages, [url]: await getGatheredPage(url) };
    } catch {
      const { [url]: _, ...rest } = openPages;
      openPages = rest;
    }
  }

  onMount(() => {
    void load();
    // The list follows the pushes: a connection that has been failing retries now (decisions/258).
    ensureWsConnected();
    getConfig()
      .then((c) => (days = c.browser_gathered_days ?? 30))
      .catch(() => {});
  });

  // A page arriving while this screen is open: read the list again, once things settle.
  const unsubscribe = onWsMessage("browser_gathered", () => {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(load, 1000);
  });

  onDestroy(() => {
    unsubscribe();
    abort?.abort();
    clearTimeout(refreshTimer);
  });
</script>

<div class="flex flex-col gap-4">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <h1 class="text-screen-title text-heading">{$locale && m.gathered_title()}</h1>
      <p class="mt-0.5 max-w-[70ch] text-caption text-subtle">
        {#if days === 0}
          {$locale && m.gathered_intro_forever()}
        {:else}
          {$locale && m.gathered_intro({ count: days ?? 30 })}
        {/if}
      </p>
    </div>
    <Button variant="warn" disabled={!data || (data.total_releases === 0 && data.total_pages === 0)} on:click={() => (clearOpen = true)}>
      {$locale && m.gathered_clear()}
    </Button>
  </div>

  <input
    type="search"
    bind:value={query}
    on:input={onSearch}
    aria-label={$locale && m.gathered_search()}
    placeholder={$locale && m.gathered_search()}
    class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
  />

  {#if loading}
    <Loading />
  {:else if failed || !data}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" role="alert">{$locale && m.gathered_load_error()}</div>
  {:else}
    <div class="flex gap-2" role="tablist">
      <button
        type="button"
        role="tab"
        aria-selected={tab === "releases"}
        class="rounded-field px-3 py-1.5 text-copy {tab === 'releases' ? 'bg-accent-tint/16 text-heading ring-1 ring-inset ring-accent' : 'text-subtle hover:bg-control'}"
        on:click={() => (tab = "releases")}
      >
        {$locale && m.gathered_tab_releases({ count: data.total_releases })}
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={tab === "pages"}
        class="rounded-field px-3 py-1.5 text-copy {tab === 'pages' ? 'bg-accent-tint/16 text-heading ring-1 ring-inset ring-accent' : 'text-subtle hover:bg-control'}"
        on:click={() => (tab = "pages")}
      >
        {$locale && m.gathered_tab_pages({ count: data.total_pages })}
      </button>
    </div>

    {#if data.total_releases === 0 && data.total_pages === 0}
      <div class="rounded-card border border-default bg-card p-4 text-copy text-body">
        {$locale && (query.trim() ? m.gathered_no_match() : m.gathered_empty())}
      </div>
    {:else if tab === "releases"}
      <ul class="flex flex-col gap-2" data-testid="gathered-releases">
        {#each data.releases as r (r.id)}
          <GatheredReleaseRow release={r} on:send={(e) => (sending = e.detail)} on:star={(e) => star(e.detail)} on:remove={(e) => remove(e.detail)} />
        {/each}
      </ul>
    {:else}
      <ul class="flex flex-col gap-2" data-testid="gathered-pages">
        {#each data.pages as p (p.url)}
          {@const open = openPages[p.url]}
          <li class="rounded-field border border-default bg-card px-3 py-2.5">
            <div class="flex min-w-0 items-start gap-2">
              <div class="min-w-0 flex-1">
                <a href={p.url} target="_blank" rel="noopener noreferrer" class="block truncate text-copy text-heading hover:underline">{p.title || p.url}</a>
                <p class="truncate font-mono text-caption text-subtle">
                  {$locale && m.gathered_seen({ when: formatDate(p.seen, fmtLocale) })}
                  · {$locale && m.gathered_page_links({ count: p.links })}
                  · {$locale && m.gathered_page_releases({ count: p.releases })}
                </p>
              </div>
              <Button variant="ghost" on:click={() => togglePage(p.url)}>
                {$locale && (open ? m.gathered_page_hide_links() : m.gathered_page_show_links())}
              </Button>
            </div>
            {#if open === "loading"}
              <Loading />
            {:else if open}
              <ul class="mt-2 max-h-80 overflow-y-auto border-t border-divider pt-2">
                {#each open.links as l, i (i)}
                  <li class="truncate text-caption">
                    <a href={l.href} target="_blank" rel="noopener noreferrer" class="text-accent hover:underline" title={l.href}>{l.text || l.href}</a>
                  </li>
                {/each}
              </ul>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

<SendToAnimeDialog release={sending} on:close={() => (sending = null)} />

<ConfirmDialog
  bind:open={clearOpen}
  title={$locale && m.gathered_clear_title()}
  message={$locale && m.gathered_clear_msg()}
  confirmLabel={$locale && m.gathered_clear()}
  on:confirm={clearAll}
  on:cancel={() => (clearOpen = false)}
/>
