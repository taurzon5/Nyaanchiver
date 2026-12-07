# 186. The app's Firefox gets its extensions through its own profile, never a policies.json

**Location:** `internal/browser/profile.go` — `userJS`, `writeProfile`, `ensureUBlock`,
`buildGatherAddon`, `writeIfChanged`; `internal/browser/addon/` (the gathering add-on). Pinned by
`TestEnsureUBlock_DownloadsOnceAndChecks`, `TestEnsureUBlock_RefusesAMismatch`,
`TestBuildGatherAddon` (`internal/browser/profile_test.go`).

**What it looks like:** a hand-made install of uBlock Origin — the app asks AMO's API, downloads the
`.xpi`, checks a sha256 and drops it in `<profile>/extensions/` — where Firefox's documented way is
an enterprise `policies.json` with `ExtensionSettings` and `force_installed`. And a `user.js` that
turns signature checking off.

**Why it's right:**

- **A `policies.json` is system-wide.** Firefox reads it from `/etc/firefox/policies/` or its
  install folder, for every profile of every user. In the LXC and the Docker image this Firefox is
  the only one, but on a desktop install it would push uBlock and the gathering add-on into the
  user's own everyday Firefox, which would then send everything the user browses to the app. A
  profile is the app's alone (step 3 of
  [the spec](../../superpowers/specs/2026-11-27-in-app-browser-design.md), chosen by the user).
- **Measured on 2026-11-27** (Firefox ESR 153): an `.xpi` named after the add-on id in
  `extensions/`, with `extensions.autoDisableScopes` 0, comes up active (`location: app-profile`);
  a new or replaced file in an existing profile is seen only with `extensions.startupScanScopes` 1.
  Once installed, Firefox updates uBlock Origin from AMO itself.
- **The gathering add-on is unsigned.** Firefox ESR loads it with `xpinstall.signatures.required`
  false; regular Firefox ignores that pref, which is why the status reports `firefox_esr` and the
  installs use `firefox-esr`. It is rebuilt at every start (its `config.js` carries the app's
  address) with fixed zip timestamps, and written only when the bytes changed, so an unchanged
  add-on isn't reinstalled at every start.
- **The sha256 comes from AMO's API**, fetched over HTTPS next to the file URL: a truncated or
  swapped download is refused, and the next start tries again.

**Don't "fix" by:**
- Writing a `policies.json` from the installer or the image "because it's the official way": the
  desktop case breaks, and LXC and Docker would need a second mechanism for no gain.
- Turning signature checking back on: the gathering add-on stops loading.
- Writing the add-on's `.xpi` at every start unconditionally, or with the current time in the zip:
  Firefox reinstalls an add-on whose file changed.

**Amendment (see [#234](234-the-app-has-one-login-account-in-authjson-signed.md)):** `config.js` also carries the add-on's token (`APP_TOKEN`),
made once by `Manager.AddonToken` and kept in `<data>/browser/addon-token`. The add-on's bytes stay
the same from one start to the next only because the token does: don't "fix" by making a token at
each start, which rewrites the add-on every time.
