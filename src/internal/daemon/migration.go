package daemon

import (
	"fmt"
	"slices"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// migrateAnimeIDsThrottle spaces out the migration queries. AniList degrades to ~30
// requests per minute under load and the client has no retry: a migration that fires 50
// queries in a burst comes back with 429, aborts, and retries the burst on the next pass.
var migrateAnimeIDsThrottle = 250 * time.Millisecond

// MigrateAnimeIDsToMedia converts the persisted AnimeID from ENTRY id (MediaList, which is per
// account) to MEDIA id — see decisions/043. Until it runs, the records on disk are keyed in a
// way the rest of the code no longer understands, so the caller must ABORT the pass when it
// fails: going ahead would make every anime look not-downloaded and the daemon would re-download
// the whole library.
//
// Done is the mark state.db keeps with the records (FileManager.AnimeIDsAreMediaIDs), written in
// the same transaction as the moved records: config.json's anime_ids_are_media_ids is a separate
// file, and with it alone a save that failed after the move, or a config.json started fresh, made
// the next run read media ids as entry ids and move every record to some stranger's anime
// (decisions/263). The config field is still set, for a version that reads only it, and read once:
// an install it marks was migrated by a version that left copies (repairMigrationCopies).
//
// It only writes after resolving EVERY entry: a mid-run network failure does not leave half the
// records converted.
//
// Entries that no longer exist on AniList (the user removed the anime from the list) cannot be
// resolved; those records keep the old id and are only logged. The episodes stay on disk and
// listed — they just won't match AniList again if the anime is re-added.
//
// WHEN THIS CAN BE DELETED: the migration landed in v2.1.1 (2026-08-07). It is only needed for
// whoever upgrades from a v2.1.0 or EARLIER install. Deleting it before that boundary is ancient
// history is not a light degradation: without the conversion, NOTHING on disk matches AniList,
// every anime looks not-downloaded and the first pass re-downloads the whole library, silently — to
// the daemon that is indistinguishable from a legitimate empty library. The project is distributed
// (GitHub releases), so the question is not "has mine already migrated".
//
// Cost of keeping it: a LoadConfigs and one small read of state.db, per boot and per pass.
func MigrateAnimeIDsToMedia(fm FileManagerInterface) error {
	configs, err := fm.LoadConfigs()
	if err != nil {
		return fmt.Errorf("anime id migration: failed to load configs: %w", err)
	}
	marked, err := fm.AnimeIDsAreMediaIDs()
	if err != nil {
		return fmt.Errorf("anime id migration: %w", err)
	}
	if marked {
		keepConfigMark(fm, configs)
		return nil
	}
	if configs.AnimeIDsAreMediaIDs {
		return repairMigrationCopies(fm)
	}

	episodes, err := fm.LoadSavedEpisodes()
	if err != nil {
		return fmt.Errorf("anime id migration: failed to load saved episodes: %w", err)
	}
	settings, err := fm.LoadAllAnimeSettings()
	if err != nil {
		return fmt.Errorf("anime id migration: failed to load anime settings: %w", err)
	}

	oldIDs := make(map[int]bool)
	for _, ep := range episodes {
		if ep.AnimeID != 0 {
			oldIDs[ep.AnimeID] = true
		}
	}
	for animeID := range settings {
		if animeID != 0 {
			oldIDs[animeID] = true
		}
	}

	mediaByEntry := make(map[int]int, len(oldIDs))
	var unresolved []int
	for entryID := range oldIDs {
		mediaID, err := anilist.GetMediaIDForEntry(entryID)
		if err != nil {
			// Nothing has been written yet: the next pass restarts the whole migration.
			return fmt.Errorf("anime id migration: failed to resolve entry %d: %w", entryID, err)
		}
		if mediaID == 0 {
			unresolved = append(unresolved, entryID)
			continue
		}
		mediaByEntry[entryID] = mediaID
		time.Sleep(migrateAnimeIDsThrottle)
	}

	// Copied before the records move: a copy is harmless to repeat, and the move below is the
	// migration's last step, the one that marks it done. The old keys stay in the settings file:
	// there is no removal in the interface and an orphan settings entry does not get in the way.
	for entryID, s := range settings {
		mediaID, ok := mediaByEntry[entryID]
		if !ok || mediaID == entryID {
			continue
		}
		if err := fm.SaveAnimeSettings(mediaID, s); err != nil {
			return fmt.Errorf("anime id migration: failed to rewrite settings for anime %d: %w", mediaID, err)
		}
	}

	// Moved, not upserted: the anime id is part of a record's key, so an upsert under the media id
	// would leave the entry-id record beside it, and the first pass would delete that one with its
	// library file while the moved one still said the episode was there. One save, with the mark
	// that the migration is done (decisions/263): a failure leaves nothing half moved, and nothing
	// moved unmarked.
	rewritten, err := fm.RekeyEpisodes(mediaByEntry)
	if err != nil {
		return fmt.Errorf("anime id migration: failed to rewrite episodes: %w", err)
	}
	keepConfigMark(fm, configs)

	logger.Logger.Info().
		Int("entries_resolved", len(mediaByEntry)).
		Int("episodes_rewritten", rewritten).
		Ints("entries_no_longer_on_anilist", unresolved).
		Msg("Migration: anime IDs are now AniList media IDs")

	return nil
}

// keepConfigMark sets config.json's anime_ids_are_media_ids when it is off while state.db is
// marked: after a fresh start or a hand edit, a version that reads only the config field would
// otherwise migrate the media ids again. A failure is logged: this version reads state.db's mark.
func keepConfigMark(fm FileManagerInterface, configs *files.Config) {
	if configs.AnimeIDsAreMediaIDs {
		return
	}
	configs.AnimeIDsAreMediaIDs = true
	if err := fm.SaveConfigs(configs); err != nil {
		logger.Logger.Warn().Err(err).
			Msg("Failed to note in config.json that the anime ids are media ids; state.db holds the mark")
	}
}

// repairMigrationCopies drops the records the migration of the versions before 2026-12-07 left
// behind: it copied each record to the media id instead of moving it, so the entry-id record stayed
// beside the copy, and a pass deletes it as off the lists, with its library file, which is the
// copy's file too (decisions/264). It runs once, on an install whose config.json says it migrated
// but whose state.db holds no mark.
//
// Only a provable copy goes: two records of one episode and one torrent, alike in every field but
// the anime id, where AniList says one id is a list entry of the other. The entry-id record goes,
// the media-id one stays with the files. A pair it can't prove stays as it is and is logged. An
// AniList failure returns an error before anything is written, so the pass waits and the next one
// tries again, as for the migration.
func repairMigrationCopies(fm FileManagerInterface) error {
	episodes, err := fm.LoadSavedEpisodes()
	if err != nil {
		return fmt.Errorf("anime id repair: failed to load saved episodes: %w", err)
	}

	resolved := map[int]int{}
	mediaOf := func(entryID int) (int, error) {
		if mediaID, ok := resolved[entryID]; ok {
			return mediaID, nil
		}
		mediaID, err := anilist.GetMediaIDForEntry(entryID)
		if err != nil {
			return 0, fmt.Errorf("anime id repair: failed to resolve entry %d: %w", entryID, err)
		}
		resolved[entryID] = mediaID
		time.Sleep(migrateAnimeIDsThrottle)
		return mediaID, nil
	}

	mediaByEntry := map[int]int{}
	var unproven [][2]int
	for _, pair := range copiedRecordPairs(episodes) {
		a, b := pair[0], pair[1]
		mediaOfA, err := mediaOf(a)
		if err != nil {
			return err
		}
		if mediaOfA == b {
			mediaByEntry[a] = b
			continue
		}
		mediaOfB, err := mediaOf(b)
		if err != nil {
			return err
		}
		if mediaOfB == a {
			mediaByEntry[b] = a
			continue
		}
		unproven = append(unproven, pair)
	}

	dropped, err := fm.DropMigrationCopies(mediaByEntry)
	if err != nil {
		return fmt.Errorf("anime id repair: failed to drop the copies: %w", err)
	}
	if dropped > 0 || len(unproven) > 0 {
		// count: records dropped; unsure: the anime id pairs kept, alike but not proven copies.
		logger.Logger.Warn().
			Int("count", dropped).
			Interface("unsure", unproven).
			Msg("Repair: dropped the entry-id records the old anime id migration copied; no file was touched")
	}
	return nil
}

// copiedRecordPairs is every pair of anime ids, smaller first, with two records of one episode
// that are alike in every other field, torrent included: what the faulty migration's copy looks
// like. A record with no torrent is not compared: with nothing tying it to a download, two alike
// records prove less.
func copiedRecordPairs(episodes []files.EpisodeStruct) [][2]int {
	type episodeOfTorrent struct {
		number int
		hash   string
	}
	groups := map[episodeOfTorrent][]files.EpisodeStruct{}
	for _, ep := range episodes {
		if ep.EpisodeHash != "" {
			k := episodeOfTorrent{ep.EpisodeNumber, ep.EpisodeHash}
			groups[k] = append(groups[k], ep)
		}
	}
	seen := map[[2]int]bool{}
	var pairs [][2]int
	for _, group := range groups {
		for i := range group {
			for j := i + 1; j < len(group); j++ {
				a, b := group[i].AnimeID, group[j].AnimeID
				if a == b || a == 0 || b == 0 || !files.SameRecordButAnimeID(group[i], group[j]) {
					continue
				}
				pair := [2]int{min(a, b), max(a, b)}
				if !seen[pair] {
					seen[pair] = true
					pairs = append(pairs, pair)
				}
			}
		}
	}
	slices.SortFunc(pairs, func(x, y [2]int) int {
		if x[0] != y[0] {
			return x[0] - y[0]
		}
		return x[1] - y[1]
	})
	return pairs
}
