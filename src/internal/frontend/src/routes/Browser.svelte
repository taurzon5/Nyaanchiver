<script lang="ts">
  // The in-app browser (the in-app browser spec): a Firefox ESR with uBlock Origin on a KasmVNC
  // display where the app runs, framed from the app's own port (decisions/187). Started from here,
  // stopped by the button or browser_idle_stop_minutes after the last viewer left. The panel lists
  // the releases the gathering add-on reads; a magnet clicked in the browser is offered for sending.
  import { onDestroy, onMount } from "svelte";
  import {
    getBrowserStatus,
    getGathered,
    startBrowser,
    stopBrowser,
    updateGatheredRelease,
    type BrowserGatheredEvent,
    type BrowserStatus,
    type GatheredRelease,
  } from "../lib/api/client.js";
  import { ensureWsConnected, onWsMessage } from "../lib/websocket/shared.js";
  import { browserFrameURL, frameNeedsResize, isRequiredPart, viewerScale } from "../lib/domain/browserFrame.js";
  import GatheredReleaseRow from "../components/GatheredReleaseRow.svelte";
  import SendToAnimeDialog from "../components/SendToAnimeDialog.svelte";
  import Button from "../components/ui/Button.svelte";
  import Chip from "../components/ui/Chip.svelte";
  import Loading from "../components/Loading.svelte";
  import { toast } from "../lib/stores/toast.js";
  import { locale } from "../lib/stores/locale.js";
  import * as m from "../lib/i18n/messages.js";

  const PANEL_KEY = "aad.browser.panel";
  const PANEL_LIMIT = 30;

  let status: BrowserStatus | null = null;
  let loadFailed = false;
  let starting = false;
  let releases: GatheredRelease[] = [];
  let sending: GatheredRelease | null = null;
  let clicked: GatheredRelease | null = null;
  let panelOpen = readPanel();
  let refreshTimer: ReturnType<typeof setTimeout> | undefined;

  // The quality from the settings; HiDPI when this screen is scaled (the user's choice: auto), with
  // Firefox drawing at the same scale so the page isn't shown at half size.
  const pixelRatio = typeof window !== "undefined" ? window.devicePixelRatio || 1 : 1;
  $: frameURL = browserFrameURL(status?.quality, pixelRatio);

  // KasmVNC's client sometimes settles on a smaller display than its frame (see
  // frameNeedsResize); while the browser shows, a check every few seconds sends it a resize event,
  // which makes it ask for the frame's size again (decisions/187). The frame is the app's own
  // origin.
  let frameEl: HTMLIFrameElement | undefined;
  function keepFrameSized(): void {
    try {
      const doc = frameEl?.contentDocument;
      if (!frameEl || !doc) return;
      const canvas = [...doc.querySelectorAll("canvas")].reduce<HTMLCanvasElement | null>(
        (big, c) => (!big || c.width * c.height > big.width * big.height ? c : big),
        null,
      );
      if (canvas && frameNeedsResize(canvas, { width: frameEl.clientWidth, height: frameEl.clientHeight }, pixelRatio)) {
        frameEl.contentWindow?.dispatchEvent(new Event("resize"));
      }
    } catch {
      // A frame not loaded yet, or not the client: the next tick tries again.
    }
  }
  const sizeTimer = setInterval(keepFrameSized, 3000);

  function readPanel(): boolean {
    try {
      return localStorage.getItem(PANEL_KEY) !== "0";
    } catch {
      return true;
    }
  }

  function togglePanel(): void {
    panelOpen = !panelOpen;
    try {
      localStorage.setItem(PANEL_KEY, panelOpen ? "1" : "0");
    } catch {
      // A per-viewer convenience only.
    }
  }

  $: missingRequired = status?.missing.filter(isRequiredPart) ?? [];
  $: noWindowManager = status?.missing.includes("window_manager") ?? false;

  function partLabel(part: string): string {
    if (part === "kasmvnc") return m.browser_missing_kasmvnc();
    if (part === "firefox") return m.browser_missing_firefox();
    return part;
  }

  async function loadStatus(): Promise<void> {
    try {
      status = await getBrowserStatus({ silent: true });
      loadFailed = false;
      // Running at another screen's scale (opened from a laptop, then a desktop): Firefox
      // restarts at this one (decisions/187). Not something the user asked for, so a failure
      // stays quiet and leaves the page as it was.
      if (status.running && (status.scale ?? 1) !== viewerScale(pixelRatio)) {
        status = await startBrowser(pixelRatio, { silent: true }).catch(() => status!);
      }
    } catch {
      loadFailed = true;
    }
  }

  async function loadReleases(): Promise<void> {
    try {
      releases = (await getGathered("", PANEL_LIMIT)).releases;
    } catch {
      // The panel keeps what it had; the Gathered page says when the list can't load.
    }
  }

  async function start(): Promise<void> {
    starting = true;
    try {
      status = await startBrowser(pixelRatio);
    } catch (e) {
      toast.error(m.browser_start_failed({ error: e instanceof Error ? e.message : String(e) }));
      await loadStatus();
    } finally {
      starting = false;
    }
  }

  async function stop(): Promise<void> {
    try {
      status = await stopBrowser();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    }
  }

  async function star(r: GatheredRelease): Promise<void> {
    try {
      const next = await updateGatheredRelease(r.id, { starred: !r.starred });
      releases = releases.map((x) => (x.id === next.id ? next : x));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    }
  }

  onMount(() => {
    void loadStatus();
    void loadReleases();
    // The status follows the pushes: a connection that has been failing retries now (decisions/258).
    ensureWsConnected();
  });

  const offStatus = onWsMessage<BrowserStatus>("browser_status", (s) => (status = s));
  const offGathered = onWsMessage<BrowserGatheredEvent>("browser_gathered", (e) => {
    if (e.clicked) clicked = e.clicked;
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(loadReleases, 500);
  });

  onDestroy(() => {
    offStatus();
    offGathered();
    clearInterval(sizeTimer);
    clearTimeout(refreshTimer);
  });
