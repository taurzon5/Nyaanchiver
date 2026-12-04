<script lang="ts">
  // "Send to an anime" for a gathered release (the in-app browser spec, step 4): pick the anime by
  // searching AniList, then the torrent picker opens with the release on top — the add picker for a
  // new anime, the replace picker for one the app already has — where its files are chosen and it
  // is downloaded. Sending is the picker's: nothing is added from here.
  import { createEventDispatcher, onDestroy } from "svelte";
  import { push } from "svelte-spa-router";
  import { searchAniList, type AniListSearchResult, type GatheredRelease } from "../lib/api/client.js";
  import { guessTitle, sendRoute, shorterSearches } from "../lib/domain/gathered.js";
  import { mediaFormatLabel } from "../lib/domain/mediaLabels.js";
  import Modal from "./ui/Modal.svelte";
  import ConfirmDialog from "./ConfirmDialog.svelte";
  import Button from "./ui/Button.svelte";
  import Chip from "./ui/Chip.svelte";
  import Cover from "./ui/Cover.svelte";
  import { locale } from "../lib/stores/locale.js";
  import * as m from "../lib/i18n/messages.js";

  export let release: GatheredRelease | null = null;

  const dispatch = createEventDispatcher<{ close: void }>();
  const titleId = "send-to-anime-title";

  let query = "";
  let results: AniListSearchResult[] = [];
  let searching = false;
  let searched = false;
  let abort: AbortController | undefined;
  let lastReleaseId = "";

  // A new release starts with its own name as the search, minus the group and the tags.
  $: if (release && release.id !== lastReleaseId) {
    lastReleaseId = release.id;
    query = guessTitle(release.name);
    results = [];
    searched = false;
    if (query) void search(true);
  }

  // The first, guessed search falls back to fewer words when the whole guess finds nothing.
  async function search(guessed = false): Promise<void> {
    const q = query.trim();
    if (!q) return;
    abort?.abort();
    const controller = new AbortController();
    abort = controller;
    searching = true;
    try {
      for (const attempt of guessed ? shorterSearches(q) : [q]) {
        results = await searchAniList(attempt, false, controller.signal);
        if (controller.signal.aborted) return;
        if (results.length > 0) {
          query = attempt;
          break;
        }
      }
      searched = true;
    } catch {
      if (!controller.signal.aborted) {
        results = [];
        searched = true;
      }
    } finally {
      if (!controller.signal.aborted) searching = false;
    }
  }

  // A blacklisted anime asks first, as Add anime does (decisions/155): yes takes it off the
  // blacklist with the add.
  let unblacklistFor: AniListSearchResult | null = null;
  let unblacklistOpen = false;

  async function choose(anime: AniListSearchResult, unblacklist = false): Promise<void> {
    if (!release) return;
    if (anime.blacklisted && !anime.block_reason && !unblacklist) {
      unblacklistFor = anime;
      unblacklistOpen = true;
      return;
    }
    const route = sendRoute(anime, release.id, unblacklist);
    dispatch("close");
    await push(route);
  }

  onDestroy(() => abort?.abort());
</script>

<Modal open={release !== null} labelledBy={titleId} on:close={() => dispatch("close")}>
  <h2 id={titleId} class="text-card-title text-heading">{$locale && m.send_title()}</h2>
  {#if release}
    <p class="mt-1 wrap-break-word font-mono text-caption text-subtle">{release.name}</p>
  {/if}
  <p class="mt-2 text-copy text-body">{$locale && m.send_intro()}</p>
  <form class="mt-3 flex gap-2" on:submit|preventDefault={() => search()}>
    <input
      type="search"
      bind:value={query}
      aria-label={$locale && m.send_search()}
      placeholder={$locale && m.send_search()}
      class="min-w-0 flex-1 rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
    />
    <Button variant="ghost" type="submit">{$locale && m.picker_search()}</Button>
  </form>
  <div class="mt-3 max-h-72 overflow-y-auto" data-testid="send-results">
    {#if searching}
      <p class="text-caption text-subtle">{$locale && m.send_searching()}</p>
    {:else if searched && results.length === 0}
      <p class="text-caption text-subtle">{$locale && m.send_no_results()}</p>
    {:else}
      <ul class="flex flex-col gap-1">
        {#each results as anime (anime.id)}
          <li>
            <button
              type="button"
              class="flex w-full items-center gap-3 rounded-field px-2 py-2 text-left hover:bg-control"
              on:click={() => choose(anime)}
            >
              <div class="h-[48px] w-[34px] shrink-0 overflow-hidden">
                <Cover src={anime.cover} alt={anime.title} />
              </div>
              <div class="min-w-0 flex-1">
                <p class="truncate text-copy text-heading">{anime.title}</p>
                <p class="text-caption text-subtle">
                  {mediaFormatLabel(anime.format)}{#if anime.year}&nbsp;· {anime.year}{/if}
                </p>
              </div>
              {#if anime.block_reason}
                <Chip variant="warn">{$locale && m.send_tracked_chip()}</Chip>
              {:else if anime.blacklisted}
                <Chip variant="warn">{$locale && m.add_blacklisted_chip()}</Chip>
              {/if}
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
  <div class="mt-4 flex justify-end">
    <Button variant="ghost" on:click={() => dispatch("close")}>{$locale && m.send_cancel()}</Button>
  </div>
</Modal>

<ConfirmDialog
  bind:open={unblacklistOpen}
  title={$locale && m.add_unblacklist_title({ name: unblacklistFor?.title ?? "" })}
  message={$locale && m.add_unblacklist_msg()}
  confirmLabel={$locale && m.add_unblacklist_confirm()}
  on:cancel={() => (unblacklistOpen = false)}
  on:confirm={() => { unblacklistOpen = false; if (unblacklistFor) choose(unblacklistFor, true); }}
/>
