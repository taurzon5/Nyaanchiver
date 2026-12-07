package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/shoko"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// Find again (decisions/208): the user asks the app to search Nyaa now for an episode or a whole
// anime and take the best release by the anime's ranking, like a check would. An episode already
// downloaded from that release is left alone; one downloaded from another release gets the new one,
// and the old torrent and its files stay until the new one is in the library (the replacements table),
// then go. A new torrent that fails gives the old records back.

// replacementStore is the replacements table, set once at start (SetReplacementStore). Unset (tests,
// debug): find again replaces at once, with nothing to wait on.
var replacementStore atomic.Pointer[files.ReplacementStore]

// SetReplacementStore is called once by the daemon's main.
func SetReplacementStore(s *files.ReplacementStore) { replacementStore.Store(s) }

// What find again did for one episode.
const (
	// FindAgainReplaced: a better release than the downloaded one; it downloads and the old one
	// goes once it is in the library.
	FindAgainReplaced = "replaced"
	// FindAgainAdded: the episode wasn't downloaded; the best release downloads.
	FindAgainAdded = "added"
	// FindAgainSame: the downloaded release is still the best one.
	FindAgainSame = "same"
	// FindAgainNone: Nyaa has no release the anime's ranking and limits take.
	FindAgainNone = "none"
	// FindAgainAsk: the best release is over ask_first_above_gb, so nothing downloads: the app waits
	// for the user's OK, as the check does (decisions/196). A missing episode's release is held in To
	// review at once; the torrent picker takes a replacement by hand.
	FindAgainAsk = "ask"
)

// FindAgainEpisode is one episode's outcome.
type FindAgainEpisode struct {
	Episode int    `json:"episode"`
	Outcome string `json:"outcome"`
	// Name is the release: the new one for replaced and added, the kept one for same.
	Name string `json:"name,omitempty"`
}

// FindAgainResult is a find again's outcome, episode by episode.
type FindAgainResult struct {
	Episodes []FindAgainEpisode `json:"episodes"`
}

// findPick is the release chosen for some episodes.
type findPick struct {
	tr       nyaa.TorrentResult
	hash     string
	batch    bool
	info     nyaa.BatchInfo
	episodes []int
}

// findHow is how a search for some episodes records what it takes.
type findHow struct {
	// unblock lifts a block on the episodes it takes: the single episode's own Find again.
	unblock bool
	// automatic records them as the check's own downloads instead of ManuallyManaged, and leaves
	// an episode that has a record alone: Get now (decisions/209).
	automatic bool
}

// ErrEpisodeNotWaiting: Get now is only for an aired episode the app is still waiting for, not one
// already downloaded, blocked, watched, not aired yet, or of an anime the checks don't follow
// (decisions/209).
var ErrEpisodeNotWaiting = errors.New("the episode isn't one the app is waiting for")

// FindAgainEpisodeNow searches Nyaa for one episode and takes its best release. It waits for a
// running check while ctx lives (decisions/243).
func FindAgainEpisodeNow(ctx context.Context, fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, animeID, episode int) (FindAgainResult, error) {
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return FindAgainResult{}, ctx.Err()
	}
	defer unlock()
	// The episode's own click is the user's word: a block on it is lifted, like Download's.
	return findEpisodeNow(fm, backend, configs, animeID, episode, findHow{unblock: true})
}

