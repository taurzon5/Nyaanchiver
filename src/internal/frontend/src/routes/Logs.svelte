<script lang="ts">
  // Logs: the page around the log viewer (LogViewer.svelte), which Configuration → Logs shows too.
  // Here it fills the screen, keeps its view in the querystring and has the export.
  import LogViewer from "../components/LogViewer.svelte";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
</script>

<div class="flex flex-col" style="height: calc(100vh - 8rem)">
  <div class="mb-4 flex-none">
    <h1 class="text-screen-title text-heading">{$locale && m.logs_title()}</h1>
    <p class="mt-0.5 text-caption text-subtle">{$locale && m.logs_subtitle()}</p>
  </div>
  <LogViewer syncUrl={true} showExport={true} />
</div>
