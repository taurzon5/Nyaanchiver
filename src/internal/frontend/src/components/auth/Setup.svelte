<script lang="ts">
  // Making the login account, once (decisions/234). From another machine (or through Docker) the
  // daemon asks for the setup code it printed in its log, so a stranger on the network can't make
  // the account first.
  import { KeyRound } from "@lucide/svelte";
  import Button from "../ui/Button.svelte";
  import { ApiError } from "../../lib/api/client.js";
  import { setupAccount } from "../../lib/api/auth.js";
  import { refreshAuth, setAuthStatus } from "../../lib/stores/auth.js";
  import * as m from "../../lib/i18n/messages.js";
  import { locale } from "../../lib/stores/locale.js";

  export let codeRequired = false;

  $: T = $locale && {
    title: m.auth_setup_title(),
    subtitle: m.auth_setup_subtitle(),
    username: m.auth_username(),
    password: m.auth_password(),
    confirm: m.auth_password_confirm(),
    hint: m.auth_password_hint(),
    code: m.auth_setup_code(),
    codeHint: m.auth_setup_code_hint(),
    button: m.auth_setup_button(),
  };

  let username = "";
  let password = "";
  let confirm = "";
  let code = "";
  let busy = false;
  let error = "";

  $: mismatch = confirm !== "" && password !== confirm;

  async function submit() {
    if (busy) return;
    if (password !== confirm) {
      error = m.auth_passwords_differ();
      return;
    }
    busy = true;
    error = "";
    try {
      setAuthStatus(await setupAccount(username, password, codeRequired ? code : undefined));
    } catch (e) {
      if (e instanceof ApiError && e.code === "ACCOUNT_EXISTS") {
        await refreshAuth();
      } else if (e instanceof ApiError && e.code === "INVALID_SETUP_CODE") {
        error = m.auth_setup_code_wrong();
      } else if (e instanceof ApiError && e.code === "TOO_MANY_ATTEMPTS") {
        const wait = (e as ApiError & { retryAfter?: number }).retryAfter ?? 30;
        error = m.auth_too_many({ seconds: String(wait) });
      } else if (e instanceof ApiError) {
        error = m.auth_error_generic({ message: e.message });
      } else {
        error = m.auth_unreachable();
      }
    } finally {
      busy = false;
    }
  }
</script>

<div class="flex min-h-screen items-center justify-center bg-window px-4 text-body">
  <form
    class="flex w-full max-w-md flex-col gap-4 rounded-card border border-default bg-card p-6"
    on:submit|preventDefault={submit}
    data-testid="setup-form"
  >
    <div class="flex flex-col items-center gap-2 text-center">
      <KeyRound class="h-8 w-8 text-accent" aria-hidden="true" />
      <h1 class="text-screen-title text-heading">{T && T.title}</h1>
      <p class="text-caption text-subtle">{T && T.subtitle}</p>
    </div>

    {#if codeRequired}
      <div class="flex flex-col gap-1.5">
        <label for="setup-code" class="text-copy font-semibold text-heading">{T && T.code}</label>
        <input
          id="setup-code"
          aria-describedby="setup-code-hint"
          bind:value={code}
          name="setup-code"
          autocomplete="one-time-code"
          autocapitalize="characters"
          spellcheck="false"
          placeholder="XXXX-XXXX"
          required
          class="rounded-field border border-default bg-control px-3 py-2 font-mono text-copy text-heading outline-hidden focus:border-accent"
        />
        <span id="setup-code-hint" class="text-caption text-subtle">{T && T.codeHint}</span>
      </div>
    {/if}

    <label class="flex flex-col gap-1.5">
      <span class="text-copy font-semibold text-heading">{T && T.username}</span>
      <input
        bind:value={username}
        name="username"
        autocomplete="username"
        autocapitalize="none"
        spellcheck="false"
        maxlength="64"
        required
        class="rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
      />
    </label>

    <div class="flex flex-col gap-1.5">
      <label for="setup-password" class="text-copy font-semibold text-heading">{T && T.password}</label>
      <input
        id="setup-password"
        aria-describedby="setup-password-hint"
        type="password"
        bind:value={password}
        name="new-password"
        autocomplete="new-password"
        minlength="8"
        maxlength="256"
        required
        class="rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
      />
      <span id="setup-password-hint" class="text-caption text-subtle">{T && T.hint}</span>
    </div>

    <div class="flex flex-col gap-1.5">
      <label for="setup-confirm" class="text-copy font-semibold text-heading">{T && T.confirm}</label>
      <input
        id="setup-confirm"
        type="password"
        bind:value={confirm}
        name="confirm-password"
        autocomplete="new-password"
        required
        class="rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
      />
      {#if mismatch}
        <span class="text-caption text-danger">{m.auth_passwords_differ()}</span>
      {/if}
    </div>

    {#if error}
      <p class="text-caption text-danger" role="alert">{error}</p>
    {/if}

    <Button variant="solid" type="submit" disabled={busy || !username || password.length < 8 || mismatch || (codeRequired && !code)}>
      {T && T.button}
    </Button>
  </form>
</div>