// GetEpisodeNow searches Nyaa now for an aired episode the app is waiting for (the next sweep or the
// search queue) and downloads its best release, as the check would have once the sweep brought it:
// the same search, ranking and limits, and a record the check treats as its own (decisions/209).
// It waits for a running check while ctx lives (decisions/243).
func GetEpisodeNow(ctx context.Context, fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, animeID, episode int) (FindAgainResult, error) {
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return FindAgainResult{}, ctx.Err()
	}
	defer unlock()
	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		return FindAgainResult{}, err
	}
	key := files.EpisodeKey{AnimeID: animeID, Episode: episode}
	if slices.ContainsFunc(saved, func(ep files.EpisodeStruct) bool { return ep.Key() == key }) {
		return FindAgainResult{}, fmt.Errorf("%w: episode %d is already downloaded", ErrEpisodeNotWaiting, episode)
	}
	if blocked, err := fm.LoadBlockedEpisodes(); err == nil && slices.Contains(blocked, key) {
		return FindAgainResult{}, fmt.Errorf("%w: episode %d is blocked", ErrEpisodeNotWaiting, episode)
	}
	// Only what a check would take: an anime it follows (a list status it downloads, not
	// blacklisted), from the episode after the watched ones. Any other record the check treats as
	// its own would be deleted by the next check (decisions/209).
	followed, ok := snapshotOf(animeID)
	if !ok {
		return FindAgainResult{}, fmt.Errorf("%w: the checks don't follow this anime (or none has run since the start)", ErrEpisodeNotWaiting)
	}
	if episode <= followed.Progress {
		return FindAgainResult{}, fmt.Errorf("%w: episode %d is watched", ErrEpisodeNotWaiting, episode)
	}
	return findEpisodeNow(fm, backend, configs, animeID, episode, findHow{automatic: true})
}

func findEpisodeNow(fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, animeID, episode int, how findHow) (FindAgainResult, error) {
	if _, err := backend.Ensure(configs.CompletedAnimePath); err != nil {
		return FindAgainResult{}, err
	}
	details, err := resolveAnimeDetails(fm, animeID, configs)
	if err != nil {
		return FindAgainResult{}, err
	}
	node := findEpisodeNode(details.mediaList, episode)
	if node == nil {
		return FindAgainResult{}, fmt.Errorf("episode %d not found for anime %d", episode, animeID)
	}
	if how.automatic && node.TimeUntilAiring > 0 {
		return FindAgainResult{}, fmt.Errorf("%w: episode %d hasn't aired yet", ErrEpisodeNotWaiting, episode)
	}
	if err := (*diskBudget)(nil).check(configs, 0); err != nil {
		return FindAgainResult{}, err
	}
	media := details.mediaList.Media
	// The check's own search, size and seeder limits included: find again asks the app to choose,
	// unlike a picker click (decisions/160). Unsure rows wait for review (decisions/172).
	found, _ := splitUnsure(searchNyaaForSingleEpisode(animeFallback(configs, media.Id), *node, media, AnimeAliases(fm, configs, media.Id), anilist.LastAiredEpisode(details.mediaList)))
	// The queue's ranking, the anime's filters and the queue's own limits, as a check (decisions/195,
	// decisions/197, decisions/200).
	// A release the user skipped for the anime stays out, as in the check (decisions/196).
	ranked, _ := filtersFor(configs, media.Id, false).apply(rankResults(withoutUserSkipped(media.Id, found), queueRanking(media.Id)))
	limits := animeConfig(configs, media.Id)
	singles, _ := filterSearchResults(slices.DeleteFunc(ranked, func(tr nyaa.TorrentResult) bool { return tr.IsBatch }), limits.MaxEpisodeTorrentSizeGB, limits.MinSeeders)
	var picks []findPick
	if len(singles) > 0 {
		picks = append(picks, findPick{tr: singles[0], episodes: []int{episode}})
	}
	return applyFindAgain(fm, backend, configs, details, []int{episode}, picks, how)
}

