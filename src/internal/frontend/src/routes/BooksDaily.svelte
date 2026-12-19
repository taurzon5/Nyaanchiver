<script lang="ts">
  // The daily scan (decisions/291): what the last scan made of the sweep's English Literature
  // uploads, each with its verdict and why. Read-only: its settings are in Configuration → Books.
  import { onMount } from "svelte";
  import { getBookDaily, type BookScanView, type BookScanRelease } from "../lib/api/client.js";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import Loading from "../components/Loading.svelte";
  import Button from "../components/ui/Button.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { formatRelative } from "../lib/utils/relativeTime.js";
  import { bookKindLabel, sizeText } from "../lib/domain/books.js";

  let view: BookScanView | null = null;
  let loadFailed = false;

  async function load() {
    try {
      loadFailed = false;
      view = await getBookDaily();
    } catch {
      loadFailed = true;
    }
  }

  onMount(load);

  const verdictVariant = (r: BookScanRelease) => (r.verdict === "taken" ? "ok" : r.verdict === "failed" ? "danger" : "neutral");
  $: verdictLabel = (r: BookScanRelease) =>
    ($locale &&
      (r.verdict === "taken" ? m.books_daily_taken() : r.verdict === "failed" ? m.books_daily_failed() : m.books_daily_skipped())) ||
    "";
  $: releases = view?.last?.releases ?? [];
  $: taken = releases.filter((r) => r.verdict === "taken").length;
  $: subtitle =
    ($locale &&
      (view?.last
        ? m.books_daily_last({
            when: formatRelative(Date.parse(view.last.at), Date.now(), $locale),
            count: releases.length,
            taken,
          })
        : m.books_daily_subtitle())) ||
    "";
</script>

<div class="flex min-w-0 flex-col gap-4.5">
  <PageHeader title={($locale && m.books_daily_title()) || ""} {subtitle}>
    <Button href="#/books/past">{$locale && m.books_past_title()}</Button>
    <Button href="#/config?group=books">{$locale && m.books_daily_settings()}</Button>
  </PageHeader>

  {#if view && !view.enabled}
    <div
      role="status"
      class="flex flex-wrap items-center gap-2 rounded-field border border-warn-tint/32 bg-warn-tint/12 px-3.5 py-2.5 text-copy text-warn"
      data-testid="books-daily-off"
    >
      {$locale && m.books_daily_off()}
      <a href="#/config?group=books" class="underline">{$locale && m.books_open_settings()}</a>
    </div>
  {/if}
  {#if view?.waiting}
    <p role="status" class="text-copy text-warn" data-testid="books-daily-waiting">{$locale && m.books_daily_waiting()}</p>
  {/if}

  {#if loadFailed}
    <div class="flex flex-col items-start gap-2">
      <p role="alert" class="text-copy text-danger">{$locale && m.books_daily_load_failed()}</p>
      <Button on:click={load}>{$locale && m.books_retry()}</Button>
    </div>
  {:else if !view}
    <Loading message={$locale && m.books_loading()} />
  {:else if !view.last}
    <p class="text-copy text-subtle" data-testid="books-daily-none">{$locale && m.books_daily_none()}</p>
  {:else if releases.length === 0}
    <p class="text-copy text-subtle" data-testid="books-daily-empty">{$locale && m.books_daily_empty()}</p>
  {:else}
    <ul class="flex flex-col gap-2" data-testid="books-daily-list">
      {#each releases as r (r.nyaa_id + r.name)}
        <li class="flex flex-col gap-1.5 rounded-card border border-default bg-card p-3">
          <div class="flex flex-wrap items-center gap-1.5">
            <Chip variant={verdictVariant(r)}>{verdictLabel(r)}</Chip>
            {#if r.kind === "manga" || r.kind === "light_novel"}
              <Chip>{$locale && bookKindLabel(r.kind)}</Chip>
            {/if}
            <span class="text-caption text-subtle">{sizeText(r.size_bytes)}</span>
          </div>
          <a
            href={`https://nyaa.si/view/${r.nyaa_id}`}
            target="_blank"
            rel="noopener noreferrer"
            class="text-copy text-heading hover:underline [overflow-wrap:anywhere]">{r.name}</a
          >
          {#if r.title}
            <p class="text-caption text-subtle [overflow-wrap:anywhere]">
              {#if r.media_id && r.verdict === "taken"}
                <a href="#/books/{r.media_id}" class="text-accent hover:underline">{r.title}</a>
              {:else if r.media_id}
                {$locale && m.books_daily_anilist({ title: r.title })}
              {:else}
                {$locale && m.books_daily_unmatched({ title: r.title })}
              {/if}
            </p>
          {/if}
          {#if r.reason}
            <p class="text-caption text-subtle [overflow-wrap:anywhere]">{r.reason}</p>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>
