# 143. The qBittorrent password and API key come back from GET /config as a placeholder, and a PUT that sends the placeholder keeps them

**Location:** `internal/files/filemanager.go` — `SecretPlaceholder`, `Config.MaskSecrets`,
`Config.KeepSecrets`; `internal/api/endpoint_config.go` — `handleGetConfig`, the start of
`handleUpdateConfig`; `internal/api/endpoint_torrent_client.go` (the connection test takes the
saved secret the same way); `frontend/src/lib/api/client.ts` — `SECRET_PLACEHOLDER`;
`internal/diagnostics/bundle.go` — `redactConfig`. Pinned by
`TestGetConfig_MasksQBittorrentSecrets`, `TestUpdateConfig_PlaceholderKeepsTheSavedSecret`,
`TestTorrentClientTest` and `TestBuildRedactsTheQBittorrentCredentials`.

**What it looks like:** `GET /config` returns everything else as it is on disk, webhook URLs and
headers included, but `qbittorrent_password` and `qbittorrent_api_key` come back as `"__saved__"`.
And a `PUT /config` carrying `"__saved__"` doesn't save that string: it keeps what was saved.

**The placeholder only works for the saved address.** `KeepSecrets` refuses
(`ErrSecretNeedsRetyping`, HTTP 400) when the request's `qbittorrent_url` differs from the saved one
(ignoring a trailing slash and case): changing the address means typing the password and key again.
Otherwise anyone who reaches the web UI could point the address — or the connection test — at
their own server and receive the saved password. Pinned by
`TestUpdateConfig_PlaceholderWithAnotherAddressIsRefused` and
`TestTorrentClientTest_NeverSendsTheSavedPasswordToAnotherAddress`.

**Why it's right:** the password and key unlock a client that can download and delete anything on
the machine, and `GET /config` answers anyone who reaches the web UI. Not sending them out is the
point. But the Settings page and `config set` save the whole config object: without the placeholder, every
save made without retyping the password would erase it. Sending the placeholder back unchanged is
how both keep it, and typing a new value (or clearing the field) still changes it.

Webhook secrets are not masked: the Notifications page edits them in place, and they unlock only a
notification. A bug report redacts all of them anyway.

**Amendment (2026-11-27):** `config set` doesn't print these keys back either: the CLI's
`configSetSummary` (`cmd/cli/config.go`) reads `files.SecretConfigKeys`, the list of what
`MaskSecrets` masks, and says "value not shown". `TestSecretConfigKeysMatchMaskSecrets` fills every
string field of `Config` and checks the list names exactly what `MaskSecrets` hides, so a new
secret added to `MaskSecrets` without the list fails; `TestConfigSetSummary_HidesSecrets` pins the
CLI side. A new secret goes in both.

**Don't "fix" by:** reusing the saved secret for a changed address "so the user doesn't have to retype it"; returning the real password from `GET /config` "because the UI needs it"; saving
the placeholder literally; masking in the frontend only; dropping `KeepSecrets` from the connection
test (testing unsaved settings would then always fail with the saved password).

**Amendment (see [#147](147-episodes-already-in-shoko-leave-the-list-both.md)):** the same rule covers a third secret, `shoko_api_key`, the key
Shoko returns at sign-in. `MaskSecrets` masks it, and `KeepSecrets` keeps it only for the same
`shoko_url`; another address gets `ErrShokoNeedsSignIn`, since the password isn't kept and can't
be retyped, so the user signs in again. An emptied `shoko_url` is the one exception: it signs out,
and the saved key is cleared with it, with no error (no secret leaves the app that way). Bug reports redact it (`diagnostics/bundle.go`). Pinned by
`TestShokoKeyIsMaskedAndKeptOnlyForTheSameAddress` and `TestBuildRedactsTheQBittorrentCredentials`.

**Amendment (see [#159](159-direct-is-the-default-library-mode-and-an-empty.md), 2026-11-27):** an empty `qbittorrent_url` means qBittorrent's
default address (`files.DefaultQBittorrentURL`, `http://127.0.0.1:8080`): `LoadConfigs` reads it
so, and `PUT /config` and the connection test (when a form is sent) fill it in **before**
`KeepSecrets`. The comparison above then sees the same address on both sides, and a form with the
field left empty keeps the saved password of a config saved with the default. Filled in after, it
would compare `""` with the default and refuse every such save.

**Amendment (in-app browser, [#187](187-kasmvnc-is-reached-through-the-apps-proxy-which.md)):** a
fourth secret, `browser_password`, the user's own KasmVNC password. `MaskSecrets` masks it and bug
reports redact it, but `KeepSecrets` keeps it with **no address check**: the address rule exists so
the saved secret is never sent to a server someone else picked, and this password is never sent
anywhere — the app's own proxy hands it to its own child process on 127.0.0.1. Whoever can reach
`PUT /config` can already open the browser through the app's page. Pinned by
`TestBrowserPasswordKeptBehindThePlaceholder` and `TestBuildRedactsTheQBittorrentCredentials`.

**Amendment (see [#223](223-an-address-typed-without-a-scheme-gets-http-when.md)):** `PUT /config` and the connection test also put a missing
scheme on the qBittorrent address before `KeepSecrets`, so `192.168.1.5:8080` and the saved
`http://192.168.1.5:8080` are the same address and the masked password is kept.

**Amendment (see [#261](261-backups-are-one-zip-of-configjson-authjson-and.md)):** a backup's download (`GET /backups/{name}/download`) sends
config.json unmasked, and auth.json: a backup that hid the secrets couldn't restore the app. It is
behind the login, and it is the one route that sends them out.