// FindAgainAnimeNow searches Nyaa once for the anime and takes the best release of every aired
// episode from the first one the app considers (the watched ones before it are left out): the
// downloaded ones and the missing ones.
//
// A blocked episode is left out (a block is the user's "no, really", decisions/032), and so is a
// missing one Shoko already has (decisions/147). shokoService may be nil (no Shoko). It waits for a
// running check while ctx lives (decisions/243).
func FindAgainAnimeNow(ctx context.Context, fm FileManagerInterface, backend torrents.TorrentBackend, shokoService *ShokoService, configs *files.Config, animeID int) (FindAgainResult, error) {
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return FindAgainResult{}, ctx.Err()
	}
	defer unlock()
	if _, err := backend.Ensure(configs.CompletedAnimePath); err != nil {
		return FindAgainResult{}, err
	}
	details, err := resolveAnimeDetails(fm, animeID, configs)
	if err != nil {
		return FindAgainResult{}, err
	}
	if err := (*diskBudget)(nil).check(configs, 0); err != nil {
		return FindAgainResult{}, err
	}
	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		return FindAgainResult{}, err
	}
	anime := details.mediaList
	media := anime.Media
	blocked := map[int]bool{}
	if keys, err := fm.LoadBlockedEpisodes(); err == nil {
		for _, k := range keys {
			if k.AnimeID == animeID {
				blocked[k.Episode] = true
			}
		}
	}
	downloaded := map[int]bool{}
	for _, ep := range saved {
		if ep.AnimeID == animeID {
			downloaded[ep.EpisodeNumber] = true
		}
	}
	var inShoko map[int]bool
	var settings files.AnimeSettings
	if s, err := fm.LoadAnimeSettings(animeID); err == nil && s != nil {
		settings = *s
	}
	if shokoService != nil {
		inShoko = map[int]bool{}
		for ep := range shokoService.OwnedFor(configs, anime, settings) {
			inShoko[ep] = true
		}
	}
	var episodes []int
	for _, n := range anilist.EpisodeList(anime, firstEpisodeToConsider(anime, saved)) {
		if n.TimeUntilAiring > 0 || blocked[n.Episode] || (inShoko[n.Episode] && !downloaded[n.Episode]) {
			continue
		}
		episodes = append(episodes, n.Episode)
	}
	if isAnimeMovie(anime) && len(episodes) == 0 {
		episodes = []int{1}
	}
	if len(episodes) == 0 {
		return FindAgainResult{}, nil
	}
	aliases := AnimeAliases(fm, configs, media.Id)
	fallback := animeFallback(configs, media.Id)

	var picks []findPick
	if isAnimeMovie(anime) {
		found, _ := splitUnsure(searchNyaaForMovie(fallback, media.Title, matchNames{aliases: aliases}, anime.Media.Format == anilist.MediaFormatMovie))
		ranked, _ := filtersFor(configs, media.Id, true).apply(rankResults(withoutUserSkipped(media.Id, found), queueRanking(media.Id)))
		limits := animeConfig(configs, media.Id)
		movies, _ := filterSearchResults(ranked, limits.MaxEpisodeTorrentSizeGB, limits.MinSeeders)
		if len(movies) > 0 {
			picks = append(picks, findPick{tr: movies[0], episodes: episodes})
		}
		return applyFindAgain(fm, backend, configs, details, episodes, picks, findHow{})
	}

	season, part := seasonPartOf(media)
	found, _ := splitUnsure(searchNyaaForAnime(fallback, media.Title, animeNames(media, aliases), episodes))
	ranked, _ := filtersFor(configs, media.Id, false).apply(rankResults(withoutUserSkipped(media.Id, found), queueRanking(media.Id)))
	packs, singles, _ := partitionSearchResults(animeConfig(configs, media.Id), anime, season, ranked)
	allowed := map[string]bool{}
	for _, tr := range singles {
		allowed[tr.MagnetLink] = true
	}
	// Packs go through the check's own pack set and axis: the range from the name or, for up to
	// maxPackDetailFetches packs, the file list, converted to this entry's numbering (decisions/079,
	// decisions/084). A pack whose range stays unknown is left out: find again replaces what is
	// there, so it takes no pack it can't place.
	total := mediaTotalEpisodes(anime)
	set := newPackSet(packs, func(tr nyaa.TorrentResult) (nyaa.BatchInfo, bool) { return nyaa.PackFileRange(tr.DetailURL, total) })
	packIndex := map[string]int{}
	for i, tr := range packs {
		packIndex[tr.MagnetLink] = i
	}
	axis := newPackAxis(anime, part, resolveSeriesIndex([]int{animeID}, saved), total)
	// Each episode takes the first release in ranking order that covers it: its own episode, or a
	// pack whose range holds it. Episodes whose best is the same pack share it.
	byMagnet := map[string]int{}
	for _, ep := range episodes {
		for _, tr := range ranked {
			var info nyaa.BatchInfo
			covers := false
			if i, isPack := packIndex[tr.MagnetLink]; isPack {
				if r := set.rangeOf(i); r.EndEpisode > 0 {
					info, covers = axis.localRange(r, ep)
				}
			} else if allowed[tr.MagnetLink] {
				covers = tr.Episode != nil && *tr.Episode == ep
			}
			if !covers {
				continue
			}
			if i, ok := byMagnet[tr.MagnetLink]; ok {
				picks[i].episodes = append(picks[i].episodes, ep)
			} else {
				byMagnet[tr.MagnetLink] = len(picks)
				picks = append(picks, findPick{tr: tr, batch: tr.IsBatch, info: info, episodes: []int{ep}})
			}
			break
		}
	}
	// A chosen pack keeps every episode it covers, even one a higher-tier single took first: the pack
	// is added whole, so that episode would download twice (decisions/200).
	picks = packsKeepTheirEpisodes(picks, func(p findPick, ep int) bool {
		r := set.rangeOf(packIndex[p.tr.MagnetLink])
		if r.EndEpisode <= 0 {
			return false
		}
		_, covers := axis.localRange(r, ep)
		return covers
	})
	// The episodes Shoko already has that a chosen pack brings: with shoko_full_packs (or the anime's
	// own choice) on they get records like the rest of the pack (decisions/149); off, the pack's
	// files for them are removed by the check (decisions/153).
	if configs.KeepsShokoPackEpisodes(settings) {
		for _, n := range anilist.EpisodeList(anime, firstEpisodeToConsider(anime, saved)) {
			if n.TimeUntilAiring > 0 || blocked[n.Episode] || !inShoko[n.Episode] || downloaded[n.Episode] {
				continue
			}
			for i := range picks {
				if picks[i].batch && n.Episode >= picks[i].info.StartEpisode && n.Episode <= picks[i].info.EndEpisode {
					picks[i].episodes = append(picks[i].episodes, n.Episode)
					episodes = append(episodes, n.Episode)
					break
				}
			}
		}
	}
	return applyFindAgain(fm, backend, configs, details, episodes, picks, findHow{})
}

