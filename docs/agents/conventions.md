# Coding Conventions

## Error Handling

Wrap errors with `fmt.Errorf("failed to <action>: %w", err)`. Use `%w` (not `%v`) so callers can use `errors.Is`/`errors.As`.

```go
config, err := m.fs.ReadFile(m.configPath)
if err != nil {
    return nil, fmt.Errorf("failed to read config file: %w", err)
}
```

Domain/validation errors (no underlying error to wrap):

```go
return fmt.Errorf("episode %d not found for anime %d", episodeNumber, animeId)
```

Logging errors (zerolog chain):

```go
logger.Logger.Error().Err(err).Msg("Failed to add torrent")
logger.Logger.Error().Err(err).Stack().Msg("Critical failure")  // .Stack() for serious errors
```

**Sentinel errors when a caller decides on the cause.** A package-level `var ErrX = errors.New(…)`
(`errX` when only its own package branches on it) is right when some caller acts on that cause
with `errors.Is`: the API maps it to a status and a stable error code
(`daemon.ErrInsufficientDiskSpace` → 409 `INSUFFICIENT_DISK_SPACE` in `JSONDownloadError`), a
check's abort cause becomes the pass error code (`errCause*` → `passErrorCode`), a check or a worker
stops, waits or skips on it (`files.ErrLibraryMissing`, `torrents.Err*`). Wrap it with `%w` where
the details are known, so the message still says what and where:

```go
return fmt.Errorf("%w: %s (is its drive mounted?)", ErrLibraryMissing, dir)
```

When the caller needs data and not only the cause, an error type read with `errors.As`
(`*files.UnreadableConfigError`, its file, line and column). An error nobody branches on stays a
plain `fmt.Errorf`: no sentinel "in case". Never decide on the message text
(`strings.Contains(err.Error(), …)`): rewording the message would quietly change the behavior; add a
sentinel instead.

## HTTP Handler Pattern

Handlers are closures over `*Server`:

```go
func handleFeature(server *Server) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        // method dispatch
        switch r.Method {
        case http.MethodGet:
            handleGetFeature(server)(w, r)
        case http.MethodPost:
            handleCreateFeature(server)(w, r)
        default:
            JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
        }
    }
}
```

Path params via Go 1.22+ `r.PathValue`:

```go
id, err := strconv.Atoi(r.PathValue("id"))
if err != nil || id <= 0 {
    JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid anime ID")
    return
}
```

Responses — always use shared helpers from `responses.go`:

```go
JSONSuccess(w, http.StatusOK, data)
JSONError(w, http.StatusBadRequest, "ERROR_CODE", "Human message")
JSONInternalError(w, err)
```

All API responses follow envelope `{success, data, error}`.

## Import Order

Internal packages first, then stdlib, then third-party:

```go
import (
    "github.com/taurzon5/Nyaanchiver/src/internal/daemon"
    "github.com/taurzon5/Nyaanchiver/src/internal/files"
    "github.com/taurzon5/Nyaanchiver/src/internal/logger"

    "encoding/json"
    "net/http"
    "strconv"

    "github.com/PuerkitoBio/goquery"
)
```

## File & Function Naming

| What | Convention | Example |
|------|-----------|---------|
| API endpoint files | `endpoint_<area>.go` | `endpoint_config.go`, `endpoint_episode_actions.go` |
| API endpoint tests | `endpoint_<area>_test.go` | `endpoint_config_test.go` |
| Handler functions | `handle` + resource/action | `handleConfig`, `handleDownloadEpisode` |
| JSON tags | snake_case | `json:"completed_anime_path"` |
| Go types | PascalCase | `EpisodeStruct`, `QBitBackend` |

## Readability

**Names explain.** Functions and variables are named so the reader knows what they are without
opening the body. No `tmp`, `data`, `x`, `doStuff`. If a name needs a comment to be understood,
the name is wrong — rename it, do not add the comment.

**A large inline condition or expression becomes a variable.** When an `if` (or any expression)
joins several checks, the variable name is the explanation:

```go
// bad
if ep.Number > anime.Progress && !ep.Downloaded && ep.Number <= anime.EpisodeCount {

// good
isPendingEpisode := ep.Number > anime.Progress && !ep.Downloaded && ep.Number <= anime.EpisodeCount
if isPendingEpisode {
```

**A block that grew a new responsibility becomes a function.** When a stretch of code starts
doing *something else* inside the function, extract it and name that thing. The trigger is the
change of responsibility, not the line count — do not split a cohesive function just because it
got long.

## Comments

Do not write a comment that explains **what** the code does — only **why** it exists that way,
and only when the names of the variables and functions do not already make it obvious. A comment
found outside that rule: delete it.

**Non-obvious decision → a file in `decisions/` + a pointer in the code.** If a later reader would ask
"why this, when the obvious way is the other one?", add an entry to [decisions/](decisions/index.md)
(with the [record-decision skill](../../.claude/skills/record-decision/SKILL.md))
and point to it from the relevant stretch, by number:

