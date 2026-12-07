<script lang="ts">
  // The anime page's creditless openings and endings (decisions/211): the anime's own setting over
  // its queue's and the global one, what was taken, the search queue's next look, and "Get OP/ED",
  // which searches now whatever the setting says.
  import { getAnimeOPED, getOPEDNow, updateAnimeOPED, type OPEDStatus } from "../lib/api/client.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import { toast } from "../lib/stores/toast.js";
  import Button from "./ui/Button.svelte";

  export let animeId: number;

  let status: OPEDStatus | null = null;
  let saving = false;
  let searching = false;

  async function load(id: number) {
    try {
      status = await getAnimeOPED(id);
    } catch {
      status = null;
    }
  }
  $: load(animeId);

  // The select's value: the anime's own setting, or "default" when it follows its queue.
  $: chosen = !status ? "default" : status.source !== "anime" ? "default" : status.enabled ? "on" : "off";
  // What following the queue gives: its setting, else the global one.
  $: followState = status?.inherited ?? false;
  // Nothing to take: the torrent is there, or a pack holds them.
  $: nothingToTake = !!status && ((status.record !== null && status.in_library) || status.in_pack);

  async function choose(e: Event) {
    const select = e.target as HTMLSelectElement;
    const value = select.value as "on" | "off" | "default";
    saving = true;
    try {
      await updateAnimeOPED(animeId, value);
      toast.success(m.detail_op_ed_saved());
      await load(animeId);
    } catch (err) {
      // `chosen` didn't change, so Svelte won't write it back: the select would keep showing the
      // value that failed to save.
      select.value = chosen;
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      saving = false;
    }
  }

  async function getNow() {
    searching = true;
    try {
      const result = await getOPEDNow(animeId);
      if (result.found) {
        toast.success(m.detail_op_ed_found({ count: result.files?.length ?? 0, release: result.release ?? "" }));
      } else {
        toast.info(m.detail_op_ed_none({ checked: result.checked }));
      }
      await load(animeId);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      searching = false;
    }
  }

  function formatDate(iso: string): string {
    return new Date(iso).toLocaleString();
  }
</script>

{#if status}
  <div class="space-y-2 rounded-card border border-default bg-card p-4.5" data-testid="anime-op-ed">
    <div class="flex items-center justify-between gap-3">
      <h3 class="text-label text-subtle">{$locale && m.detail_op_ed_title()}</h3>
      <!-- One line at 320px: "Get OP/ED" would otherwise break at the slash. -->
      <div class="shrink-0 whitespace-nowrap">
        <Button variant="ghost" disabled={searching || nothingToTake} on:click={getNow}>
          {searching ? $locale && m.detail_op_ed_searching() : $locale && m.detail_btn_get_op_ed()}
        </Button>
      </div>
    </div>
    {#if status.record}
      <p class="text-copy text-body" data-testid="anime-op-ed-record">
        {#if status.in_library}
          {$locale && m.detail_op_ed_taken({ release: status.record.release, count: status.record.files.length })}
        {:else}
          {$locale && m.detail_op_ed_gone({ release: status.record.release })}
        {/if}
      </p>
    {:else if status.in_pack}
      <p class="text-copy text-body">{$locale && m.detail_op_ed_in_pack()}</p>
    {/if}
    {#if status.queued}
      <p class="text-caption text-subtle">
        {#if status.next_search_at}
          {$locale && m.detail_op_ed_queued({ date: formatDate(status.next_search_at) })}
        {:else}
          {$locale && m.detail_op_ed_queued_soon()}
        {/if}
      </p>
    {/if}
    <label for="anime_op_ed" class="block text-label text-subtle">{$locale && m.detail_op_ed_label()}</label>
    <select
      id="anime_op_ed"
      class="w-full rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
      value={chosen}
      disabled={saving}
      on:change={choose}
    >
      <option value="default">
        {$locale &&
          m.detail_op_ed_follow({
            state: followState ? m.detail_op_ed_follow_on() : m.detail_op_ed_follow_off(),
          })}
      </option>
      <option value="on">{$locale && m.detail_op_ed_on()}</option>
      <option value="off">{$locale && m.detail_op_ed_off()}</option>
    </select>
    <p class="text-caption text-subtle">{$locale && m.detail_op_ed_hint()}</p>
  </div>
{/if}
