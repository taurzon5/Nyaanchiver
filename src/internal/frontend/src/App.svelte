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
  import TorrentPicker from "./routes/TorrentPicker.svelte";
  import Report from "./routes/Report.svelte";
  import Blacklist from "./routes/Blacklist.svelte";
  import Review from "./routes/Review.svelte";
  import Found from "./routes/Found.svelte";
  import Browser from "./routes/Browser.svelte";
  import Gathered from "./routes/Gathered.svelte";
  import { onDestroy } from "svelte";
  import { installUnsavedGuard } from "./lib/stores/unsavedChanges.js";
  import * as m from "./lib/i18n/messages.js";

  // Its capture-phase hashchange listener runs ahead of the router's bubble-phase one, so it can
  // stop a route change before the page unmounts (decisions/129).
  onDestroy(installUnsavedGuard(() => window.confirm(m.unsaved_changes_confirm())));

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
  };
</script>

<AppShell>
  <Router {routes} />
</AppShell>
