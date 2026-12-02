# 199. A list made in the app is its sources plus the anime picked one by one minus its exceptions, read from what the check fetched

**Location:** `internal/files/lists.go` — `AnimeList`, `ListSource` (`Validate`), `ListStore`
(`lists.json`), `ListID`; `internal/daemon/lists.go` — `listMembership` (`passMembership`),
`listScope`, `listHolds`, `ListMembers`, `ListsOf`; `internal/daemon/verification.go` — `searchAnilist` records
each account's status and custom-list membership, `customListExtras` returns the members with their
lists; `internal/api/endpoint_lists.go`; `src/cmd/cli/lists.go`; the web UI's `routes/Lists.svelte`.
Tests: `TestListSource_Validate`, `TestListStore_SavesAndIDsStayOnRename`,
`TestListMembers_SourcesPickedAndExceptions`, `TestListsOf_InTheListsOrder`,
`TestListMembership_FailedCustomReadKeepsThePreviousAnswer`,
`TestLists_CreateSaveAndDelete`, `TestListsCommandsHitTheirEndpoints`, the Lists component and smoke
tests.

**What it looks like:**
- lists live in `lists.json`, when they look like settings;
- a source naming an account's Planning list holds nothing on an install whose download statuses
  are Watching and Rewatching, though the account has anime there;
- a list's anime are what the **last check** read, kept in memory: right after a restart, before the
  first check, a status or custom-list source holds nothing;
- an exception beats an anime picked one by one in the same list.

**Why it's right:** the release-filters spec (2026-11-23, §3, decided row 8) and the procurement spec,
step 5: filters live on lists made in the app, "anime picked one by one, AniList/MAL lists, custom
lists", independent of the download queues. The user chose on 2026-11-29: their own `lists.json`
(and `filters.json` for slice 4), sources per **account and status** plus custom lists, added by
hand, picked one by one, exceptions; a download queue is not a source; an anime in no list a filter
uses downloads as today.

- **Their own store**, for the queues' reason (#164): `PUT /config` replaces the whole config with
  what a Settings tab loaded, so a list made in another tab would be lost. A list keeps the id made
  from its first name (`ListID`), so the filters that name it survive a rename.
- **No fetch of its own.** A list resolves against what `searchAnilist` already read: each account's
  entries by list status, its custom-list flags (`GetCustomListsMap`) and the download custom lists'
  members (`GetCustomListMembers`), recorded per account (`passMembership.record`). Fetching the
  other statuses only to resolve a list would spend AniList's budget (#065) on anime the app never
  downloads, which is also why a source only brings what the app downloads at all (the spec's own
  rule). The page says so beside a source whose status is not in `download_statuses`.
- **Kept like `passLists`, and stricter.** An account whose fetch failed keeps its previous answer:
  a list that suddenly holds nothing would turn a filter's anime back into unfiltered ones for one
  check. A custom-list read that fails while the main fetch answers (`GetCustomListsMap` nil, or
  `customListExtras` not `read`) keeps the account's previous custom-list membership too, where the
  webhooks' `passLists` can afford to be fail-open (#126, #162). An account removed from the config
  stops counting at once (`listScope`, #126's rule), though its last answer stays in memory.
- **Exceptions win** over the sources and over a pick: "anime the list leaves out even when a source
  brings them", and an anime both picked and excepted is a contradiction the user resolves by
  removing one.
- **Saved whole.** `PUT /lists/{id}` replaces the list; the page and the CLI read it first. A list is
  edited from one place at a time; the merge semantics of the rankings (#161) aren't worth it here.

**Don't "fix" by:**
- Moving the lists into `config.json`: a Settings save from an older tab deletes them.
- Fetching every list status of every account to resolve a source.
- Persisting the membership or recomputing it from scratch when a fetch fails.
- Making a download queue a list source: the user decided lists and queues are independent.

**Amendment (see [#200](200-a-release-is-taken-by-the-highest-priority-filter.md)):** a deleted list leaves every filter that named it (`DropListFromFilters`).
