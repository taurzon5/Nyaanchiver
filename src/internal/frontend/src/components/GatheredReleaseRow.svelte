<script lang="ts">
  // One gathered release, in the Browser page's panel and on the Gathered page: its name, what the
  // page said about it, and Send / Star / Remove. The parent owns the list and the dialog.
  import { createEventDispatcher } from "svelte";
  import { Star, Trash2, ExternalLink } from "@lucide/svelte";
  import type { GatheredRelease } from "../lib/api/client.js";
  import { canSend, pageHost } from "../lib/domain/gathered.js";
  import { formatBytes, type FormatLocale } from "../lib/domain/format.js";
  import Button from "./ui/Button.svelte";
  import Chip from "./ui/Chip.svelte";
  import { locale } from "../lib/stores/locale.js";
  import * as m from "../lib/i18n/messages.js";

  export let release: GatheredRelease;
  /** The panel's narrow form: no page line, no remove. */
  export let compact = false;

  const dispatch = createEventDispatcher<{ send: GatheredRelease; star: GatheredRelease; remove: GatheredRelease }>();

  $: fmtLocale = ($locale ?? "en") as FormatLocale;
  $: sendable = canSend(release);
  $: size = release.size_bytes ? formatBytes(release.size_bytes, fmtLocale) : release.size || "";
  $: openHref = release.view_url || release.page_url;
</script>

<li class="flex min-w-0 flex-col gap-1.5 rounded-field border border-default bg-card px-3 py-2.5" data-testid="gathered-release">
  <div class="flex min-w-0 items-start gap-2">
    <p class="min-w-0 flex-1 wrap-break-word text-copy text-heading" title={release.name}>{release.name}</p>
    {#if release.clicked_at}
      <Chip variant="accent">{$locale && m.gathered_clicked_chip()}</Chip>
    {/if}
    {#if release.sent_to?.length}
      <Chip variant="ok">{$locale && m.gathered_sent_chip()}</Chip>
    {/if}
  </div>
  <p class="truncate font-mono text-caption text-subtle">
    {#if size}{size}{/if}{#if release.seeders != null && release.nyaa_id}{size ? " · " : ""}{$locale && m.picker_seeders({ count: release.seeders })}{/if}{#if !compact && release.category} · {release.category}{/if}
  </p>
  {#if !compact}
    <p class="truncate text-caption text-subtle" title={release.page_url}>
      {$locale && m.gathered_from_page({ page: release.page_title || pageHost(release.page_url) })}
    </p>
  {/if}
  <div class="flex flex-wrap items-center gap-1.5">
    <Button
      variant="solid"
      disabled={!sendable}
      ariaLabel={sendable ? undefined : $locale && m.gathered_send_no_magnet()}
      on:click={() => dispatch("send", release)}
    >
      {$locale && m.gathered_send()}
    </Button>
    <button
      type="button"
      class="rounded-field p-1.5 hover:bg-control {release.starred ? 'text-accent' : 'text-subtle'}"
      aria-label={$locale && (release.starred ? m.gathered_unstar() : m.gathered_star())}
      aria-pressed={release.starred}
      title={$locale && (release.starred ? m.gathered_unstar() : m.gathered_star())}
      on:click={() => dispatch("star", release)}
    >
      <Star size={16} fill={release.starred ? "currentColor" : "none"} />
    </button>
    {#if openHref}
      <a
        href={openHref}
        target="_blank"
        rel="noopener noreferrer"
        class="rounded-field p-1.5 text-subtle hover:bg-control"
        aria-label={$locale && m.gathered_open()}
        title={$locale && m.gathered_open()}
      >
        <ExternalLink size={16} />
      </a>
    {/if}
    {#if !compact}
      <button
        type="button"
        class="rounded-field p-1.5 text-subtle hover:bg-control"
        aria-label={$locale && m.gathered_remove()}
        title={$locale && m.gathered_remove()}
        on:click={() => dispatch("remove", release)}
      >
        <Trash2 size={16} />
      </button>
    {/if}
    {#if !sendable}
      <span class="text-caption text-subtle">{$locale && m.gathered_send_no_magnet()}</span>
    {/if}
  </div>
</li>