// applyFindAgain downloads each pick for its episodes that aren't on it already, and leaves the
// episodes no pick covers as found nothing.
func applyFindAgain(fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, details *animeDetails, episodes []int, picks []findPick, how findHow) (FindAgainResult, error) {
	animeID := details.mediaList.Media.Id
	total := mediaTotalEpisodes(details.mediaList)
	// The same season and series offset the check writes (episodes.go): the Shoko pack-file removal
	// and ownership by coverage read a pack's files through them (decisions/153, decisions/078).
	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		return FindAgainResult{}, err
	}
	animeSeason, _ := seasonPartOf(details.mediaList.Media)
	seriesOffset := resolveSeriesIndex([]int{animeID}, saved)[animeID].Offset
	current := map[int]files.EpisodeStruct{}
	for _, ep := range saved {
		if ep.AnimeID == animeID {
			current[ep.EpisodeNumber] = ep
		}
	}
	inClient := map[string]bool{}
	for _, t := range backend.List() {
		inClient[strings.ToLower(t.Hash)] = true
	}

	outcome := map[int]FindAgainEpisode{}
	// The large downloads waiting for the user's OK, for the episodes still missing (decisions/196).
	var asks []heldRow
	var askMissing []int
	var firstErr error
	for _, p := range picks {
		hash, err := torrents.InfoHash(p.tr.MagnetLink)
		if err != nil {
			logger.Logger.Warn().Err(err).Str("torrent", p.tr.Name).Msg("Find again: the release's magnet has no readable hash")
			continue
		}
		hash = strings.ToLower(hash)
		var change []int
		for _, ep := range p.episodes {
			if cur, ok := current[ep]; ok && strings.EqualFold(cur.EpisodeHash, hash) {
				outcome[ep] = FindAgainEpisode{Episode: ep, Outcome: FindAgainSame, Name: p.tr.Name}
				continue
			}
			if cur, ok := current[ep]; ok && how.automatic {
				// A check took it between the click and the search: Get now never replaces.
				outcome[ep] = FindAgainEpisode{Episode: ep, Outcome: FindAgainSame, Name: cur.EpisodeName}
				continue
			}
			// A click on the anime or the episode, not on a release whose size the user saw: over
			// ask_first_above_gb it waits for the user's OK like the check's choice, and no smaller
			// release is taken in its place (decisions/196).
			if needsAsk(configs, p.tr) {
				outcome[ep] = FindAgainEpisode{Episode: ep, Outcome: FindAgainAsk, Name: p.tr.Name}
				// Held now for a missing episode. A replacement isn't: the check drops a held row whose
				// episode is downloaded, and the picker takes the release by hand.
				if _, has := current[ep]; !has {
					if i := slices.IndexFunc(asks, func(h heldRow) bool { return h.tr.MagnetLink == p.tr.MagnetLink }); i >= 0 {
						asks[i].episodes = append(asks[i].episodes, ep)
					} else {
						asks = append(asks, heldRow{tr: p.tr, episodes: []int{ep}, kind: files.HeldKindLarge})
					}
					askMissing = append(askMissing, ep)
				}
				continue
			}
			change = append(change, ep)
		}
		if len(change) == 0 {
			continue
		}
		target := manualTarget(configs, details.mediaList, change[0], p.batch)
		target.root = animeRoot(fm, animeID)
		// A torrent the app already has, with this episode's file unticked, would record the episode
		// with no file (decisions/165): checked whether or not it is in the client.
		if repicksUnticked(backend, p.tr.MagnetLink, target) {
			continue
		}
		if !inClient[hash] {
			added, err := addAndPrioritize(backend, p.tr.MagnetLink, p.tr.Size, configs, target)
			if err != nil || added == "" {
				if firstErr == nil {
					firstErr = fmt.Errorf("failed to add %s: %w", p.tr.Name, err)
				}
				continue
			}
			hash = strings.ToLower(added)
		}
		origin := files.ReleaseOriginFindAgain
		if how.automatic {
			origin = files.ReleaseOriginGetNow
		}
		recordRelease(hash, p.tr, origin, animeID, change...)

		now := time.Now()
		var records, old []files.EpisodeStruct
		for _, ep := range change {
			rec := files.EpisodeStruct{
				AnimeID:            animeID,
				AnimeTotalEpisodes: total,
				AnimeSeason:        animeSeason,
				SeriesOffset:       seriesOffset,
				AnimeName:          details.title,
				EpisodeHash:        hash,
				EpisodeName:        fmt.Sprintf("%s - Episode %d", details.title, ep),
				EpisodeNumber:      ep,
				DownloadDate:       now,
				ManuallyManaged:    !how.automatic,
			}
			if p.batch {
				rec.IsBatch, rec.BatchStart, rec.BatchEnd = true, p.info.StartEpisode, p.info.EndEpisode
			}
			records = append(records, rec)
			if cur, ok := current[ep]; ok {
				old = append(old, cur)
				outcome[ep] = FindAgainEpisode{Episode: ep, Outcome: FindAgainReplaced, Name: p.tr.Name}
			} else {
				outcome[ep] = FindAgainEpisode{Episode: ep, Outcome: FindAgainAdded, Name: p.tr.Name}
			}
			if how.unblock {
				if err := fm.UnblockEpisode(files.EpisodeKey{AnimeID: animeID, Episode: ep}); err != nil {
					logger.Logger.Warn().Err(err).Int("episode", ep).Msg("Find again: failed to unblock the episode")
				}
			}
		}
		if len(old) > 0 {
			if s := replacementStore.Load(); s != nil {
				if err := s.Add(files.PendingReplacement{NewHash: hash, AnimeID: animeID, Old: old, OldFiles: replacedFiles(backend, old), CreatedAt: now}); err != nil {
					return FindAgainResult{}, fmt.Errorf("failed to record the replacement: %w", err)
				}
			}
		}
		if how.automatic {
			// Download clicked on the same episode while this one was adding its torrent: its manual
			// record wins, this upsert would drop its flag (decisions/027).
			if fresh, err := fm.LoadSavedEpisodes(); err == nil {
				records = slices.DeleteFunc(records, func(r files.EpisodeStruct) bool {
					return slices.ContainsFunc(fresh, func(ep files.EpisodeStruct) bool { return ep.Key() == r.Key() })
				})
			}
		}
		if err := fm.UpsertEpisodes(records); err != nil {
			return FindAgainResult{}, fmt.Errorf("failed to save episodes: %w", err)
		}
		logger.Logger.Info().Int("anime_id", animeID).Ints("episodes", change).Str("torrent", p.tr.Name).Int("replaced", len(old)).
			Msg("Find again: took a release")
	}

	holdLargeNow(configs, details.mediaList, asks, askMissing)

	var result FindAgainResult
	for _, ep := range episodes {
		o, ok := outcome[ep]
		if !ok {
			o = FindAgainEpisode{Episode: ep, Outcome: FindAgainNone}
			if cur, has := current[ep]; has {
				o.Name = cur.EpisodeName
			}
		}
		result.Episodes = append(result.Episodes, o)
	}
	if len(outcome) == 0 && firstErr != nil {
		return result, firstErr
	}
	return result, nil
}

