# 43. An anime's identity is `Media.Id`; status is a PER-ACCOUNT question (download = OR, deletion = AND)

**Location:** `anilist/anilist.go` (`DedupeByMedia`, `GetAnimeInfo`, `GetListStatusesByMediaIDs`, `GetMediaIDForEntry`), `daemon/verification.go` (`searchAnilist`, `fetchListStatuses`, `deletableMediaIDs`, `allAccountsAgreeOnDelete`), `daemon/migration.go` (`MigrateAnimeIDsToMedia`), `files/filemanager.go` (`RekeyAnimeIDs`, `DropMigrationCopies`), `api/endpoint_animes.go`.

**What it looks like:** three things that look overdone — `GetAnimeInfo` takes the username list and makes one request per account to fetch ONE anime; `DedupeByMedia` warns in the comment that nobody may read the result's `Status`; and the deletion vote needs every account's status of the anime, not just whether it shows up in a delete-status list.

**Why it's right:** `MediaList.Id` is the **entry** id, which is per account — the same anime on two accounts arrives as two entries with different ids and the same `Media.Id`. While the stored `AnimeID` was the entry id, it pointed at **one** of the accounts, and `GET /animes` listed the anime twice: once under the `id:<AnimeID>` key from disk and once by name, because the other account's entry matched nothing known (real bug: "From Old Country Bumpkin to Master Swordsman II", entries 488911345 and 583631757, media 194829). Worse than the duplicate: which entry "won" depended on progress, so the id stored on disk **changed** as the user watched, and status deletion, per-anime settings and the detail screen started looking for an id that half the records did not have.

With `Media.Id` as identity that disappears by construction. What remains is what a unique identity does *not* solve: each account has its own `status` and `progress` for the same media, and collapsing the two into one entry means choosing. The choices are deliberately asymmetric, because the errors do not cost the same:

- **`progress`: the LOWEST among the accounts** (`DedupeByMedia`). An episode is only "watched" when every account has seen it; erring high deletes an episode someone has not watched yet.
- **Download: OR** — ONE account having the anime in a download status is enough. That already falls out of the union of lists in `searchAnilist`, since each fetch is filtered by `status_in` on the server.
- **Deletion: AND** — EVERY account that has the anime must have it in some deletion status, and they need not be the same (`DROPPED` on one and `COMPLETED` on another deletes). An account that **does not track** the anime does not vote; one that has it in a neutral status (`PLANNING`) **vetoes**. Distinguishing those two cases is why the pass asks each account for its status of every anime **with an episode on disk** (`fetchListStatuses`, one `mediaId_in` per 50): a delete-status list only brings the deletable ones, so "it did not come back in the list" is ambiguous. **Amendment (see [#130](130-status-deletion-asks-anilist-only-about-the-animes.md)):** this used to be the whole delete-status lists plus a `GetMediaListStatus` tie-break per account that didn't list a candidate; that blew the rate limit every pass, and the per-on-disk query answers both at once.

Direct consequence: **nobody may read the `Status` of the dedup winner** — it belongs to an arbitrary account. Who answers about status is `deletableMediaIDs`.

**Migration:** `MigrateAnimeIDsToMedia` resolves each old `anime_id` via `GetMediaIDForEntry` and rewrites `downloaded_episodes` and `anime_settings`, marking `anime_ids_are_media_ids` on the config. It runs at boot **and** at the top of the verification pass, and the pass **aborts** until it has run: with ids in the old format nothing on disk matches AniList, and a pass in that state would re-download the entire library. It only writes after resolving everything, so a network failure in the middle does not leave half converted. Entries that no longer exist on AniList (404) keep the old id and are only logged — the episodes stay on disk. The episode records are **moved** to the media id in one save (`FileManager.RekeyAnimeIDs`, which also copies the settings and marks the migration done, [#263](263-the-anime-id-migration-is-marked-done-in-statedb.md)), never upserted: the anime id is part of a record's key, so an upsert under the media id left the entry-id record beside it, and the first pass deleted that one with its library file while the moved one still said the episode was there (reproduced 2026-12-07 for installs from v2.1.0 or earlier).

**Amendment (2026-11-26, see [#162](162-a-download-custom-list-brings-its-anime-whatever.md)):** an anime in an account's download custom list joins the download side whatever its list status, and it vetoes status deletion like an account holding it in a neutral status (`withoutCustomListed`, after `deletableMediaIDs`); with the lists unreadable, status deletion waits.

**Don't "fix" by:** deduplicating by name (two distinct animes can share an English title, and the name of a record that only came from `episodes.json` does not come from AniList); taking `media { id }` out of `GetFrontendAnimeList`/`GetAllCurrentAnime` for "complexity" (it is a scalar, and without it the dedup key is `0` — every entry falls into the "no media id" branch and the bug comes back whole, silently); branching on `MediaList.Status` after the dedup (it belongs to a lottery account); swapping the veto for "any account in a deletion status deletes" (one account completing an anime is enough for the episodes to vanish from under whoever is still watching); treating an account whose fetch failed as agreement (would turn a passing AniList failure into a file deletion, which is irreversible); running the migration without the completion mark (the second time it would read media ids as entry ids). Switching the migration back to `UpsertEpisodes` "like every other episode write" (it leaves the entry-id record beside the moved one, and the first pass deletes that one with its library file).

**Amendment (2026-12-07, the review's P26):** an account whose list fetch failed (nothing fresh,
nothing cached) vetoes the **off-list** deletion too, not only the status vote. The pass's anime are
the union of the accounts that answered, so the failed account's anime were missing from it, and
`identifyEpisodesNotInWatching` read their episodes as "not in watching": with
`delete_watched_episodes` on, a passing AniList failure on one account deleted the other account's
anime. Now `handleSavedEpisodes` skips that deletion when not every configured account's list was
read this pass (`handleEpisodesData.listsIncomplete`, from `passLists.allRecordedSince`, the same
reading the leftover-files alert already waits on); it runs at the next complete pass. Tests:
`TestAnimeVerification_FailedAccountDeletesNothingOffTheList`,
`TestAnimeVerification_EveryAccountReadDeletesWhatIsOffTheList`.

**Amendment (2026-12-07, see [#263](263-the-anime-id-migration-is-marked-done-in-statedb.md) and
[#264](264-the-faulty-anime-id-migrations-copies-are-dropped.md)):** the migration is marked done
in state.db's `anime_ids` table, in the same transaction as the moved records; config.json's
`anime_ids_are_media_ids` is a copy for older versions. A config save that failed after the move,
or a config.json started fresh, used to run the migration again on media ids. An install the
config field marks and the table doesn't (migrated by an older version) gets the one-time repair of
the copies that version's upsert left, which drops only a copy AniList proves and never a file.

**Amendment (2026-12-07, the search queue):** a failed account's anime don't leave the search queue
either, for their episodes (the OP/ED entries, `observeOPED`'s, don't wait for a complete read
yet). `observeQueue` drops the entries of anime the check no longer tracks only when every
configured account's list and the download custom lists were read this pass (the same reading as
the off-list deletion above); otherwise those entries keep their place, their wait and their
misses until a complete check. Tests: `TestAnimeVerification_FailedAccountKeepsItsSearchQueue`,
`TestAnimeVerification_EveryAccountReadDropsWhatIsOffTheListFromTheSearchQueue`.
