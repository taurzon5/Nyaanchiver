<script lang="ts">
  // The login's settings (decisions/234): who is signed in, the password, the API key the CLI and
  // scripts send, and who must sign in. Signing out reloads the page, so nothing of the session
  // stays in memory.
  import { onMount } from "svelte";
  import { KeyRound, LogOut } from "@lucide/svelte";
  import Button from "../components/ui/Button.svelte";
  import { ApiError } from "../lib/api/client.js";
  import {
    changePassword,
    getApiKey,
    getAuthSettings,
    regenerateApiKey,
    setAuthMode,
    signOut,
    type AuthMode,
  } from "../lib/api/auth.js";
  import { authGate } from "../lib/stores/auth.js";
  import { toast } from "../lib/stores/toast.js";
  import * as m from "../lib/i18n/messages.js";
  import { locale } from "../lib/stores/locale.js";
  import PageHeader from "../components/shell/PageHeader.svelte";

  $: T = $locale && {
    title: m.account_title(),
    subtitle: m.account_subtitle(),
    viaLocal: m.account_via_local(),
    signOut: m.account_signout(),
    passwordTitle: m.account_password_title(),
    current: m.account_password_current(),
    next: m.account_password_new(),
    confirm: m.auth_password_confirm(),
    hint: m.auth_password_hint(),
    savePassword: m.account_password_save(),
    keyTitle: m.account_apikey_title(),
    keyHint: m.account_apikey_hint(),
    show: m.account_apikey_show(),
    hide: m.account_apikey_hide(),
    copy: m.account_apikey_copy(),
    regenerate: m.account_apikey_regenerate(),
    modeTitle: m.account_mode_title(),
    modeEnabled: m.account_mode_enabled(),
    modeEnabledHint: m.account_mode_enabled_hint(),
    modeLocal: m.account_mode_local(),
    modeLocalHint: m.account_mode_local_hint(),
  };

  $: status = $authGate.state === "ready" ? $authGate.status : null;
  $: viaSession = status?.via === "session";

  let mode: AuthMode = "enabled";
  let username = "";
  let loadFailed = false;
  let apiKey = "";
  let showKey = false;
  let savingMode = false;

  let current = "";
  let next = "";
  let confirm = "";
  let savingPassword = false;
  let passwordError = "";
  $: mismatch = confirm !== "" && next !== confirm;

  onMount(async () => {
    try {
      const [settings, key] = await Promise.all([getAuthSettings(), getApiKey()]);
      mode = settings.mode;
      username = settings.username ?? "";
      apiKey = key.api_key;
    } catch {
      loadFailed = true;
    }
  });

  async function saveMode(value: AuthMode) {
    if (savingMode || value === mode) return;
    const previous = mode;
    mode = value;
    savingMode = true;
    try {
      mode = (await setAuthMode(value)).mode;
      toast.success(m.account_mode_saved());
    } catch (e) {
      mode = previous;
      toast.error(e instanceof Error ? e.message : m.auth_unreachable());
    } finally {
      savingMode = false;
    }
  }

  async function savePassword() {
    if (savingPassword) return;
    if (next !== confirm) {
      passwordError = m.auth_passwords_differ();
      return;
    }
    savingPassword = true;
    passwordError = "";
    try {
      await changePassword(viaSession ? current : "", next);
      current = next = confirm = "";
      toast.success(m.account_password_saved());
    } catch (e) {
      if (e instanceof ApiError && e.code === "INVALID_CREDENTIALS") passwordError = m.account_password_wrong();
      else if (e instanceof ApiError && e.code === "TOO_MANY_ATTEMPTS")
        passwordError = m.auth_too_many({ seconds: String((e as ApiError & { retryAfter?: number }).retryAfter ?? 30) });
      else passwordError = e instanceof Error ? e.message : m.auth_unreachable();
    } finally {
      savingPassword = false;
    }
  }

  async function copyKey() {
    try {
      // navigator.clipboard only exists in a secure context; over plain http on the LAN a
      // selected textarea + execCommand still copies (as on the Logs page).
      if (navigator.clipboard) await navigator.clipboard.writeText(apiKey);
      else if (!copyBySelection(apiKey)) throw new Error("copy refused");
      toast.success(m.account_apikey_copied());
    } catch {
      showKey = true;
    }
  }

  function copyBySelection(text: string): boolean {
    const area = document.createElement("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.style.position = "fixed";
    area.style.opacity = "0";
    document.body.appendChild(area);
    area.select();
    try {
      return document.execCommand("copy");
    } finally {
      area.remove();
    }
  }

  async function newKey() {
    if (!window.confirm(m.account_apikey_regenerate_confirm())) return;
    try {
      apiKey = (await regenerateApiKey()).api_key;
      showKey = true;
      toast.success(m.account_apikey_regenerated());
    } catch (e) {
      toast.error(e instanceof Error ? e.message : m.auth_unreachable());
    }
  }

  async function doSignOut() {
    try {
      await signOut();
    } finally {
      window.location.reload();
    }
  }
</script>

<div class="flex flex-col gap-4">
  <PageHeader title={(T && T.title) || ""} subtitle={(T && T.subtitle) || ""}>
    {#if viaSession}
      <Button on:click={doSignOut}>
        <LogOut class="h-4 w-4" aria-hidden="true" />
        {T && T.signOut}
      </Button>
    {/if}
  </PageHeader>

  {#if loadFailed}
    <p class="text-copy text-danger">{m.account_load_error()}</p>
  {/if}

  <section class="flex flex-wrap items-center justify-between gap-3 rounded-card border border-default bg-card p-4">
    <div class="flex flex-col gap-0.5">
      <span class="text-copy font-semibold text-heading" data-testid="account-username">
        {username || status?.username ? m.account_signed_in_as({ username: username || status?.username || "" }) : ""}
      </span>
      {#if status?.via === "local"}
        <span class="text-caption text-subtle">{T && T.viaLocal}</span>
      {/if}
    </div>
  </section>

  <section class="flex flex-col gap-3 rounded-card border border-default bg-card p-4">
    <h2 class="text-card-title text-heading">{T && T.modeTitle}</h2>
    {#each [{ value: "enabled", label: T && T.modeEnabled, hint: T && T.modeEnabledHint }, { value: "disabled_for_local", label: T && T.modeLocal, hint: T && T.modeLocalHint }] as option (option.value)}
      <label class="flex cursor-pointer items-start gap-2">
        <input
          type="radio"
          name="auth-mode"
          value={option.value}
          checked={mode === option.value}
          disabled={savingMode || loadFailed}
          on:change={() => saveMode(option.value as AuthMode)}
          class="mt-1 accent-accent"
        />
        <span class="flex flex-col gap-0.5">
          <span class="text-copy font-semibold text-heading">{option.label}</span>
          <span class="text-caption text-subtle">{option.hint}</span>
        </span>
      </label>
    {/each}
  </section>

  <section class="flex flex-col gap-3 rounded-card border border-default bg-card p-4">
    <h2 class="flex items-center gap-2 text-card-title text-heading">
      <KeyRound class="h-4 w-4" aria-hidden="true" />
      {T && T.keyTitle}
    </h2>
    <p class="text-caption text-subtle">{T && T.keyHint}</p>
    <div class="flex flex-wrap items-center gap-2">
      <input
        readonly
        type={showKey ? "text" : "password"}
        value={apiKey}
        aria-label={T && T.keyTitle}
        data-testid="api-key"
        class="w-full min-w-0 rounded-field border border-default bg-sunken px-3 py-2 font-mono text-caption text-heading sm:w-0 sm:flex-1"
      />
      <Button on:click={() => (showKey = !showKey)} disabled={!apiKey}>{showKey ? T && T.hide : T && T.show}</Button>
      <Button on:click={copyKey} disabled={!apiKey}>{T && T.copy}</Button>
      <Button variant="warn" on:click={newKey} disabled={loadFailed}>{T && T.regenerate}</Button>
    </div>
  </section>

  <form class="flex flex-col gap-3 rounded-card border border-default bg-card p-4" on:submit|preventDefault={savePassword}>
    <h2 class="text-card-title text-heading">{T && T.passwordTitle}</h2>
    <input type="text" name="username" autocomplete="username" value={username} hidden readonly />
    {#if viaSession}
      <label class="flex flex-col gap-1.5">
        <span class="text-copy font-semibold text-heading">{T && T.current}</span>
        <input
          type="password"
          bind:value={current}
          autocomplete="current-password"
          required
          class="max-w-sm rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
        />
      </label>
    {/if}
    <div class="flex flex-col gap-1.5">
      <label for="account-new-password" class="text-copy font-semibold text-heading">{T && T.next}</label>
      <input
        id="account-new-password"
        aria-describedby="account-new-password-hint"
        type="password"
        bind:value={next}
        autocomplete="new-password"
        minlength="8"
        maxlength="256"
        required
        class="max-w-sm rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
      />
      <span id="account-new-password-hint" class="text-caption text-subtle">{T && T.hint}</span>
    </div>
    <div class="flex flex-col gap-1.5">
      <label for="account-confirm" class="text-copy font-semibold text-heading">{T && T.confirm}</label>
      <input
        id="account-confirm"
        type="password"
        bind:value={confirm}
        autocomplete="new-password"
        required
        class="max-w-sm rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
      />
      {#if mismatch}
        <span class="text-caption text-danger">{m.auth_passwords_differ()}</span>
      {/if}
    </div>
    {#if passwordError}
      <p class="text-caption text-danger" role="alert">{passwordError}</p>
    {/if}
    <div>
      <Button type="submit" disabled={savingPassword || next.length < 8 || mismatch || (viaSession && !current)}>
        {T && T.savePassword}
      </Button>
    </div>
  </form>
</div>
