<script lang="ts">
  // The releases held for review (decisions/172), on the To review page and on an anime's page:
  // a name one word off the anime's title is never downloaded on its own. Accept downloads it and
  // keeps its title as an alias of the anime; Reject offers two independent choices — remember
  // this release, remember its title — and with neither it only leaves the list.
  //
  // A large download (kind "large", decisions/196) matched outright and waits for an OK: Download
  // adds it, Skip remembers the release so the pass takes the next one for its episodes.
  import { createEventDispatcher } from "svelte";
  import { acceptReview, rejectReview, type HeldRelease } from "../lib/api/client.js";
  import Button from "./ui/Button.svelte";
  import Checkbox from "./ui/Checkbox.svelte";
  import Cover from "./ui/Cover.svelte";
  import ConfirmDialog from "./ConfirmDialog.svelte";
  import { toast } from "../lib/stores/toast.js";
  import { refreshHeldReviews } from "../lib/stores/heldReviews.js";
  import { locale } from "../lib/stores/locale.js";
  import { formatBytes, formatDate, type FormatLocale } from "../lib/domain/format.js";
  import * as m from "../lib/i18n/messages.js";

  export let items: HeldRelease[] = [];
  /** The To review page shows each release's anime; an anime's own page doesn't. */
  export let showAnime = false;

  const dispatch = createEventDispatcher<{ changed: void }>();

  let busy: Record<string, boolean> = {};
  let rejecting: HeldRelease | null = null;
  let rejectOpen = false;
  let rememberRelease = true;
  let rememberTitle = false;

  function episodesLabel(h: HeldRelease): string {
    if (!h.episodes?.length) return "";
    if (h.is_batch) return m.review_pack_for({ episodes: h.episodes.join(", ") });
    return m.review_episode({ episode: String(h.episodes[0]) });
  }

  async function accept(h: HeldRelease): Promise<void> {
    busy = { ...busy, [h.id]: true };
    try {
      const resp = await acceptReview(h.id);
      toast.success(resp.alias ? m.review_accepted_alias({ alias: resp.alias }) : m.review_accepted());
      refreshHeldReviews();
      dispatch("changed");
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.review_accept());
    } finally {
      busy = { ...busy, [h.id]: false };
    }
  }

  async function skip(h: HeldRelease): Promise<void> {
    busy = { ...busy, [h.id]: true };
    try {
      await rejectReview(h.id, { release: true, title: false });
      toast.success(m.review_skipped());
      refreshHeldReviews();
      dispatch("changed");
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.review_skip());
    } finally {
      busy = { ...busy, [h.id]: false };
    }
  }

  function askReject(h: HeldRelease): void {
    rejecting = h;
    rememberRelease = true;
    rememberTitle = false;
    rejectOpen = true;
  }

  async function reject(): Promise<void> {
    const h = rejecting;
    if (!h) return;
    busy = { ...busy, [h.id]: true };
    try {
      const resp = await rejectReview(h.id, { release: rememberRelease, title: rememberTitle });
      toast.success(m.review_rejected({ count: resp.removed }));
      refreshHeldReviews();
      dispatch("changed");
    } catch (error) {
      toast.error(error instanceof Error ? error.message : m.review_reject());
    } finally {
      busy = { ...busy, [h.id]: false };
      rejecting = null;
    }
  }
</script>

<ul class="flex flex-col gap-2" data-testid="review-list">
  {#each items as h (h.id)}
    <li class="flex flex-wrap items-center gap-3 rounded-card border border-default bg-card p-3" data-testid="review-item">
      {#if showAnime}
        <div class="h-[64px] w-[45px] shrink-0 overflow-hidden">
          <Cover src={h.cover} alt={h.anime_name} />
        </div>
      {/if}
      <div class="min-w-0 flex-1">
        {#if showAnime}
          <a href="#/status/{h.anime_id}" class="block truncate text-copy font-semibold text-heading hover:underline">
            {h.anime_name || ($locale && m.blacklist_unknown_name({ id: h.anime_id }))}
          </a>
        {/if}
        {#if h.detail_url}
          <a
            href={h.detail_url}
            target="_blank"
            rel="noopener noreferrer"
            class="block wrap-break-word text-copy text-body hover:underline"
          >{h.name}</a>
        {:else}
          <p class="wrap-break-word text-copy text-body">{h.name}</p>
        {/if}
        <p class="mt-0.5 text-caption text-subtle">
          {#if h.kind === "large"}
            <span class="font-semibold text-warn" data-testid="review-large">{$locale && m.review_large()}</span>
          {:else}
            {$locale && m.review_title_line({ title: h.title })}
          {/if}
          {#if episodesLabel(h)}· {$locale && episodesLabel(h)}{/if}
          {#if h.size}· {$locale && formatBytes(h.size, $locale as FormatLocale)}{/if}
          {#if h.seeders !== undefined}· {$locale && m.review_seeders({ count: h.seeders })}{/if}
          · {$locale && m.review_held_since({ when: formatDate(h.held_at, $locale as FormatLocale) })}
        </p>
      </div>
      <div class="flex shrink-0 gap-2">
        {#if h.kind === "large"}
          <Button variant="solid" disabled={busy[h.id]} on:click={() => accept(h)}>{$locale && m.review_download()}</Button>
          <Button variant="ghost" disabled={busy[h.id]} on:click={() => skip(h)}>{$locale && m.review_skip()}</Button>
        {:else}
          <Button variant="solid" disabled={busy[h.id]} on:click={() => accept(h)}>{$locale && m.review_accept()}</Button>
          <Button variant="ghost" disabled={busy[h.id]} on:click={() => askReject(h)}>{$locale && m.review_reject()}</Button>
        {/if}
      </div>
    </li>
  {/each}
</ul>

<ConfirmDialog
  bind:open={rejectOpen}
  title={($locale && m.review_reject_title()) || ""}
  message={($locale && rejecting && m.review_reject_msg({ name: rejecting.name })) || ""}
  confirmLabel={($locale && m.review_reject()) || ""}
  cancelLabel={($locale && m.common_cancel()) || ""}
  on:confirm={reject}
>
  <div class="flex flex-col gap-3">
    <Checkbox bind:checked={rememberRelease} label={($locale && m.review_remember_release()) || ""} />
    <Checkbox
      bind:checked={rememberTitle}
      label={($locale && rejecting && m.review_remember_title({ title: rejecting.title })) || ""}
    />
    <p class="text-caption text-subtle">{$locale && m.review_remember_hint()}</p>
  </div>
</ConfirmDialog>
