<script lang="ts">
  import Router, { type RouteDefinition } from "svelte-spa-router";
  import AppShell from "./components/shell/AppShell.svelte";
  import Status from "./routes/Status.svelte";
  import AnimeDetail from "./routes/AnimeDetail.svelte";
  import Config from "./routes/Config.svelte";
  import Priorities from "./routes/Priorities.svelte";
  import Lists from "./routes/Lists.svelte";
  import Filters from "./routes/Filters.svelte";
  import Logs from "./routes/Logs.svelte";
  import Notifications from "./routes/Notifications.svelte";
  import Downloads from "./routes/Downloads.svelte";
  import AddAnime from "./routes/AddAnime.svelte";
  import Books from "./routes/Books.svelte";
  import AddBook from "./routes/AddBook.svelte";
  import BookDetail from "./routes/BookDetail.svelte";
  import BookReleases from "./routes/BookReleases.svelte";
  import BooksDaily from "./routes/BooksDaily.svelte";
  import BooksPastScan from "./routes/BooksPastScan.svelte";
  import TorrentPicker from "./routes/TorrentPicker.svelte";
  import Report from "./routes/Report.svelte";
  import Blacklist from "./routes/Blacklist.svelte";
  import Review from "./routes/Review.svelte";
  import Found from "./routes/Found.svelte";
  import Browser from "./routes/Browser.svelte";
  import Gathered from "./routes/Gathered.svelte";
  import Account from "./routes/Account.svelte";
  import UnsavedChangesDialog from "./components/UnsavedChangesDialog.svelte";
  import Backups from "./routes/Backups.svelte";
  import Recovery from "./components/Recovery.svelte";
  import { getRecovery, type RecoveryStatus } from "./lib/api/backups.js";
  import SignIn from "./components/auth/SignIn.svelte";
  import Setup from "./components/auth/Setup.svelte";
  import Loading from "./components/Loading.svelte";
  import Button from "./components/ui/Button.svelte";
  import { authGate, refreshAuth, screenFor } from "./lib/stores/auth.js";
  import { onDestroy, onMount } from "svelte";
  import { installUnsavedGuard } from "./lib/stores/unsavedChanges.js";
  import * as m from "./lib/i18n/messages.js";

  // Its capture-phase hashchange listener runs ahead of the router's bubble-phase one, so it can
  // stop a route change before the page unmounts (decisions/129).
  // The question is UnsavedChangesDialog, below: Save or Exit anyway.
  onDestroy(installUnsavedGuard());

  // The login (decisions/234): the app mounts only once the daemon says this browser may use it,
  // so no screen fires requests, and no WebSocket opens, before the sign-in.
  onMount(() => {
    void refreshAuth();
  });
  $: screen = screenFor($authGate);

  // Once signed in: does the daemon wait on its recovery page (config.json unreadable,
  // decisions/261)? Asked before the app mounts, whose requests would all answer 503 then.
  let recovery: RecoveryStatus | null = null;
  let recoveryAsked = false;
  $: if (screen === "app" && !recoveryAsked) {
    recoveryAsked = true;
    getRecovery()
      .then((st) => (recovery = st))
      .catch(() => (recovery = { active: false }));
  }

  // Longer paths first: svelte-spa-router walks insertion order, so `/status/:id` would
  // swallow `/status/:id/torrents` if it were registered first.
  const routes: RouteDefinition = {
    "/": Status,
    "/status/:id/torrents": TorrentPicker,
    "/status/:id/episodes/:episode/torrents": TorrentPicker,
    "/status/:id": AnimeDetail,
    "/status": Status,
    "/add/:id/torrents": TorrentPicker,
    "/add": AddAnime,
    // The Books section (the books spec, section 10); /books/add before /books/:id.
    "/books/add": AddBook,
    "/books/daily": BooksDaily,
    "/books/past": BooksPastScan,
    "/books/:id/releases": BookReleases,
    "/books/:id": BookDetail,
    "/books": Books,
    "/downloads": Downloads,
    "/config": Config,
    "/priorities": Priorities,
    "/lists": Lists,
    "/filters": Filters,
    "/logs": Logs,
    "/notifications": Notifications,
    "/blacklist": Blacklist,
    "/review": Review,
    "/found": Found,
    "/browser": Browser,
    "/gathered": Gathered,
    "/report": Report,
    "/account": Account,
    "/backups": Backups,
  };
</script>

{#if screen === "checking"}
  <div class="flex min-h-screen items-center justify-center bg-window text-body">
    <Loading message={m.auth_checking()} />
  </div>
{:else if screen === "unreachable"}
  <div class="flex min-h-screen flex-col items-center justify-center gap-3 bg-window text-body">
    <p class="text-copy text-danger">{m.auth_unreachable()}</p>
    <Button on:click={() => refreshAuth()}>{m.auth_retry()}</Button>
  </div>
{:else if screen === "setup" && $authGate.state === "ready"}
  <Setup codeRequired={$authGate.status.setup_code_required} />
{:else if screen === "signin"}
  <SignIn />
{:else if recovery === null}
  <div class="flex min-h-screen items-center justify-center bg-window text-body">
    <Loading message={m.auth_checking()} />
  </div>
{:else if recovery.active}
  <Recovery status={recovery} />
{:else}
  <AppShell>
    <Router {routes} />
  </AppShell>
  <UnsavedChangesDialog />
{/if}