</script>

<div class="flex min-h-0 flex-col gap-3">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div class="min-w-0">
      <h1 class="text-screen-title text-heading">{$locale && m.browser_title()}</h1>
      <p class="mt-0.5 max-w-[70ch] text-caption text-subtle">{$locale && m.browser_intro()}</p>
    </div>
    {#if status?.running}
      <div class="flex flex-wrap items-center gap-2">
        <Button variant="ghost" href={frameURL} target="_blank">{$locale && m.browser_full_screen()}</Button>
        <Button variant="ghost" on:click={togglePanel}>
          {$locale && (panelOpen ? m.browser_panel_hide() : m.browser_panel_show())}
        </Button>
        <Button variant="warn" on:click={stop}>{$locale && m.browser_stop()}</Button>
      </div>
    {/if}
  </div>

  {#if !status && !loadFailed}
    <Loading />
  {:else if loadFailed || !status}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" role="alert">{$locale && m.browser_load_error()}</div>
  {:else if !status.supported}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" data-testid="browser-unsupported">{$locale && m.browser_unsupported()}</div>
  {:else if !status.installed}
    <div class="rounded-card border border-default bg-card p-4 text-copy text-body" data-testid="browser-not-installed">
      <p class="font-semibold text-heading">{$locale && m.browser_not_installed()}</p>
      <ul class="mt-2 list-disc pl-5">
        {#each missingRequired as part (part)}
          <li>{$locale && partLabel(part)}</li>
        {/each}
      </ul>
      <p class="mt-2 text-caption text-subtle">{$locale && m.browser_install_hint()}</p>
    </div>
  {:else}
    {#if noWindowManager}
      <p class="rounded-field border border-default bg-card px-3 py-2 text-caption text-body" role="status">{$locale && m.browser_no_wm()}</p>
    {/if}
    {#if !status.firefox_esr}
      <p class="rounded-field border border-default bg-card px-3 py-2 text-caption text-body" role="status">{$locale && m.browser_not_esr()}</p>
    {/if}

    {#if clicked}
      <div class="flex flex-wrap items-center gap-3 rounded-card border border-accent bg-card px-3 py-2.5" role="status" data-testid="browser-clicked">
        <p class="min-w-0 flex-1 wrap-break-word text-copy text-heading">{$locale && m.browser_clicked({ name: clicked.name })}</p>
        <Button variant="solid" on:click={() => { sending = clicked; clicked = null; }}>{$locale && m.browser_clicked_send()}</Button>
        <Button variant="ghost" on:click={() => (clicked = null)}>{$locale && m.browser_clicked_dismiss()}</Button>
      </div>
    {/if}

    {#if !status.running}
      <div class="flex flex-col items-start gap-3 rounded-card border border-default bg-card p-4" data-testid="browser-stopped">
        {#if status.last_error}
          <p class="text-copy text-danger" role="alert">{$locale && m.browser_last_error({ error: status.last_error })}</p>
        {/if}
        <p class="text-copy text-body">{$locale && m.browser_stopped()}</p>
        {#if starting || status.starting}
          <Loading message={$locale && m.browser_starting()} />
        {:else}
          <Button variant="solid" on:click={start}>{$locale && m.browser_start()}</Button>
        {/if}
      </div>
    {:else}
      <div class="flex flex-wrap items-center gap-2 text-caption text-subtle" data-testid="browser-running">
        {#if status.gpu}
          <span title={$locale && m.browser_gpu_title({ node: status.gpu })}><Chip variant="ok">{$locale && m.browser_gpu()}</Chip></span>
        {:else}
          <Chip variant="neutral">{$locale && m.browser_software()}</Chip>
        {/if}
        {#if status.sandboxed}
          <span title={$locale && m.browser_sandboxed_title()}><Chip variant="ok">{$locale && m.browser_sandboxed()}</Chip></span>
        {:else}
          <span title={status.sandbox_note}><Chip variant="warn">{$locale && m.browser_not_sandboxed()}</Chip></span>
        {/if}
        {#if status.ublock}
          <Chip variant="ok">{$locale && m.browser_ublock({ version: status.ublock })}</Chip>
        {:else if status.ublock_error}
          <span title={status.ublock_error}><Chip variant="warn">{$locale && m.browser_ublock_missing()}</Chip></span>
        {:else}
          <Chip variant="neutral">{$locale && m.browser_ublock_pending()}</Chip>
        {/if}
        <span>
          {#if status.idle_stop_minutes > 0}
            {$locale && m.browser_idle_note({ count: status.idle_stop_minutes })}
          {:else}
            {$locale && m.browser_idle_never()}
          {/if}
        </span>
      </div>
      <div class="flex min-h-0 flex-col gap-3 lg:flex-row">
        <iframe
          bind:this={frameEl}
          src={frameURL}
          title={$locale && m.browser_frame_title()}
          class="h-[calc(100vh-220px)] min-h-[420px] w-full min-w-0 flex-1 rounded-card border border-default bg-window"
          allow="clipboard-read; clipboard-write; fullscreen"
          data-testid="browser-frame"
        ></iframe>
        {#if panelOpen}
          <aside class="flex w-full shrink-0 flex-col gap-2 lg:h-[calc(100vh-220px)] lg:w-80" data-testid="browser-panel">
            <div class="flex items-center justify-between">
              <h2 class="text-card-title text-heading">{$locale && m.gathered_panel_title()}</h2>
              <a href="#/gathered" class="text-caption text-accent hover:underline">{$locale && m.gathered_all()}</a>
            </div>
            {#if releases.length === 0}
              <p class="text-caption text-subtle">{$locale && m.gathered_panel_empty()}</p>
            {:else}
              <ul class="flex min-h-0 flex-col gap-2 overflow-y-auto">
                {#each releases as r (r.id)}
                  <GatheredReleaseRow release={r} compact={true} on:send={(e) => (sending = e.detail)} on:star={(e) => star(e.detail)} />
                {/each}
              </ul>
            {/if}
          </aside>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<SendToAnimeDialog release={sending} on:close={() => (sending = null)} />