// replacedFiles is the files the old torrents of old have on disk now, with their sizes: what
// forgetInShoko looks up once they are deleted (decisions/208).
func replacedFiles(backend torrents.TorrentBackend, old []files.EpisodeStruct) []files.ReplacedFile {
	var out []files.ReplacedFile
	seen := map[string]bool{}
	for _, o := range old {
		h := strings.ToLower(o.EpisodeHash)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, placedFilesOnDisk(backend, h)...)
	}
	return out
}

func placedFilesOnDisk(backend torrents.TorrentBackend, hash string) []files.ReplacedFile {
	p, ok := backend.Placement(hash)
	if !ok {
		return nil
	}
	var out []files.ReplacedFile
	for _, f := range p.Files {
		if f.Skipped {
			continue
		}
		if st, err := os.Stat(f.Path); err == nil && st.Mode().IsRegular() {
			out = append(out, files.ReplacedFile{Hash: hash, Path: f.Path, Size: st.Size()})
		}
	}
	return out
}

// completeReplacement is a new torrent in the library: the torrents it replaced go, with their
// files, unless another record still points at one (a pack that holds other episodes stays). A
// release handed to Shoko goes too: the app deletes its files, also where Shoko moved them, and
// drops only those files' records in Shoko (forgetInShoko, decisions/208). Called by
// organizeTorrent once per hash.
func completeReplacement(fm FileManagerInterface, backend torrents.TorrentBackend, librarian files.Librarian, newHash string) {
	s := replacementStore.Load()
	if s == nil {
		return
	}
	r, err := s.Take(newHash)
	if err != nil {
		logger.Logger.Warn().Err(err).Str("hash", newHash).Msg("Find again: failed to read the pending replacement")
		return
	}
	if r == nil {
		return
	}
	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Find again: failed to load saved episodes; the replaced torrents stay")
		return
	}
	type oldTorrent struct{ shoko, released bool }
	olds := map[string]oldTorrent{}
	for _, old := range r.Old {
		h := strings.ToLower(old.EpisodeHash)
		if h == "" || h == strings.ToLower(newHash) {
			continue
		}
		o := olds[h]
		o.shoko = o.shoko || old.HandedToShoko
		o.released = o.released || old.TorrentReleased
		olds[h] = o
	}
	var shokoGone []files.ReplacedFile
	for h, o := range olds {
		if slices.ContainsFunc(saved, func(e files.EpisodeStruct) bool { return strings.EqualFold(e.EpisodeHash, h) }) {
			continue // a pack another episode still uses
		}
		if p, placed := backend.Placement(h); placed && p.Kept {
			continue // a Kept placement's files are the user's: never deleted nor forgotten (decisions/137)
		}
		if o.shoko {
			// The files as they were when the replacement began, or as they are now for a
			// replacement recorded before that list existed.
			gone := r.FilesOf(h)
			if len(gone) == 0 {
				gone = placedFilesOnDisk(backend, h)
			}
			shokoGone = append(shokoGone, gone...)
		}
		if _, inClient := backend.Get(h); !inClient || o.released {
			// Released after seeding: no torrent to remove, only its placed files, the way every
			// removal treats a released record (decisions/137), handed to Shoko or not.
			p, placed := backend.Placement(h)
			if placed {
				if err := torrents.RemovePlacedFiles(p); err != nil {
					logger.Logger.Warn().Err(err).Str("hash", h).Msg("Find again: failed to delete the replaced release's files")
					continue
				}
			}
			if err := backend.ForgetPlacement(h); err != nil {
				logger.Logger.Warn().Err(err).Str("hash", h).Msg("Find again: failed to forget the replaced release's placement")
			}
			logger.Logger.Info().Str("hash", h).Str("by", newHash).Msg("Find again: removed the replaced release")
			continue
		}
		if err := RemoveTorrentWithEpisodes(fm, backend, librarian, h, RemoveTorrentOptions{}); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", h).Msg("Find again: failed to remove the replaced torrent")
			continue
		}
		logger.Logger.Info().Str("hash", h).Str("by", newHash).Msg("Find again: removed the replaced torrent")
	}
	if len(shokoGone) > 0 {
		if cfg, err := fm.LoadConfigs(); err == nil {
			// Off the job queue: a slow Shoko must not hold the organize (decisions/152).
			runOffQueue(func() { forgetInShoko(cfg, backend, shokoGone) })
		}
	}
}

