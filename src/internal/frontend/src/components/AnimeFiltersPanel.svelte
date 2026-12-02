<script lang="ts">
  // The anime page's lists and filters (decisions/199, decisions/200): which lists made in the app
  // hold the anime now and which filters apply to it, best first. Shown only when a list holds it.
  import { getAnimeFilters, getLists, type AnimeFilters, type AnimeList } from "../lib/api/client.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";

  export let animeId: number;

  let info: AnimeFilters | null = null;
  let lists: AnimeList[] = [];

  async function load(id: number) {
    try {
      const [i, l] = await Promise.all([getAnimeFilters(id, { silent: true }), getLists()]);
      info = i;
      lists = l;
    } catch {
      info = null;
    }
  }
  $: load(animeId);

  $: listNames = (info?.lists ?? []).map((id) => lists.find((l) => l.id === id)?.name ?? id);
</script>

{#if info && info.lists.length > 0}
  <div class="space-y-1 rounded-card border border-default bg-card p-4.5" data-testid="anime-filters">
    <p class="text-label text-subtle">{$locale && m.detail_filters_label()}</p>
    <p class="text-copy text-body">{$locale && m.detail_filters_lists({ lists: listNames.join(", ") })}</p>
    {#if info.filters.length > 0}
      <p class="text-copy text-body">
        {$locale && m.detail_filters_filters({ filters: info.filters.map((f) => `${f.name} (${f.priority})`).join(", ") })}
      </p>
    {:else}
      <p class="text-caption text-subtle">{$locale && m.detail_filters_none()}</p>
    {/if}
    <p class="text-caption text-subtle"><a href="#/filters" class="underline">{$locale && m.nav_filters()}</a> · <a href="#/lists" class="underline">{$locale && m.nav_lists()}</a></p>
  </div>
{/if}
