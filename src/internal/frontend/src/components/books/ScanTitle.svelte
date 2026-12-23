<script lang="ts">
  // The title a scan filed a release under: a link when it is followed, else a Follow button. The
  // scans follow nothing on their own (decisions/296).
  import { followBook, followBookByName, type BookKind, type BookScanRelease } from "../../lib/api/client.js";
  import Button from "../ui/Button.svelte";
  import * as m from "../../lib/i18n/messages.js";
  import { locale } from "../../lib/stores/locale.js";
  import { toast } from "../../lib/stores/toast.js";
  import { isOwnBookId } from "../../lib/domain/books.js";

  export let release: BookScanRelease;

  let following = false;
  // The id it got from the button here: the page's own list is read again only on its next load.
  let followedHere = 0;

  $: followedId = release.followed_id || followedHere;
  // An id AniList gave: a title followed without it has one of the app's own, and may be unfollowed since.
  $: aniListId = release.media_id && !isOwnBookId(release.media_id) ? release.media_id : 0;
  let kind: BookKind | null;
  $: kind = release.kind === "manga" || release.kind === "light_novel" ? release.kind : null;

  async function follow() {
    if (!release.title || !kind) return;
    following = true;
    try {
      const t = aniListId ? await followBook(aniListId) : await followBookByName(release.title, kind);
      followedHere = t.media_id;
      toast.success(m.books_followed({ title: t.name }));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : m.books_follow_failed());
    } finally {
      following = false;
    }
  }
</script>

{#if release.title}
  <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-caption text-subtle">
    <p class="min-w-0 [overflow-wrap:anywhere]">
      {#if followedId}
        {$locale && m.books_following()}
        <a href="#/books/{followedId}" class="text-accent hover:underline">{release.title}</a>
      {:else if aniListId}
        {$locale && m.books_daily_anilist({ title: release.title })}
      {:else}
        {$locale && m.books_daily_unmatched({ title: release.title })}
      {/if}
    </p>
    {#if !followedId && kind}
      <span title={($locale && m.books_follow_scan_hint()) || ""}>
        <Button disabled={following} ariaLabel={($locale && m.books_follow_title({ title: release.title })) || ""} on:click={follow}>
          {following ? $locale && m.books_following_now() : $locale && m.books_follow()}
        </Button>
      </span>
    {/if}
  </div>
{/if}
