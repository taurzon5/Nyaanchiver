<script lang="ts">
  // The sign-in page (decisions/234): shown instead of the app while this browser isn't signed in.
  // The session is an HttpOnly cookie the daemon sets; nothing is kept in the page.
  import { KeyRound } from "@lucide/svelte";
  import Button from "../ui/Button.svelte";
  import { ApiError } from "../../lib/api/client.js";
  import { signIn } from "../../lib/api/auth.js";
  import { setAuthStatus } from "../../lib/stores/auth.js";
  import * as m from "../../lib/i18n/messages.js";
  import { locale } from "../../lib/stores/locale.js";

  $: T = $locale && {
    title: m.auth_signin_title(),
    subtitle: m.auth_signin_subtitle(),
    username: m.auth_username(),
    password: m.auth_password(),
    button: m.auth_signin_button(),
  };

  let username = "";
  let password = "";
  let busy = false;
  let error = "";

  async function submit() {
    if (busy) return;
    busy = true;
    error = "";
    try {
      setAuthStatus(await signIn(username, password));
    } catch (e) {
      password = "";
      if (e instanceof ApiError && e.code === "INVALID_CREDENTIALS") {
        error = m.auth_signin_failed();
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
    class="flex w-full max-w-sm flex-col gap-4 rounded-card border border-default bg-card p-6"
    on:submit|preventDefault={submit}
    data-testid="signin-form"
  >
    <div class="flex flex-col items-center gap-2 text-center">
      <KeyRound class="h-8 w-8 text-accent" aria-hidden="true" />
      <h1 class="text-screen-title text-heading">{T && T.title}</h1>
      <p class="text-caption text-subtle">{T && T.subtitle}</p>
    </div>

    <label class="flex flex-col gap-1.5">
      <span class="text-copy font-semibold text-heading">{T && T.username}</span>
      <!-- svelte-ignore a11y_autofocus -->
      <input
        bind:value={username}
        name="username"
        autocomplete="username"
        autocapitalize="none"
        spellcheck="false"
        required
        autofocus
        class="rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
      />
    </label>

    <label class="flex flex-col gap-1.5">
      <span class="text-copy font-semibold text-heading">{T && T.password}</span>
      <input
        type="password"
        bind:value={password}
        name="password"
        autocomplete="current-password"
        required
        class="rounded-field border border-default bg-control px-3 py-2 text-copy text-heading outline-hidden focus:border-accent"
      />
    </label>

    {#if error}
      <p class="text-caption text-danger" role="alert">{error}</p>
    {/if}

    <Button variant="solid" type="submit" disabled={busy || !username || !password}>{T && T.button}</Button>
  </form>
</div>