// runOffQueue runs f on its own goroutine; the tests run it in line.
var runOffQueue = func(f func()) { go f() }

// forgetInShoko tells Shoko a replaced release handed to it is gone (decisions/208). Each file is
// looked up in Shoko by its name, among the files of the same size. A Shoko file with a location at
// the path the app placed it is the file the app just deleted: that location is dropped, and its
// other locations are copies, left alone. A Shoko file with no location there is where Shoko moved
// it: the app deletes it at that location (Shoko doesn't always delete its own) and drops the
// location. Only those locations leave Shoko's records: its "remove missing files" would also drop
// every file on an unplugged drive. A path a torrent the app has still places (the new release's
// file under the same name and size) is never touched.
func forgetInShoko(cfg *files.Config, backend torrents.TorrentBackend, gone []files.ReplacedFile) {
	if cfg.ShokoURL == "" {
		return
	}
	client, err := shoko.NewClient(cfg.ShokoURL, cfg.ShokoAPIKey)
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Find again: no Shoko to tell about the replaced files")
		return
	}
	placed := map[string]bool{}
	for _, p := range backend.Placements() {
		for _, f := range p.Files {
			placed[filepath.Clean(f.Path)] = true
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, f := range gone {
		if _, err := os.Stat(f.Path); err == nil {
			continue // still there: the removal failed, Shoko's record is right
		}
		locs, err := client.FileLocationsEndingWith(ctx, filepath.Base(f.Path))
		if err != nil {
			logger.Logger.Warn().Err(err).Str("file", f.Path).Msg("Find again: failed to look the replaced file up in Shoko")
			continue
		}
		byFile := map[int][]shoko.FileLocation{}
		var order []int
		for _, loc := range locs {
			if loc.AbsolutePath == "" || loc.Size != f.Size {
				continue
			}
			if _, ok := byFile[loc.FileID]; !ok {
				order = append(order, loc.FileID)
			}
			byFile[loc.FileID] = append(byFile[loc.FileID], loc)
		}
		for _, id := range order {
			var drop []shoko.FileLocation
			for _, loc := range byFile[id] {
				if filepath.Clean(cfg.AppPathFromShoko(loc.AbsolutePath)) == filepath.Clean(f.Path) {
					drop = []shoko.FileLocation{loc} // the deleted file; the others are copies
					break
				}
			}
			moved := drop == nil
			if moved {
				drop = byFile[id]
			}
			for _, loc := range drop {
				at := filepath.Clean(cfg.AppPathFromShoko(loc.AbsolutePath))
				if moved {
					if placed[at] {
						continue
					}
					st, err := os.Stat(at)
					if err == nil && st.Size() != f.Size {
						continue
					}
					if err == nil {
						if err := os.Remove(at); err != nil {
							logger.Logger.Warn().Err(err).Str("file", at).Msg("Find again: failed to delete the replaced file where Shoko moved it")
							continue
						}
					}
				}
				if err := client.ForgetFileLocation(ctx, loc.ID); err != nil {
					logger.Logger.Warn().Err(err).Str("file", at).Msg("Find again: failed to drop the replaced file from Shoko")
					continue
				}
				logger.Logger.Info().Str("file", at).Int("shoko_location", loc.ID).Msg("Find again: dropped the replaced file from Shoko")
			}
		}
	}
}

// pendingReplacedHashes are the old torrents a find again still waits to remove: no record points
// at them, but the orphan sweep must not take their files while the new release downloads
// (decisions/208).
func pendingReplacedHashes() map[string]bool {
	out := map[string]bool{}
	s := replacementStore.Load()
	if s == nil {
		return out
	}
	list, err := s.All()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the pending replacements; the orphan sweep skips this pass")
		out["*"] = true
		return out
	}
	for _, r := range list {
		for _, old := range r.Old {
			out[strings.ToLower(old.EpisodeHash)] = true
		}
	}
	return out
}

