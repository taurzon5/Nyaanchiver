<script lang="ts">
  // Picks a folder on the daemon's machine (in Docker or an LXC, the container's), for the library
  // and the download folders: GET /folders lists a folder's folders, POST /folders makes a new one.
  // Starts at the field's current path, or its nearest existing parent, else at the root.
  import { createEventDispatcher, tick } from "svelte";
  import { ArrowUp, Folder, FolderPlus } from "@lucide/svelte";
  import Modal from "./ui/Modal.svelte";
  import Button from "./ui/Button.svelte";
  import { createFolder, listFolders, type FolderListing } from "../lib/api/client.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";

  export let open = false;
  /** Where to start: the field's current value. */
  export let start = "";
  export let title = "";
  /**
   * Offers New folder. Only the library's field does: the incomplete folder and the download
   * folders must already exist, so a drive that isn't mounted isn't filled through its empty mount
   * point (decisions/141, decisions/154, decisions/224).
   */
  export let allowCreate = false;

  const dispatch = createEventDispatcher<{ select: string }>();
  const titleId = `folder-picker-${Math.random().toString(36).slice(2, 9)}`;

  let listing: FolderListing | null = null;
  let error = "";
  let loading = false;
  let newName = "";
  let creating = false;

  $: if (open) void openAt(start);

  async function openAt(path: string) {
    // The field may hold a folder that doesn't exist yet: walk up to the first one that does.
    let p = path.trim();
    for (let i = 0; i < 40; i++) {
      if (await go(p, true)) return;
      const up = p.replace(/[\\/]+$/, "").replace(/[\\/][^\\/]*$/, "");
      if (!p || up === p) break;
      p = up || "/";
    }
    await go("", false);
  }

  /** Lists path; quiet failures are for openAt's walk up. */
  async function go(path: string, quiet = false): Promise<boolean> {
    loading = true;
    try {
      listing = await listFolders(path);
      error = "";
      newName = "";
      return true;
    } catch (e) {
      if (!quiet) error = e instanceof Error ? e.message : String(e);
      return false;
    } finally {
      loading = false;
    }
  }

  async function makeFolder() {
    const name = newName.trim();
    if (!listing?.path || !name || /[\\/]/.test(name)) return;
    creating = true;
    try {
      const sep = listing.path.includes("\\") ? "\\" : "/";
      const made = await createFolder(listing.path.replace(/[\\/]+$/, "") + sep + name);
      await go(made.path);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      creating = false;
    }
  }

  function choose() {
    if (!listing?.path) return;
    dispatch("select", listing.path);
    open = false;
  }

  async function close() {
    open = false;
    await tick();
  }
</script>

<Modal {open} labelledBy={titleId} on:close={close}>
  <h3 id={titleId} class="text-card-title leading-snug text-heading">{title || ($locale && m.folder_picker_title())}</h3>
  <p class="mt-1 text-caption text-subtle">{$locale && m.folder_picker_hint()}</p>

  <div class="mt-4 rounded-field border border-default bg-sunken" data-testid="folder-picker">
    <div class="flex items-center gap-2 border-b border-default px-3 py-2">
      <button
        type="button"
        class="rounded-control p-1 text-subtle transition-colors hover:bg-control hover:text-body disabled:opacity-40"
        aria-label={($locale && m.folder_picker_up()) || ""}
        disabled={!listing || (listing.parent === "" && (listing.path === "" || listing.path === "/"))}
        on:click={() => listing && go(listing.parent)}
      >
        <ArrowUp size={16} />
      </button>
      <!-- Right to left, so a long path loses its start, not the folder it ends in; <bdi> keeps the
           path itself left to right. -->
      <span class="min-w-0 flex-1 truncate text-left font-mono text-caption text-heading [direction:rtl]" title={listing?.path ?? ""}>
        <bdi>{listing?.path || ($locale && m.folder_picker_roots())}</bdi>
      </span>
    </div>
    <ul class="max-h-72 overflow-y-auto py-1" aria-busy={loading}>
      {#each listing?.folders ?? [] as f (f.path)}
        <li>
          <button
            type="button"
            class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-copy text-body transition-colors hover:bg-control"
            on:click={() => go(f.path)}
          >
            <Folder size={15} class="shrink-0 text-subtle" />
            <span class="truncate">{f.name}</span>
          </button>
        </li>
      {:else}
        {#if !loading}
          <li class="px-3 py-2 text-caption text-subtle">{$locale && m.folder_picker_empty()}</li>
        {/if}
      {/each}
      {#if listing?.truncated}
        <li class="px-3 py-1.5 text-caption text-subtle">{$locale && m.folder_picker_truncated()}</li>
      {/if}
    </ul>
    {#if allowCreate && listing?.path}
      <form class="flex items-center gap-2 border-t border-default px-3 py-2" on:submit|preventDefault={makeFolder}>
        <FolderPlus size={15} class="shrink-0 text-subtle" />
        <input
          type="text"
          bind:value={newName}
          placeholder={($locale && m.folder_picker_new_placeholder()) || ""}
          aria-label={($locale && m.folder_picker_new_placeholder()) || ""}
          class="min-w-0 flex-1 rounded-control border border-default bg-control px-2 py-1 text-caption text-heading outline-hidden focus:border-accent"
        />
        <Button type="submit" variant="ghost" disabled={creating || !newName.trim() || /[\\/]/.test(newName)}>
          {$locale && m.folder_picker_create()}
        </Button>
      </form>
    {/if}
  </div>

  {#if error}
    <p class="mt-2 text-caption text-danger" role="alert">{error}</p>
  {:else if listing?.path && !listing.writable}
    <p class="mt-2 text-caption text-danger">{$locale && m.folder_picker_not_writable()}</p>
  {/if}

  <div class="mt-5 flex justify-end gap-2">
    <Button variant="ghost" on:click={close}>{$locale && m.folder_picker_cancel()}</Button>
    <Button variant="solid" disabled={!listing?.path} on:click={choose}>{$locale && m.folder_picker_choose()}</Button>
  </div>
</Modal>
