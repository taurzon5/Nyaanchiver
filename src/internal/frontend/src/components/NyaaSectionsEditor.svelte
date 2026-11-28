<script lang="ts">
  // Which of Nyaa's anime categories a search reads, and trusted-only (decisions/180): the global
  // setting on the Config page and a queue's own on the Priorities page. The categories are a
  // fallback in a fixed order, so the list is a set; at least one stays on (the last can't be
  // unticked). Each option says what it brings and what it costs.
  import { createEventDispatcher } from "svelte";
  import Checkbox from "./ui/Checkbox.svelte";
  import Toggle from "./ui/Toggle.svelte";
  import { NYAA_CATEGORIES, type NyaaCategory, type NyaaSections } from "../lib/domain/nyaaSections.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";

  export let sections: NyaaSections;
  /** Prefixes the inputs' ids, so two editors on one page don't share them. */
  export let idPrefix: string;
  export let disabled = false;

  const dispatch = createEventDispatcher<{ change: NyaaSections }>();

  $: labels = ($locale && {
    english: [m.nyaa_category_english(), m.nyaa_category_english_hint()],
    "non-english": [m.nyaa_category_non_english(), m.nyaa_category_non_english_hint()],
    raw: [m.nyaa_category_raw(), m.nyaa_category_raw_hint()],
  }) as Record<NyaaCategory, [string, string]>;

  $: on = sections.categories ?? [];

  function emit(next: NyaaSections) {
    sections = next;
    dispatch("change", next);
  }

  function toggle(category: NyaaCategory) {
    const next = on.includes(category) ? on.filter((c) => c !== category) : [...on, category];
    emit({ ...sections, categories: NYAA_CATEGORIES.filter((c) => next.includes(c)) });
  }
</script>

<fieldset class="space-y-3" {disabled}>
  <legend class="sr-only">{$locale && m.nyaa_sections_title()}</legend>
  <p class="text-caption text-subtle">{$locale && m.nyaa_sections_intro()}</p>
  <ul class="space-y-2.5">
    {#each NYAA_CATEGORIES as category (category)}
      {@const checked = on.includes(category)}
      <li class="space-y-0.5">
        <Checkbox
          id="{idPrefix}-{category}"
          {checked}
          disabled={disabled || (checked && on.length === 1)}
          label={labels?.[category]?.[0] ?? category}
          on:change={() => toggle(category)}
        />
        <p class="pl-6 text-caption text-subtle">{labels?.[category]?.[1] ?? ""}</p>
      </li>
    {/each}
  </ul>
  <div class="space-y-0.5">
    <Toggle
      id="{idPrefix}-trusted-only"
      describedBy="{idPrefix}-trusted-only-hint"
      checked={sections.trusted_only}
      {disabled}
      label={$locale && m.nyaa_trusted_only()}
      inline={true}
      on:change={(e) => emit({ ...sections, trusted_only: (e.target as HTMLInputElement).checked })}
    />
    <p id="{idPrefix}-trusted-only-hint" class="text-caption text-subtle">{$locale && m.nyaa_trusted_only_hint()}</p>
  </div>
</fieldset>
