<script lang="ts">
  // A followed book title (the books spec, section 10): what it has and what is missing, its own
  // settings, the reading lists it is on, and its downloads. Its releases are on their own page.
  import { onMount } from "svelte";
  import { push } from "svelte-spa-router";
  import {
    getBook,
    getBookNow,
    getConfig,
    setBookSettings,
    unfollowBook,
    type BookTitle,
    type DownloadRoot,
  } from "../lib/api/client.js";
  import PageHeader from "../components/shell/PageHeader.svelte";
  import Loading from "../components/Loading.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import Button from "../components/ui/Button.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import Cover from "../components/ui/Cover.svelte";
  import ProgressBar from "../components/ui/ProgressBar.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { toast } from "../lib/stores/toast.js";
  import { formatRelative } from "../lib/utils/relativeTime.js";
  import { bookCover, bookKindLabel, bookName, rangesText, sizeText, volumeCount } from "../lib/domain/books.js";

  export let params: { id?: string } = {};
  $: mediaId = parseInt(params.id || "0");

  let book: BookTitle | null = null;
  let roots: DownloadRoot[] = [];
  let loadFailed = false;
  let busy = false;
  let removeOpen = false;

  async function load() {
    try {
      loadFailed = false;
      const [b, config] = await Promise.all([getBook(mediaId), getConfig().catch(() => null)]);
      book = b;
      // Only the books folders that take this title's kind (decisions/295): no book_kinds takes both.
      roots = (config?.download_roots ?? []).filter(
        (r) => r.kind === "books" && (!r.book_kinds?.length || r.book_kinds.includes(b.kind)),
      );
    } catch {
      loadFailed = true;
    }
  }

  onMount(load);

  function when(iso: string | undefined): string {
    return iso ? formatRelative(Date.parse(iso), Date.now(), $locale) : "";
  }

  async function getNow() {
    busy = true;
    try {
      const res = await getBookNow(mediaId);
      if (res.error) toast.error(res.error);
      else if (res.added.length > 0) toast.success(m.books_get_now_added({ count: res.added.length }));
      else toast.info(m.books_get_now_nothing());
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_get_now_failed());
    } finally {
      busy = false;
    }
  }

  async function saveAuto(value: "on" | "off" | "default") {
    try {
      book = await setBookSettings(mediaId, { auto_download: value });
      toast.success(m.books_settings_saved());
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_settings_failed());
    }
  }

  async function saveRoot(value: string) {
    try {
      book = await setBookSettings(mediaId, { root: value });
      toast.success(m.books_settings_saved());
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_settings_failed());
    }
  }

  async function remove() {
    try {
      await unfollowBook(mediaId);
      toast.success(m.books_unfollowed());
      push("/books");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_unfollow_failed());
    }
  }

  // How a download came: picked by hand, the fixed rule's automatic volumes, the daily or the past scan.
  const originLabel = (origin: string) =>
    origin === "hand"
      ? m.books_origin_hand()
      : origin === "scan"
        ? m.books_origin_scan()
        : origin === "past-scan"
          ? m.books_origin_past_scan()
          : m.books_origin_auto();

  $: autoValue = book?.auto_download === undefined ? "default" : book.auto_download ? "on" : "off";
  $: owned = book?.owned_volumes ?? [];
  $: meta =
    ($locale &&
      book &&
      [
        bookKindLabel(book.kind),
        book.media?.status ? book.media.status.toLowerCase().replace(/_/g, " ") : "",
        book.media?.volumes ? m.books_volumes_total({ count: book.media.volumes }) : "",
      ]
        .filter(Boolean)
        .join(" · ")) ||
    "";
</script>

<ConfirmDialog
  bind:open={removeOpen}
  title={($locale && m.books_unfollow_title()) || ""}
  message={($locale && m.books_unfollow_message()) || ""}
  confirmLabel={($locale && m.books_unfollow()) || ""}
  cancelLabel={($locale && m.common_cancel()) || ""}
  on:confirm={remove}
/>

