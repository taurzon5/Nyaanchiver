<script lang="ts">
  // To review (decisions/172): every release held because its name is one word off an anime's
  // title. Nothing here downloads until Accept; an anime's own page lists its share too.
  import { onMount } from "svelte";
  import { getReviews, type HeldRelease } from "../lib/api/client.js";
  import Loading from "../components/Loading.svelte";
  import ReviewList from "../components/ReviewList.svelte";
  import { locale } from "../lib/stores/locale.js";
  import * as m from "../lib/i18n/messages.js";

  let items: HeldRelease[] = [];
  let loading = true;
  let failed = false;

  async function load(): Promise<void> {
    try {
      // Silent: the page draws its own failure box (review_load_error).
      items = (await getReviews(undefined, { silent: true })).held;
      failed = false;
    } catch {
      failed = true;
    } finally {
      loading = false;
    }
  }

  onMount(load);
</script>

<div class="flex flex-col gap-4">
  <div>
    <h1 class="text-screen-title text-heading">{$locale && m.review_page_title()}</h1>
    <p class="mt-0.5 max-w-[70ch] text-caption text-subtle">{$locale && m.review_intro()}</p>
  </div>

  {#if loading}
    <Loading />
  {:else if failed}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" role="alert">{$locale && m.review_load_error()}</div>
  {:else if items.length === 0}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body">{$locale && m.review_empty()}</div>
  {:else}
    <ReviewList {items} showAnime on:changed={load} />
  {/if}
</div>
