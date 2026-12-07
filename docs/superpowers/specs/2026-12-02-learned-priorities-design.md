# Learned priorities: order the Priorities lists from the releases picked in the in-app browser

Decided with the user on 2026-12-02. Not built. Builds on the
[in-app browser](2026-11-27-in-app-browser-design.md) (the gathering add-on and the Gathered list)
and the ranking in `src/internal/nyaa/priorities.go` (`config.json`'s `priorities` and each download
queue's own).

## The goal

The ranking decides which release the daemon downloads: uncensored, then the resolution list, then
the source family list, then that family's criteria (sources, codecs, fansubs, audio)
([decisions/195](../../agents/decisions/195-a-release-is-ranked-by-uncensored-then-resolution.md)).
Today the user orders those lists by hand on the Priorities page. When they pick releases by hand in
the in-app browser, those picks say what they prefer. This feature reads the picks and **proposes
an order for the Priorities lists**, for the user to accept or not.

## Today

The gathering add-on (`src/internal/browser/addon/content.js`) runs on every `http`/`https` page of
the app's Firefox and posts the full page URL, its title, every link with its text, a Nyaa page's
release rows and a clicked magnet. The Gathered list (`browser.Store`, the `gathered` table) keeps
that for 30 days. Nothing reads it beyond the list and "Send to anime…".

## Decided

- **What it learns from: any download click.** A magnet clicked in the browser, a `.torrent` link
  clicked in the browser, and a release sent to an anime from the Gathered list or the magnet
  prompt. A release shown and not picked teaches nothing.
- **What it does with it: proposes priority orders.** Per download queue, a proposed order for the
  lists of the Priorities page, shown on that page, applied only when the user saves it. A habits
  page shows what the proposals stand on. It never changes the ranking by itself.
- **Privacy: release facts only.** The store keeps the few parsed fields the ranking uses and
  nothing about the browsing around them: no URL, page, title, link text, magnet, tracker, info
  hash or exact time. The Gathered list stays as it is (cleaning it, or stripping inside the add-on,
  was offered and not taken).
- **Sharing: exportable, encrypted.** What was learned can be exported to a file encrypted with a
  passphrase and imported on another install. Otherwise it never leaves the machine.

## Design

### 1. The option

A setting, `browser_learn_priorities` in `config.json`, **off by default**: nothing is recorded
until the user turns it on (Config, the in-app browser section, with one line on what is kept).
Turning it off stops recording and keeps what was learned; Reset on the habits page deletes it.
`browser_learn_priorities_days` (default 365, 0 = forever) drops picks older than that.

### 2. The signals

| Signal | Where it comes from today | Change |
|---|---|---|
| Magnet clicked | `ClickPost` in `POST /api/v1/browser/pages` | none |
| `.torrent` clicked | not caught | the add-on's click listener also takes `a[href$=".torrent"]` and offers "Send to anime?" as it does for a magnet |
| Sent to an anime | `PATCH /browser/gathered/releases/{id}` with `sent_to` | none |

A release counts **once**: clicked, then sent, is one pick. The once-only check uses
`sha256(local salt + release id)`; the salt is a random value made once and kept in the database,
never exported, so the key can't be turned back into a Nyaa id without the database.

### 3. What a pick keeps — only what the ranking reads

A pick is built by one function from the release's name through `nyaa.ParseRelease` and the
ranking's own readers (`ExtractResolution`, `ExtractCodec`, `ReleaseFamily`), so a learned value is
spelled the way the Priorities lists spell it. The name is thrown away once read. A `LearnedPick`
holds:

| Field | Feeds |
|---|---|
| resolution | `priorities.resolutions` |
| family (`bd`, `web`, `dvd_tv`) | `priorities.families` |
| source (`bd`, `bdrip`, `web-dl`, …) | the family's `sources` |
| video codec | the family's `codecs` |
| group | the family's `fansubs` |
| audio codec | the family's `audio` |
| queue (the download queue's id) | which ranking the pick speaks for |
| week (`2026-W49`) | the age weighting; never the day or hour |

**Not kept:** the name, subtitle and audio languages, size, category, any URL, the page and its
title, link text, the magnet, trackers and passkeys, the info hash, the Nyaa id (except inside the
salted once-only key), the anime itself, seeders, the exact time.

**The queue** is the queue of the anime the release was sent to. A click that wasn't sent is
matched, by the title in its name, against the anime the user already tracks, locally, with no
AniList call; no match → the default queue. Only the queue id is kept, not the anime.

**Sukebei is not recorded.** A pick from a sukebei category is dropped before it is built: what
adult content someone downloads is the most sensitive habit there is, and the uncensored rule is
not something to learn.

A test pins the allow-list: it marshals a `LearnedPick` and fails if its JSON keys differ from the
table above, so a field like a page URL can't be added in passing.

### 4. Storage

Two tables in `state.db`
([decisions/218](../../agents/decisions/218-app-state-lives-in-one-sqlite-database-one-row-per.md)): `learned_picks` (key: the salted once-only
key; body: the `LearnedPick`) and `learned_dismissals` (one row per dismissed move). No JSON file to
import: the feature is new.

### 5. From picks to a proposed order

Per queue, per list: each value gets a weighted count of the picks that state it (half-life 90
days). A value only counts in the list its family owns: an HEVC pick of a BD release speaks for the
BD codecs, not WEB's. A field the name doesn't state counts for nothing — except the family, where
no source is WEB, as the ranking itself reads it (decisions/107).

**A move** is "put A above B": proposed when A sits below B in the current list, A has at least 8
weighted picks, and A has at least twice B's. The proposed order is the current order with every
such move applied, nothing else touched: a value never picked keeps its place, and a value the list
doesn't have (a new fansub group) is proposed as an insertion right above the highest value it beat.

Each move carries its reason in words: **"HEVC above H.264 — you picked HEVC in 31 of the 40 BD
releases that named a codec."**

**Not learned:** the uncensored rule, `criteria_order` (picks show which values won, not which
criterion decided it), the `health` band and `size` (not kept), and the ignore list (a value never
picked is not a value disliked).

**Known bias:** picks alone measure what was chosen, not what was chosen *over* what. SubsPlease is
on almost every page, so it gets picked often even by someone who prefers another group whenever
there is one. The twice-as-many margin and the minimum of 8 dampen it, they don't remove it. The fix
would be learning from the rows passed over next to a pick, which was offered and not taken.

### 6. On the Priorities page

For each queue with at least one proposed move, a "Learned from your picks" panel above its lists:
the moves with their reasons, each with a checkbox, and **Preview**. Preview puts the ticked moves
into the lists as unsaved changes (the page's existing unsaved-changes guard,
[decisions/129](../../agents/decisions/129-unsaved-changes-means-different-from-what-was.md)); the user saves
with the page's own Save, which writes through the existing `PUT /config/priorities` or
`PUT /queues/{id}/priorities`. **Dismiss** on a move keeps it from coming back until the counts
change by half again, or until Reset. A move the user's current order already satisfies disappears
by itself.

### 7. The habits page

A page in the sidebar (`#/habits`), hidden while the option is off and nothing is recorded.

- How many picks, since which week, and what is kept: the table of section 3, in plain words.
- Per queue, per list: the weighted share of each value, next to the list's current order, so the
  user sees why a move is proposed (or why none is).
- Reset (confirms, deletes both tables and the salt), Export, Import.

### 8. Encrypted export

- **What goes out:** the picks with their weeks, each with its queue's **name** (ids differ between
  installs; on import a name with no queue becomes the default queue), and the dismissals. Not the
  salted keys, not the salt, not the Gathered list, not `config.json`, not the Priorities themselves.
- **File:** `nyaanchiver-priorities-<week>.aadpicks`: a magic header and format version, a 16-byte
  random salt, the PBKDF2-SHA256 iteration count (600 000), a 12-byte nonce, then the AES-256-GCM
  ciphertext of the JSON, with the header as associated data. Go's standard library only
  (`crypto/pbkdf2`, `crypto/aes`, `crypto/cipher`): no new dependency.
- **Passphrase:** typed at export and import, at least 12 characters, never stored or logged. The
  CLI reads it from a prompt (or stdin with `--passphrase-stdin`), never from a flag, so it stays
  out of shell history.
- **Import:** Merge or Replace. The file carries a random export id; merging the same export twice
  is refused, so picks aren't counted twice. A wrong passphrase and a damaged file give the same
  error.
- **Caveat:** the app may serve plain HTTP on the LAN (its login,
  [decisions/234](../../agents/decisions/234-the-app-has-one-login-account-in-authjson-signed.md),
  doesn't add TLS); the passphrase crosses that link when typed in the web UI. The page says so;
  the CLI on the same host avoids it.

### 9. API and CLI

| Endpoint | CLI |
|---|---|
| `GET /api/v1/learned-priorities` — picks summary and shares per queue (section 7) | `priorities learned` |
| `GET /api/v1/learned-priorities/proposals?queue=` — the moves and the proposed lists | `priorities learned proposals [--queue <name>]` |
| `POST /api/v1/learned-priorities/proposals/{id}/dismiss` | `priorities learned dismiss <id>` |
| `DELETE /api/v1/learned-priorities` — Reset | `priorities learned reset` |
| `POST /api/v1/learned-priorities/export` — passphrase in the body, the file back | `priorities learned export <file>` |
| `POST /api/v1/learned-priorities/import` — multipart file, passphrase, `mode` | `priorities learned import <file> [--replace]` |

Applying a proposal has no endpoint of its own: the web UI saves the page as always, and the CLI has
`priorities learned apply [--queue <name>] [<id>…]`, which takes the proposed lists and writes them
through the same `PUT` the page uses.

## Build order

1. `LearnedPick`, the allow-list test, the two tables, recording from the three signals (with the
   add-on's `.torrent` click), the setting, Reset. Decision entry: the allow-list, the queue
   instead of the anime, and sukebei.
2. Proposals (section 5) and their API and CLI. Decision entry: the move rule and what is not
   learned.
3. The Priorities page panel and the habits page.
4. Encrypted export and import. Decision entry: the file format and the passphrase rules.

## Chosen without asking — change any of these

- Off by default; 365 days kept.
- Sukebei not recorded.
- The move rule: at least 8 weighted picks and twice the other value's; 90-day half-life.
- `criteria_order`, the ignore list, health and size are not learned.
- A click not sent is matched to a queue through the tracked anime only, else the default queue.
- PBKDF2 at 600 000 iterations rather than scrypt or Argon2, to stay on the standard library.