```go
// Converts saved AnimeIDs from list-entry ids to media ids (decisions/043).
```

The format used in the repo is `decisions/NNN` (three digits, the number in the filename) — keep it,
that is what `grep` finds and what `ls docs/agents/decisions/NNN-*` opens.

## Messages With a Count (i18n)

A message that prints a count whose noun changes with it ("1 episode" / "2 episodes") is written
as variants in `messages/en.json`, never as `episode(s)`:

```json
"add_toast_added": [{
  "declarations": ["input count"],
  "selectors": ["count"],
  "match": { "count=1": "{count} episode queued", "count=*": "{count} episodes queued" }
}]
```

Exact match on `1`, **not** `local countPlural = count: plural`: it reads the same in English and
doesn't depend on a locale's plural rules. With two counts, one selector each
(`"candidates=1, seeders=*"`). A count whose text doesn't change keeps a plain string ("{count}
watched"). The UI is English only (decisions/156). Pinned by `tests/unit/plurals.test.ts`.

## Dual FileManagerInterface

`FileManagerInterface` is declared **twice** — in `api/server.go` and `daemon/helpers.go`. Both must be kept in sync. When adding a new method to `files.FileManager`, update **both** interfaces.

## Changing One Anime's Settings

Change an anime's `AnimeSettings` with `UpdateAnimeSettings(id, change)`, the only method that
writes one anime's settings. There is no `SaveAnimeSettings`: a load, then a save of the whole
struct, let a blacklist, an alias and a settings save that overlap undo each other, since each
wrote back the struct it read. It went when its last caller did: the anime-id migration now copies
the settings inside `RekeyAnimeIDs`, in the same save as the records (decisions/263). `change` runs
under the file manager's lock and returns false to write nothing. Keep slow work (qBittorrent
calls) outside it.

## CLI stays at parity with the API

A new API endpoint, or a web-app action that hits the API, ships with its CLI command in the
**same change**. The CLI is how an agent (and a human who does not open the web UI) drives the
daemon — leaving a verb only on the screen means the agent cannot do it.
`--yes` is a CLI gate; the API keeps its query defaults
([decisions/104](decisions/104-yes-is-a-cli-gate-the-api-keeps-its-query-defaults.md)).

Does not apply to frontend-only work: layout, i18n, presets that live in the frontend, WebSocket.
The in-app browser's endpoints (`/api/v1/browser…`) have no CLI commands for now, by the user's
choice ([decisions/185](decisions/185-the-in-app-browsers-endpoints-have-no-cli-commands.md)).
A new `config.json` field is already settable through `config set` (passthrough of every JSON
key); no new command.

## Adding a New API Endpoint — Checklist

1. Create handler in `endpoint_<feature>.go` (or extend existing file)
   - Closure over `*Server`
   - Method dispatch with `switch r.Method`
   - Validate input, respond with `JSONSuccess`/`JSONError`/`JSONInternalError`
2. Register route in `SetupRoutes()` in `server.go`
   - `apiMux.HandleFunc("/api/v1/...", handleFeature(s))`
   - It is behind the login and the origin check by itself (`guard`). A route that must answer
     without a sign-in goes in `openPaths` (`api/auth.go`), and that is a change to
     [decisions/234](decisions/234-the-app-has-one-login-account-in-authjson-signed.md)
3. If handler needs new `FileManager` method:
   - Add method to `files.FileManager`
   - Update `FileManagerInterface` in **both** `api/server.go` and `daemon/helpers.go`
4. CLI, in the same change:
   - method on `api.Client` (`src/internal/api/client.go`)
   - nested command under the matching resource in `src/cmd/cli/` (`animes …`, `torrents …`)
   - `--help` text (`Usage`, `ArgsUsage`, flags, defaults). Destructive actions take `--yes`.
     A flag of a type the CLI doesn't use yet goes in `keepV2Behavior`'s type switch in
     `src/cmd/cli/help.go`, or every CLI run panics ([decisions/217](decisions/217-the-cli-runs-on-urfavecli-v3-but-keeps-v2s-help.md))
   - `docs/guides/cli.md`
5. Write tests in `endpoint_<feature>_test.go` (and the CLI/client tests for the new command)
6. Run tests: `go test ./...`
7. Update `docs/agents/architecture.md` API table — it is the **only** endpoint doc since Swagger
   left the binary

## Adding a New Config Field — Checklist

1. Add field to `Config` struct in `filemanager.go` with `json:"snake_case"` tag
2. Set default in `DefaultConfig()` if needed
3. Add validation in `handleUpdateConfig()` in `endpoint_config.go` if needed
4. Update `docs/agents/config.md`
5. Update frontend config form (`src/internal/frontend/src/routes/Config.svelte`): the input, and
   the field in `CONFIG_DEFAULTS` with `DefaultConfig()`'s value. A loaded config without the field
   takes it from there before the unsaved-changes snapshot, or its input would fill it in and the
   page would read as edited
6. CLI: no new command. `config set` already accepts every JSON key; `config get` lists them
7. Run tests: `go test ./...`
