<script lang="ts">
  // Add book: search AniList's and Kitsu's manga, one-shots and light novels and follow one by hand
  // (POST /books, decisions/229), or follow any series by the name typed (decisions/296). A followed
  // title is checked like a reading-list one, whatever the lists say, until it is removed by hand.
  import { push } from "svelte-spa-router";
  import { ArrowRight, Search } from "@lucide/svelte";
  import { followBook, followBookByName, searchBooks, type BookKind, type BookSearchResult, type BookTitle } from "../lib/api/client.js";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import Loading from "../components/Loading.svelte";
  import Button from "../components/ui/Button.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import Cover from "../components/ui/Cover.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { toast } from "../lib/stores/toast.js";
  import { bookKindLabel, mediaName } from "../lib/domain/books.js";

  const MIN_TERM = 3;

  let term = "";
  let results: BookSearchResult[] = [];
  let searching = false;
  let searched = false;
  let searchFailed = false;
  // What was searched, for following it by name: the box may have been typed in since.
  let searchedTerm = "";
  let following: number | string | null = null;
  let controller: AbortController | null = null;

  async function runSearch() {
    const q = term.trim();
    if (q.length < MIN_TERM) return;
    controller?.abort();
    controller = new AbortController();
    searching = true;
    searchFailed = false;
    searchedTerm = q;
    try {
      results = await searchBooks(q, controller.signal);
      searched = true;
    } catch (err) {
      if ((err as Error)?.name === "AbortError") return;
      searchFailed = true;
    } finally {
      searching = false;
    }
  }

  const follow = (r: BookSearchResult) => followWith(r.id, () => followBook(r.id));
  const followByName = (kind: BookKind) => followWith(kind, () => followBookByName(searchedTerm, kind));

  async function followWith(which: number | string, request: () => Promise<BookTitle>) {
    following = which;
    try {
      const t = await request();
      toast.success(m.books_followed({ title: t.name }));
      push(`/books/${t.media_id}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_follow_failed());
    } finally {
      following = null;
    }
  }

  function meta(r: BookSearchResult): string {
    const parts = [bookKindLabel(r.kind)];
    if (r.startDate?.year) parts.push(String(r.startDate.year));
    if (r.status) parts.push(r.status.toLowerCase().replace(/_/g, " "));
    if (r.volumes) parts.push(m.books_volumes_total({ count: r.volumes }));
    if (r.source === "kitsu") parts.push("Kitsu");
    return parts.join(" · ");
  }
</script>

<div class="flex min-w-0 flex-col gap-4.5">
  <PageHeader title={($locale && m.nav_add_book()) || ""} subtitle={($locale && m.books_add_subtitle()) || ""} />

  <form class="flex items-center gap-2" on:submit|preventDefault={runSearch}>
    <label class="flex flex-1 items-center gap-2 rounded-field border border-default bg-control px-2.5 py-2 focus-within:border-accent">
      <Search size={15} strokeWidth={2} class="shrink-0 text-subtle" aria-hidden="true" />
      <input
        type="search"
        bind:value={term}
        placeholder={$locale && m.books_add_placeholder()}
        aria-label={$locale && m.books_add_placeholder()}
        class="w-full bg-transparent text-copy text-heading outline-hidden placeholder:font-normal placeholder:text-subtle"
      />
    </label>
    <Button type="submit" disabled={term.trim().length < MIN_TERM || searching}>{$locale && m.add_btn_search()}</Button>
  </form>

  {#if searching}
    <Loading message={$locale && m.add_searching()} />
  {:else if searchFailed}
    <p role="alert" class="text-copy text-danger">{$locale && m.add_search_error()}</p>
  {:else if !searched}
    <p class="text-copy text-subtle">{$locale && m.books_add_hint()}</p>
  {:else if results.length === 0}
    <p class="text-copy text-subtle">{$locale && m.add_no_results()}</p>
  {:else}
    <ul class="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3" data-testid="add-book-results">
      {#each results as r (r.id)}
        <li class="flex gap-3 rounded-card border border-default bg-card p-3">
          <div class="h-[92px] w-[64px] shrink-0 overflow-hidden">
            <Cover src={r.coverImage?.large || r.coverImage?.medium} alt={mediaName(r)} radiusClass="rounded-field" />
          </div>
          <div class="flex min-w-0 flex-1 flex-col gap-1.5">
            <p class="text-copy text-heading [overflow-wrap:anywhere]">{mediaName(r)}</p>
            {#if r.title?.romaji && r.title.romaji !== mediaName(r)}
              <p class="text-caption text-subtle [overflow-wrap:anywhere]">{r.title.romaji}</p>
            {/if}
            <p class="font-mono text-caption text-subtle">{$locale && meta(r)}</p>
            <div class="mt-auto flex flex-wrap items-center gap-2">
              {#if r.followed}
                <Chip variant="ok">{$locale && m.books_following()}</Chip>
                <Button variant="ghost" href="#/books/{r.followed_id || r.id}">
                  {$locale && m.books_open()}
                  <ArrowRight size={13} strokeWidth={2} aria-hidden="true" />
                </Button>
              {:else}
                <Button variant="solid" disabled={following !== null} on:click={() => follow(r)}>
                  {following === r.id ? $locale && m.books_following_now() : $locale && m.books_follow()}
                </Button>
              {/if}
            </div>
          </div>
        </li>
      {/each}
    </ul>
  {/if}

  {#if !searching && searchedTerm}
    <section class="rounded-card border border-default bg-card p-4" data-testid="add-book-by-name">
      <h2 class="text-card-title text-heading [overflow-wrap:anywhere]">{$locale && m.books_add_by_name({ title: searchedTerm })}</h2>
      <p class="mt-1 text-caption text-subtle">{$locale && m.books_add_by_name_hint()}</p>
      <div class="mt-3 flex flex-wrap gap-2">
        <Button disabled={following !== null} on:click={() => followByName("manga")}>{$locale && m.books_add_by_name_manga()}</Button>
        <Button disabled={following !== null} on:click={() => followByName("light_novel")}>{$locale && m.books_add_by_name_novel()}</Button>
      </div>
    </section>
  {/if}
</div>