<div class="flex min-w-0 flex-col gap-4.5">
  {#if loadFailed}
    <div class="flex flex-col items-start gap-2">
      <a href="#/books" class="text-copy text-body hover:text-heading">{$locale && m.books_back()}</a>
      <p role="alert" class="text-copy text-danger">{$locale && m.books_title_load_failed()}</p>
      <Button on:click={load}>{$locale && m.books_retry()}</Button>
    </div>
  {:else if !book}
    <Loading message={$locale && m.books_loading()} />
  {:else}
    <PageHeader>
      <svelte:fragment slot="title">
        <a href="#/books" class="w-fit text-copy text-body hover:text-heading">{$locale && m.books_back()}</a>
        <div class="mt-2 flex items-start gap-3">
          <div class="h-[92px] w-[64px] shrink-0 overflow-hidden">
            <Cover src={bookCover(book)} alt={bookName(book)} radiusClass="rounded-field" />
          </div>
          <div class="min-w-0">
            <h1 class="text-screen-title text-heading [overflow-wrap:anywhere]">{bookName(book)}</h1>
            <p class="mt-0.5 font-mono text-caption text-subtle">{meta}</p>
          </div>
        </div>
      </svelte:fragment>
      <Button variant="solid" href="#/books/{mediaId}/releases">{$locale && m.books_find_releases()}</Button>
      <Button disabled={busy} on:click={getNow}>{$locale && m.books_get_now()}</Button>
      {#if book.by_hand}
        <Button variant="warn" on:click={() => (removeOpen = true)}>{$locale && m.books_unfollow()}</Button>
      {/if}
    </PageHeader>

    <section class="rounded-card border border-default bg-card p-4" data-testid="book-volumes">
      <h2 class="text-card-title text-heading">{$locale && m.books_volumes()}</h2>
      <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-copy">
        <dt class="text-subtle">{$locale && m.books_owned()}</dt>
        <dd class="text-body [overflow-wrap:anywhere]">
          {owned.length > 0 ? `${rangesText(owned)} (${volumeCount(owned)})` : $locale && m.books_none()}
        </dd>
        <dt class="text-subtle">{$locale && m.books_missing()}</dt>
        <dd class="text-body [overflow-wrap:anywhere]">
          {#if book.missing === undefined}
            {$locale && m.books_not_searched()}
          {:else if book.missing.length === 0}
            {$locale && m.books_nothing_missing()}
          {:else}
            {book.missing.join(", ")}
          {/if}
        </dd>
        {#if book.last_search_at}
          <dt class="text-subtle">{$locale && m.books_last_search()}</dt>
          <dd class="text-body">{when(book.last_search_at)}</dd>
        {/if}
        {#if book.queued && book.next_search_at}
          <dt class="text-subtle">{$locale && m.books_next_search()}</dt>
          <dd class="text-body">{when(book.next_search_at)}</dd>
        {/if}
      </dl>
      {#if book.search_error}
        <p role="alert" class="mt-2 text-caption text-danger">{book.search_error}</p>
      {/if}
    </section>

    <section class="rounded-card border border-default bg-card p-4" data-testid="book-settings">
      <h2 class="text-card-title text-heading">{$locale && m.books_settings()}</h2>
      <div class="mt-3 flex flex-wrap gap-4">
        <label class="flex flex-col gap-1 text-caption text-subtle">
          {$locale && m.books_auto_download()}
          <select
            value={autoValue}
            on:change={(e) => saveAuto(e.currentTarget.value as "on" | "off" | "default")}
            class="rounded-field border border-default bg-control px-3 py-1.5 text-copy text-body"
          >
            <option value="default">{$locale && m.books_auto_default()}</option>
            <option value="on">{$locale && m.books_auto_on()}</option>
            <option value="off">{$locale && m.books_auto_off_option()}</option>
          </select>
        </label>
        <label class="flex flex-col gap-1 text-caption text-subtle">
          {$locale && m.books_folder()}
          <select
            value={book.root ?? ""}
            on:change={(e) => saveRoot(e.currentTarget.value)}
            class="rounded-field border border-default bg-control px-3 py-1.5 text-copy text-body"
          >
            <option value="">{$locale && m.books_folder_fill_order()}</option>
            {#each roots as r (r.name)}
              <option value={r.name}>{r.name} ({r.path})</option>
            {/each}
          </select>
        </label>
      </div>
      {#if roots.length === 0}
        <p class="mt-2 text-caption text-warn">{$locale && m.books_no_folder()}</p>
      {/if}
    </section>

    {#if book.lists && book.lists.length > 0}
      <section class="rounded-card border border-default bg-card p-4">
        <h2 class="text-card-title text-heading">{$locale && m.books_reading_lists()}</h2>
        <ul class="mt-2 flex flex-col gap-1 text-copy text-body">
          {#each book.lists as l (l.account)}
            <li>
              {l.account} · {l.status}
              {#if l.progress_volumes || l.progress}
                · {$locale && m.books_progress({ volumes: l.progress_volumes, chapters: l.progress })}
              {/if}
            </li>
          {/each}
        </ul>
      </section>
    {/if}

    <section class="rounded-card border border-default bg-card p-4" data-testid="book-downloads">
      <h2 class="text-card-title text-heading">{$locale && m.books_downloads()}</h2>
      {#if !book.downloads || book.downloads.length === 0}
        <p class="mt-2 text-copy text-subtle">{$locale && m.books_no_downloads()}</p>
      {:else}
        <ul class="mt-2 flex flex-col gap-3">
          {#each book.downloads as d (d.hash)}
            <li class="flex flex-col gap-1">
              <p class="text-copy text-heading [overflow-wrap:anywhere]">{d.release}</p>
              <div class="flex flex-wrap items-center gap-1.5">
                <Chip variant={d.state === "gone" ? "danger" : d.state === "downloading" ? "accent" : "ok"}>{d.state}</Chip>
                {#if d.volumes && d.volumes.length > 0}
                  <span class="text-caption text-subtle">{$locale && m.books_download_volumes({ volumes: rangesText(d.volumes) })}</span>
                {/if}
                <span class="text-caption text-subtle">{sizeText(d.size_bytes)}</span>
                <span class="text-caption text-subtle">· {$locale && originLabel(d.origin)}</span>
              </div>
              {#if d.state === "downloading"}
                <ProgressBar value={d.progress} thickness={4} />
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/if}
</div>
