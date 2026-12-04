# 103. Log redaction is by key, and a test forces every new key to be classified

**The rule:** the bundle's log lines are JSON, and each field is redacted by its **key** through
`keyClasses` in `diagnostics/redact.go`: `keep`, `drop` (`remote_addr`), `pseudonymize` (account
names → `user1`, `user2`…, stable within one report) or `title` (anime names, torrent names, paths,
ids → `<title-N>` when the user unticks "include titles"). Free text — `message`, `error` and kept
strings — then goes through the text scrubber: webhook URLs and header values anywhere →
`<webhook-N>`, the home dir → `~`, URLs to hosts outside the allowlist → `<url>`, known usernames →
`userN`. `"HTTP request"` lines are dropped whole (they carry the LAN IPs of whoever opened the UI).

- **Why by key and not by regex over the text.** A title has no shape a regex can find; the key is
  the only reliable signal of what a value is. The text scrubber only catches what does have a shape
  (URLs, the configured webhooks, the configured usernames, the home path).
- **A key missing from the table is treated as a `title`** — the strictest class that still keeps
  the line readable. That's the runtime safety net; the real guard is the test.
- **`keys_test.go` (`TestEveryLogKeyIsClassified`)** greps every non-test `.go` file under `src/`
  (minus `src/tests`) for zerolog field calls with a literal key (`.Str("anime", …)`, `.Int(…)`,
  `.Interface(…)`…) and fails listing each key `keyClasses` doesn't have. A new log field can't
  reach a report without someone deciding what it is.

**Amendment (see [#222](222-the-log-level-is-a-config-field-applied-while-the.md)):** the report
still drops `"HTTP request"` lines whole. The **log export** keeps them (`anyLogLine`), because their
`request_id` is how a failing request is found: the address goes by key there too (`remote_addr` is
`drop`) and the path is a `title`. The logs of what runs beside the daemon (qBittorrent, Firefox,
KasmVNC, the journal) have no keys, so they go through `scrubFreeText`: the text scrubber plus IP
addresses → `<ip>` and the hostname → `<host>`. They are left out of both the report and the export
when titles are hidden. The daemon's own `message` and `error` strings get no IP masking: only
`scrub`, as before.

**Cost accepted:** a key built at runtime (not a string literal) escapes the test and falls back to
`title`. None exists today.

**Don't "fix" by:** defaulting unknown keys to `keep`, replacing the table with a regex over the
whole line, or silencing the test by adding a key as `keep` without checking what it carries.
Nor by making the export drop request lines again, or by scrubbing a side log with `scrub` alone.