// revertReplacement is a new torrent that failed: the records it replaced are written back, so
// their torrents (still in the client) are the episodes again. A chained find again's middle
// release (replaced before it finished, files.ReplacementStore.Add) is no record's any more and no
// pending replacement's: it leaves the client with its files, or nothing would ever remove it.
// backend nil (tests without one): the middle torrents stay.
func revertReplacement(fm FileManagerInterface, backend torrents.TorrentBackend, newHash string) {
	s := replacementStore.Load()
	if s == nil {
		return
	}
	r, err := s.Take(newHash)
	if err != nil || r == nil {
		return
	}
	// One record per episode, the first: a chained find again keeps the episode's original release
	// first, and that is the one that was complete (files.ReplacementStore.Add).
	var restore []files.EpisodeStruct
	for _, old := range r.Old {
		if !slices.ContainsFunc(restore, func(e files.EpisodeStruct) bool { return e.Key() == old.Key() }) {
			restore = append(restore, old)
		}
	}
	if err := fm.UpsertEpisodes(restore); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", newHash).Msg("Find again: failed to restore the replaced episodes")
		return
	}
	logger.Logger.Info().Str("hash", newHash).Int("episodes", len(restore)).Msg("Find again: the new release failed; the replaced episodes are back")
	if backend == nil {
		return
	}
	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		return
	}
	for _, old := range r.Old {
		h := old.EpisodeHash
		if h == "" || strings.EqualFold(h, newHash) || slices.ContainsFunc(saved, func(e files.EpisodeStruct) bool { return strings.EqualFold(e.EpisodeHash, h) }) {
			continue // restored, or a pack another record still uses
		}
		if err := backend.Remove(h, false); err != nil {
			logger.Logger.Debug().Err(err).Str("hash", h).Msg("Find again: the dropped middle release was not in the client")
			continue
		}
		logger.Logger.Info().Str("hash", h).Msg("Find again: removed a release a later find again had already replaced")
	}
}

// packsKeepTheirEpisodes moves each episode a single pick took to the first chosen pack that covers
// it, and drops the singles left with no episode (decisions/200).
func packsKeepTheirEpisodes(picks []findPick, covers func(p findPick, ep int) bool) []findPick {
	out := slices.Clone(picks)
	for i := range out {
		if out[i].batch {
			continue
		}
		out[i].episodes = slices.DeleteFunc(slices.Clone(out[i].episodes), func(ep int) bool {
			j := slices.IndexFunc(out, func(p findPick) bool { return p.batch && covers(p, ep) })
			if j < 0 {
				return false
			}
			if !slices.Contains(out[j].episodes, ep) {
				out[j].episodes = append(out[j].episodes, ep)
				slices.Sort(out[j].episodes)
			}
			return true
		})
	}
	return slices.DeleteFunc(out, func(p findPick) bool { return !p.batch && len(p.episodes) == 0 })
}
