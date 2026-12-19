<script lang="ts">
  // Books: the followed manga and light novels (the books spec, section 10). Titles come from the
  // reading lists the last book check read and from Add book; each opens its own page.
  import { onMount } from "svelte";
  import { Search } from "@lucide/svelte";
  import { getBooks, type BooksStatus } from "../lib/api/client.js";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import Loading from "../components/Loading.svelte";
  import Button from "../components/ui/Button.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import Cover from "../components/ui/Cover.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { formatRelative } from "../lib/utils/relativeTime.js";
  import {
    BOOK_KIND_FILTERS,
    bookCover,
    bookKindLabel,
    bookName,
    bookSummary,
    filterBooks,
    type BookKindFilter,
  } from "../lib/domain/books.js";

  let status: BooksStatus | null = null;
  let loadFailed = false;
  let term = "";
  let kind: BookKindFilter = "all";

  async function load() {
    try {
      loadFailed = false;
      status = await getBooks();
    } catch {
      loadFailed = true;
    }
  }

  onMount(load);

  $: titles = status ? filterBooks(status.titles, term, kind) : [];
  $: kindLabels = $locale && {
    all: m.books_filter_all(),
    manga: m.books_kind_manga(),
    light_novel: m.books_kind_light_novel(),
  };
  $: subtitle =
    ($locale &&
      (status?.lists_read_at
        ? m.books_lists_read({ when: formatRelative(Date.parse(status.lists_read_at), Date.now(), $locale) })
        : m.books_subtitle())) ||
    "";
</script>

<div class="flex min-w-0 flex-col gap-4.5">
  <PageHeader title={($locale && m.books_title()) || ""} {subtitle}>
    <Button href="#/books/daily">{$locale && m.books_daily_title()}</Button>
    <Button href="#/books/past">{$locale && m.books_past_title()}</Button>
    <Button variant="solid" href="#/books/add">{$locale && m.nav_add_book()}</Button>
  </PageHeader>

  {#if status && !status.enabled}
    <div
      role="status"
      class="flex flex-wrap items-center gap-2 rounded-field border border-warn-tint/32 bg-warn-tint/12 px-3.5 py-2.5 text-copy text-warn"
      data-testid="books-off"
    >
      {$locale && m.books_off_notice()}
      <a href="#/config?group=books" class="underline">{$locale && m.books_open_settings()}</a>
    </div>
  {/if}
  {#if status?.check_error}
    <p role="alert" class="text-copy text-danger">{$locale && m.books_check_error({ error: status.check_error })}</p>
  {/if}
  {#if status?.media_error}
    <p class="text-caption text-subtle">{$locale && m.books_media_error()}</p>
  {/if}

  {#if loadFailed}
    <div class="flex flex-col items-start gap-2">
      <p role="alert" class="text-copy text-danger">{$locale && m.books_load_failed()}</p>
      <Button on:click={load}>{$locale && m.books_retry()}</Button>
    </div>
  {:else if !status}
    <Loading message={$locale && m.books_loading()} />
  {:else if status.titles.length === 0}
    <p class="text-copy text-subtle" data-testid="books-empty">{$locale && m.books_empty()}</p>
  {:else}
    <div class="flex flex-wrap items-center gap-2">
      <label class="flex min-w-[220px] flex-1 items-center gap-2 rounded-field border border-default bg-control px-2.5 py-2 focus-within:border-accent">
        <Search size={15} strokeWidth={2} class="shrink-0 text-subtle" aria-hidden="true" />
        <input
          type="search"
          bind:value={term}
          placeholder={$locale && m.books_search_placeholder()}
          aria-label={$locale && m.books_search_placeholder()}
          class="w-full bg-transparent text-copy text-heading outline-hidden placeholder:font-normal placeholder:text-subtle"
        />
      </label>
      <div role="group" aria-label={($locale && m.books_filter_kind()) || ""} class="inline-flex rounded-full border border-default bg-card p-0.5">
        {#each BOOK_KIND_FILTERS as k (k)}
          <button
            type="button"
            aria-pressed={kind === k}
            on:click={() => (kind = k)}
            class="rounded-full px-3 py-1 text-caption font-semibold {kind === k ? 'bg-accent-tint/16 text-nav-active' : 'text-subtle hover:text-heading'}"
          >
            {kindLabels ? kindLabels[k] : ""}
          </button>
        {/each}
      </div>
    </div>

    {#if titles.length === 0}
      <p class="text-copy text-subtle">{$locale && m.books_no_match()}</p>
    {:else}
      <ul class="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3" data-testid="books-list">
        {#each titles as t (t.media_id)}
          <li class="flex gap-3 rounded-card border border-default bg-card p-3">
            <div class="h-[92px] w-[64px] shrink-0 overflow-hidden">
              <Cover src={bookCover(t)} alt={bookName(t)} radiusClass="rounded-field" />
            </div>
            <div class="flex min-w-0 flex-1 flex-col gap-1.5">
              <a href="#/books/{t.media_id}" class="text-copy text-heading hover:underline [overflow-wrap:anywhere]">{bookName(t)}</a>
              <div class="flex flex-wrap gap-1.5">
                <Chip>{$locale && bookKindLabel(t.kind)}</Chip>
                {#if !t.auto_downloads}
                  <Chip variant="warn">{$locale && m.books_auto_off()}</Chip>
                {/if}
                {#if t.queued}
                  <Chip variant="accent">{$locale && m.books_queued()}</Chip>
                {/if}
                {#if t.by_hand}
                  <Chip>{$locale && m.books_by_hand()}</Chip>
                {/if}
              </div>
              {#if $locale && bookSummary(t)}
                <p class="text-caption text-subtle">{bookSummary(t)}</p>
              {/if}
              {#if t.lists && t.lists.length > 0}
                <p class="truncate text-caption text-subtle">{t.lists.map((l) => `${l.account} · ${l.status}`).join(", ")}</p>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>
