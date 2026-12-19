<script lang="ts">
  // A book title's releases on Nyaa's Literature (GET /books/{id}/candidates), biggest first, each
  // with what its name says. Opening one reads its files, which say its kind (manga or light novel)
  // and which files a download takes; the user can untick any before downloading (decisions/165,
  // decisions/231).
  import { onMount } from "svelte";
  import { push } from "svelte-spa-router";
  import { Search } from "@lucide/svelte";
  import {
    downloadBook,
    getBook,
    getBookCandidateFiles,
    getBookCandidates,
    type BookCandidate,
    type BookCandidateFiles,
    type BookTitle,
  } from "../lib/api/client.js";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import Loading from "../components/Loading.svelte";
  import Button from "../components/ui/Button.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { toast } from "../lib/stores/toast.js";
  import { bookKindLabel, bookName, rangesText, sizeText } from "../lib/domain/books.js";

  export let params: { id?: string } = {};
  $: mediaId = parseInt(params.id || "0");

  let book: BookTitle | null = null;
  let candidates: BookCandidate[] | null = null;
  let loadFailed = false;
  let query = "";
  let searching = false;

  // The release whose files are open, its files, and the names the user unticked.
  let openId: number | null = null;
  let files: BookCandidateFiles | null = null;
  let filesLoading = false;
  let filesFailed = false;
  let unticked = new Set<string>();
  let downloading = false;

  async function load() {
    searching = true;
    loadFailed = false;
    try {
      if (!book) book = await getBook(mediaId);
      candidates = await getBookCandidates(mediaId, query);
    } catch {
      loadFailed = true;
    } finally {
      searching = false;
    }
  }

  onMount(load);

  async function toggle(c: BookCandidate) {
    if (openId === c.nyaa_id) {
      openId = null;
      files = null;
      return;
    }
    openId = c.nyaa_id;
    files = null;
    filesFailed = false;
    filesLoading = true;
    try {
      files = await getBookCandidateFiles(mediaId, c.nyaa_id);
      unticked = new Set(files.files.filter((f) => !f.ticked).map((f) => f.name));
    } catch {
      filesFailed = true;
    } finally {
      filesLoading = false;
    }
  }

  function tick(name: string, on: boolean) {
    const next = new Set(unticked);
    if (on) next.delete(name);
    else next.add(name);
    unticked = next;
  }

  async function download(c: BookCandidate) {
    if (!files) return;
    downloading = true;
    try {
      await downloadBook(mediaId, {
        nyaa_id: c.nyaa_id,
        magnet: c.magnet,
        name: c.name,
        size_bytes: c.size,
        skip_files: [...unticked],
      });
      toast.success(m.books_download_started());
      push(`/books/${mediaId}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_download_failed());
    } finally {
      downloading = false;
    }
  }

  $: openCand = candidates?.find((c) => c.nyaa_id === openId) ?? null;
  $: taken = files ? files.files.filter((f) => !unticked.has(f.name)) : [];
  $: takenSize = taken.reduce((n, f) => n + f.size_bytes, 0);
  $: wrongKind = !!(files && book && files.kind !== book.kind && (files.kind === "manga" || files.kind === "light_novel"));
</script>

<div class="flex min-w-0 flex-col gap-4.5">
  <PageHeader>
    <svelte:fragment slot="title">
      <a href="#/books/{mediaId}" class="w-fit text-copy text-body hover:text-heading">
        {(book && bookName(book)) || ($locale && m.books_back())}
      </a>
      <h1 class="mt-1 text-screen-title text-heading">{$locale && m.books_releases_title()}</h1>
    </svelte:fragment>
    <!-- The open release's Download lives in the pinned header (decisions/235): a pack's file list
         runs to a hundred files, and the action stays in reach above it. -->
    {#if openCand && files && !filesLoading}
      <Button variant="solid" disabled={downloading || taken.length === 0} on:click={() => openCand && download(openCand)}>
        {$locale && m.books_download_files({ count: taken.length, size: sizeText(takenSize) })}
      </Button>
    {/if}
  </PageHeader>

  <form class="flex items-center gap-2" on:submit|preventDefault={load}>
    <label class="flex flex-1 items-center gap-2 rounded-field border border-default bg-control px-2.5 py-2 focus-within:border-accent">
      <Search size={15} strokeWidth={2} class="shrink-0 text-subtle" aria-hidden="true" />
      <input
        type="search"
        bind:value={query}
        placeholder={$locale && m.books_releases_query()}
        aria-label={$locale && m.books_releases_query()}
        class="w-full bg-transparent text-copy text-heading outline-hidden placeholder:font-normal placeholder:text-subtle"
      />
    </label>
    <Button type="submit" disabled={searching}>{$locale && m.add_btn_search()}</Button>
  </form>

  {#if loadFailed}
    <div class="flex flex-col items-start gap-2">
      <p role="alert" class="text-copy text-danger">{$locale && m.books_releases_failed()}</p>
      <Button on:click={load}>{$locale && m.books_retry()}</Button>
    </div>
  {:else if searching || !candidates}
    <Loading message={$locale && m.books_releases_loading()} />
  {:else if candidates.length === 0}
    <p class="text-copy text-subtle">{$locale && m.books_releases_none()}</p>
  {:else}
    <ul class="flex flex-col gap-2" data-testid="book-releases">
      {#each candidates as c (c.nyaa_id)}
        <li class="rounded-card border border-default bg-card p-3">
          <button type="button" class="flex w-full flex-col gap-1 text-left" aria-expanded={openId === c.nyaa_id} on:click={() => toggle(c)}>
            <span class="text-copy text-heading [overflow-wrap:anywhere]">{c.name}</span>
            <span class="flex flex-wrap items-center gap-1.5 text-caption text-subtle">
              {#if c.release.volumes?.length}<Chip>{$locale && m.books_download_volumes({ volumes: rangesText(c.release.volumes) })}</Chip>{/if}
              {#if c.release.chapters?.length}<Chip>{$locale && m.books_chapters({ chapters: rangesText(c.release.chapters) })}</Chip>{/if}
              {#if c.release.edition}<Chip>{c.release.edition}</Chip>{/if}
              {#if c.release.source === "digital"}<Chip variant="ok">{$locale && m.books_digital()}</Chip>{/if}
              {#if c.release.fan_tl}<Chip variant="warn">{$locale && m.books_fan_tl()}</Chip>{/if}
              <span>{sizeText(c.size)}</span>
              <span>· {$locale && m.books_seeders({ count: c.seeders })}</span>
            </span>
          </button>

          {#if openId === c.nyaa_id}
            <div class="mt-3 border-t border-default pt-3" data-testid="book-release-files">
              {#if filesLoading}
                <Loading message={$locale && m.books_files_loading()} />
              {:else if filesFailed || !files}
                <p role="alert" class="text-copy text-danger">{$locale && m.books_files_failed()}</p>
              {:else}
                <p class="text-caption text-subtle">
                  {$locale && m.books_release_kind({ kind: bookKindLabel(files.kind) })}
                </p>
                {#if wrongKind}
                  <p role="alert" class="mt-1 text-caption text-warn">{$locale && m.books_wrong_kind()}</p>
                {/if}
                <ul class="mt-2 flex flex-col gap-1">
                  {#each files.files as f (f.name)}
                    <li>
                      <label class="flex items-start gap-2 text-caption text-body">
                        <input type="checkbox" checked={!unticked.has(f.name)} on:change={(e) => tick(f.name, e.currentTarget.checked)} class="mt-0.5" />
                        <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">{f.name}</span>
                        <span class="shrink-0 text-subtle">{f.format ?? f.kind} · {sizeText(f.size_bytes)}</span>
                      </label>
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>
