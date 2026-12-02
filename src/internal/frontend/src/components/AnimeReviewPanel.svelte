<script lang="ts">
  // An anime's matching names (decisions/172, decisions/173): the releases held for review for it,
  // its aliases (learned from an Accept; typed ones only with typed_aliases on), and the rejections
  // it remembers, each of which can be undone. Shown only when there is something to show or the
  // option lets you type a name.
  import {
    addAnimeAlias,
    forgetRejection,
    getAnimeAliases,
    getReviews,
    removeAnimeAlias,
    type AnimeAlias,
    type HeldRelease,
    type Rejection,
  } from "../lib/api/client.js";
  import Button from "./ui/Button.svelte";
  import ReviewList from "./ReviewList.svelte";
  import { toast } from "../lib/stores/toast.js";
  import { refreshHeldReviews } from "../lib/stores/heldReviews.js";
  import { locale } from "../lib/stores/locale.js";
  import * as m from "../lib/i18n/messages.js";

  export let animeId: number;

  let held: HeldRelease[] = [];
  let rejected: Rejection[] = [];
  let aliases: AnimeAlias[] = [];
  let typedOn = false;
  let newAlias = "";
  let saving = false;

  async function load(id: number): Promise<void> {
    try {
      const [reviews, names] = await Promise.all([getReviews(id, { silent: true }), getAnimeAliases(id, { silent: true })]);
      held = reviews.held;
      rejected = reviews.rejected ?? [];
      aliases = names.aliases;
      typedOn = names.typed_aliases;
    } catch {
      held = [];
      rejected = [];
      aliases = [];
    }
  }
  $: load(animeId);

  async function add(): Promise<void> {
    const name = newAlias.trim();
    if (!name) return;
    saving = true;
    try {
      aliases = (await addAnimeAlias(animeId, name)).aliases;
      newAlias = "";
    } catch (error) {
      toast.error(error instanceof Error ? error.message : String(error));
    } finally {
      saving = false;
    }
  }

  async function remove(a: AnimeAlias): Promise<void> {
    try {
      aliases = (await removeAnimeAlias(animeId, a.name)).aliases;
    } catch (error) {
      toast.error(error instanceof Error ? error.message : String(error));
    }
  }

  async function undo(r: Rejection): Promise<void> {
    try {
      await forgetRejection(animeId, r.title ? { title: r.title } : { name: r.name });
      rejected = rejected.filter((x) => x !== r);
      refreshHeldReviews();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : String(error));
    }
  }

  $: shown = (a: AnimeAlias) => !a.typed || typedOn;
</script>

{#if held.length > 0 || rejected.length > 0 || aliases.some(shown) || typedOn}
  <section class="space-y-3 rounded-card border border-default bg-card p-4.5" data-testid="anime-review-panel">
    {#if held.length > 0}
      <div class="space-y-2">
        <h2 class="text-card-title text-heading">{$locale && m.review_panel_held({ count: held.length })}</h2>
        <p class="text-caption text-subtle">{$locale && m.review_panel_held_hint()}</p>
        <ReviewList items={held} on:changed={() => load(animeId)} />
      </div>
    {/if}

    {#if aliases.some(shown) || typedOn}
      <div class="space-y-1.5" data-testid="anime-aliases">
        <h2 class="text-label text-subtle">{$locale && m.alias_title()}</h2>
        <p class="text-caption text-subtle">{$locale && (typedOn ? m.alias_hint_typed() : m.alias_hint_learned())}</p>
        {#if aliases.some(shown)}
          <ul class="flex flex-wrap gap-2">
            {#each aliases.filter(shown) as a (a.name)}
              <li class="inline-flex items-center gap-1 rounded-full border border-default bg-control px-2.5 py-0.5 text-caption text-body">
                <span>{a.name}</span>
                <span class="text-subtle">· {$locale && (a.typed ? m.alias_typed() : m.alias_learned())}</span>
                <button
                  type="button"
                  class="ml-1 text-subtle hover:text-heading"
                  aria-label={($locale && m.alias_remove({ name: a.name })) || ""}
                  on:click={() => remove(a)}>×</button
                >
              </li>
            {/each}
          </ul>
        {/if}
        {#if typedOn}
          <form class="flex gap-2" on:submit|preventDefault={add}>
            <input
              class="min-w-0 flex-1 rounded-field border border-default bg-control px-3 py-2 text-copy text-body"
              aria-label={($locale && m.alias_add_label()) || ""}
              placeholder={($locale && m.alias_add_placeholder()) || ""}
              bind:value={newAlias}
              disabled={saving}
            />
            <Button type="submit" variant="ghost" disabled={saving || !newAlias.trim()}>{$locale && m.alias_add()}</Button>
          </form>
        {/if}
      </div>
    {/if}

    {#if rejected.length > 0}
      <div class="space-y-1.5" data-testid="anime-rejections">
        <h2 class="text-label text-subtle">{$locale && m.review_rejected_title()}</h2>
        <ul class="flex flex-col gap-1">
          {#each rejected as r (r.at + (r.title ?? r.name))}
            <li class="flex items-center gap-2 text-caption text-body">
              <span class="min-w-0 flex-1 wrap-break-word">
                {$locale && (r.title ? m.review_rejected_by_title({ title: r.title }) : m.review_rejected_by_name({ name: r.name ?? "" }))}
              </span>
              <Button variant="ghost" on:click={() => undo(r)}>{$locale && m.review_undo()}</Button>
            </li>
          {/each}
        </ul>
      </div>
    {/if}
  </section>
{/if}
