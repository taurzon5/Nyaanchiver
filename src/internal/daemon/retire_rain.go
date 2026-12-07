package daemon

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// rainSessionFile is the built-in client's resume database, which it kept in the data dir. Its
// presence is what says this install ran rain; RetireRain renames it to rainRetiredFile once it is
// done, so the retirement runs once.
const (
	rainSessionFile = "session.db"
	rainRetiredFile = "session.db.retired"
	// legacyQBittorrent is torrent_client's value on an install that had switched to qBittorrent.
	legacyQBittorrent = "qbittorrent"
)

// pendingRainRetirement is RetireRain's retry, set while it hasn't succeeded: the verification pass
// runs it before anything reads the torrents, as MigrateAnimeIDsToMedia does. It takes the running
// backend: by then the backend holds the placements (keepRainPlacements).
var pendingRainRetirement struct {
	sync.Mutex
	retry func(backend torrents.TorrentBackend) error
}

// RetireRain is the first start without the built-in client (decisions/021): its torrents are
// forgotten and their files kept. Nothing is re-added to qBittorrent.
//
//   - A record whose episode reached the library (LibraryPaths set) is marked TorrentReleased, as
//     disable_seeding's release marks one (decisions/119): it keeps pointing at its files, which
//     stay where they are, and the torrent missing from qBittorrent is not read as a lost download.
//     A direct-mode torrent's placement stays with its files (decisions/137).
//   - A record not in the library yet (no LibraryPaths: rain had not finished, or not organized, or
//     a folder swap cleared its paths) is dropped: the episode is missing again, and the pass fetches
//     it with qBittorrent. Its placement is marked Kept, so its files are never deleted: a re-add of
//     the same torrent resumes into them, and a finished one is only checked (decisions/137).
//   - Hardlink mode's seeding copies in <library>/.torrents that are a second name of a library file
//     are removed: the library keeps the data, and deleting the episode later frees its space
//     (decisions/032). Anything else in .torrents (a pack's other seasons, extras, an unfinished
//     download) stays for the user to delete.
//
// legacyClient is config.json's torrent_client as the boot read it (FileManager.LegacyTorrentClient).
// "qbittorrent" means the install had switched already: its records are qBittorrent's, and only
// rain's resume database is retired. Anything else, "" included, ran rain.
//
// A failure is returned and kept for the pass to retry; the pass refuses to run until it worked,
// since a pass reading rain's records as missing would download the whole library again.
func RetireRain(fm FileManagerInterface, dataDir, legacyClient string) error {
	err := retireRain(fm, dataDir, legacyClient, nil)
	pendingRainRetirement.Lock()
	defer pendingRainRetirement.Unlock()
	if err != nil {
		pendingRainRetirement.retry = func(backend torrents.TorrentBackend) error {
			return retireRain(fm, dataDir, legacyClient, backend)
		}
	} else {
		pendingRainRetirement.retry = nil
	}
	return err
}

// retryRainRetirement runs RetireRain again when it failed at boot, with the running backend (nil
// when there is none). nil when there is nothing left to do.
func retryRainRetirement(backend torrents.TorrentBackend) error {
	pendingRainRetirement.Lock()
	defer pendingRainRetirement.Unlock()
	if pendingRainRetirement.retry == nil {
		return nil
	}
	if err := pendingRainRetirement.retry(backend); err != nil {
		return err
	}
	pendingRainRetirement.retry = nil
	return nil
}

func retireRain(fm FileManagerInterface, dataDir, legacyClient string, backend torrents.TorrentBackend) error {
	session := filepath.Join(dataDir, rainSessionFile)
	if _, err := os.Stat(session); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("checking for the built-in client's session: %w", err)
	}

	if legacyClient != legacyQBittorrent {
		saved, err := fm.LoadSavedEpisodes()
		if err != nil {
			return fmt.Errorf("loading the episodes to release from the built-in client: %w", err)
		}
		var released []files.EpisodeStruct
		var unfinished []files.EpisodeKey
		var keep []string
		for _, ep := range saved {
			if ep.EpisodeHash == "" || ep.TorrentReleased {
				continue
			}
			if len(ep.LibraryPaths) > 0 {
				ep.TorrentReleased = true
				released = append(released, ep)
				continue
			}
			unfinished = append(unfinished, ep.Key())
			keep = append(keep, ep.EpisodeHash)
			logger.Logger.Warn().Int("anime_id", ep.AnimeID).Str("anime", ep.AnimeName).Int("episode", ep.EpisodeNumber).Str("hash", ep.EpisodeHash).
				Msg("The built-in client had not finished this download; it is dropped and fetched again with qBittorrent")
		}
		if err := keepRainPlacements(dataDir, backend, keep); err != nil {
			return fmt.Errorf("keeping the files of the built-in client's unfinished downloads: %w", err)
		}
		if len(released) > 0 {
			if err := fm.UpsertEpisodes(released); err != nil {
				return fmt.Errorf("marking the built-in client's episodes released: %w", err)
			}
		}
		if len(unfinished) > 0 {
			if err := fm.DeleteEpisodesFromFile(unfinished); err != nil {
				return fmt.Errorf("dropping the built-in client's unfinished downloads: %w", err)
			}
		}
		if configs, err := fm.LoadConfigs(); err == nil && configs != nil && configs.CompletedAnimePath != "" {
			removeLinkedSeedingCopies(configs.CompletedAnimePath, released)
		}
		logger.Logger.Info().Int("episodes", len(released)).Int("count", len(unfinished)).
			Msg("The built-in torrent client is gone: its episodes (episodes) keep their files and no longer seed; its unfinished downloads (count) will be fetched again with qBittorrent")
	}

	if err := os.Rename(session, filepath.Join(dataDir, rainRetiredFile)); err != nil {
		return fmt.Errorf("retiring the built-in client's session: %w", err)
	}
	return nil
}

// keepRainPlacements marks the placements of these hashes Kept. At boot no backend runs yet, and
// the mark goes into the data dir's table, which the backend reads when it opens. Retried by a pass,
// the running backend holds the placements: a second store over its table would write a mark the
// backend never sees, and the same pass's orphan sweep would delete the files it was meant to keep.
// So the mark goes through the backend (decisions/021).
func keepRainPlacements(dataDir string, backend torrents.TorrentBackend, hashes []string) error {
	if backend == nil {
		return torrents.KeepPlacements(dataDir, hashes)
	}
	for _, h := range hashes {
		if err := backend.SetPlacementKept(h, true); err != nil {
			return err
		}
	}
	return nil
}

// removeLinkedSeedingCopies removes from <library>/.torrents every file that is the same file
// (os.SameFile: another name of the same data) as a library file of the released records. Deleting
// one name of a hardlinked file loses nothing while the other stays. Everything else is left alone,
// and so are the folders that still hold something. A failure is logged and skipped.
func removeLinkedSeedingCopies(library string, released []files.EpisodeStruct) {
	root := filepath.Join(library, files.LegacyDownloadDirName)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return
	}
	bySize := map[int64][]os.FileInfo{}
	for _, ep := range released {
		if ep.DirectLibrary {
			continue
		}
		for _, p := range ep.LibraryPaths {
			if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				bySize[info.Size()] = append(bySize[info.Size()], info)
			}
		}
	}
	if len(bySize) == 0 {
		return
	}
	removed := 0
	var dirs []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root {
				dirs = append(dirs, path)
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		for _, lib := range bySize[info.Size()] {
			if os.SameFile(info, lib) {
				if err := os.Remove(path); err != nil {
					logger.Logger.Warn().Err(err).Str("path", path).Msg("Could not remove a seeding copy of the built-in client")
				} else {
					removed++
				}
				break
			}
		}
		return nil
	})
	// Deepest first: a folder emptied by the removals goes, one that still holds something stays.
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	logger.Logger.Info().Int("files", removed).Str("path", root).
		Msg("Removed the built-in client's seeding copies that the library holds too; what is left there is not in the library")
}
