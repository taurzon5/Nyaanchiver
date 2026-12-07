package daemon

import (
	"context"
	"errors"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"hash/fnv"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
)

// ReviewsFileName is the file the review store imports once into the reviews table of the data
// dir's database (decisions/218).
const ReviewsFileName = "reviews.json"

// reviewStore is the reviews table, set once at start (SetReviewStore). Unset (tests, debug): a pass
// holds nothing.
var reviewStore atomic.Pointer[files.ReviewStore]

// SetReviewStore is called once by the daemon's main.
func SetReviewStore(s *files.ReviewStore) { reviewStore.Store(s) }

// ReviewStore is the store the API lists and decides held releases through; nil when unset.
func ReviewStore() *files.ReviewStore { return reviewStore.Load() }

// NewReviewStore builds the reviews table's store with the matcher's way of comparing two titles.
func NewReviewStore(path string) *files.ReviewStore {
	return files.NewReviewStore(path, nyaa.TitleKey)
}

// heldRow is an unsure row a pass found and the anime's episodes it was found for, or (kind
// files.HeldKindLarge) a sure one over ask_first_above_gb waiting for the user's OK (decisions/196).
type heldRow struct {
	tr       nyaa.TorrentResult
	episodes []int
	kind     string
}

// heldFor keeps an anime's unsure rows for the episodes still missing at the end of its pass, as
// held releases (decisions/172). An episode the pass downloaded from a sure release needs no review.
func heldFor(anime anilist.MediaList, rows []heldRow, missing []int) []files.HeldRelease {
	now := time.Now().UTC()
	var out []files.HeldRelease
	for _, row := range rows {
		eps := slices.DeleteFunc(slices.Clone(row.episodes), func(e int) bool { return !slices.Contains(missing, e) })
		if len(eps) == 0 || row.tr.MagnetLink == "" {
			continue
		}
		id := strconv.Itoa(anime.Media.Id) + "-"
		if n := nyaa.ParseNyaaID(row.tr.DetailURL); n > 0 {
			id += strconv.Itoa(n)
		} else {
			id += "h" + magnetHash(row.tr.MagnetLink)
		}
		out = append(out, files.HeldRelease{
			ID:         id,
			AnimeID:    anime.Media.Id,
			AnimeName:  getAnimeTitleSafe(anime),
			Cover:      anime.Media.CoverImage.Large,
			Name:       row.tr.Name,
			Title:      nyaa.ReleaseTitle(row.tr.Name),
			Magnet:     row.tr.MagnetLink,
			DetailURL:  row.tr.DetailURL,
			Size:       row.tr.Size,
			Seeders:    nyaa.ParseSeeders(row.tr.Seeders),
			UploadedAt: row.tr.Date,
			IsBatch:    row.tr.IsBatch,
			Unlabeled:  row.tr.UnlabeledPack,
			Episodes:   eps,
			HeldAt:     now,
			Kind:       row.kind,
		})
	}
	return out
}

// syncHeld writes one anime's held releases at the end of the pass, and drops the ones whose
// episodes came from elsewhere. A store error is logged: review is never a reason to fail a pass.
//
// A large download newly held sends approval_needed, once per torrent: a held one is not held
// again on the next pass, it is refreshed (decisions/196).
func syncHeld(configs *files.Config, res animeProcessResult) {
	s := reviewStore.Load()
	if s == nil || res.animeID == 0 {
		return
	}
	added, err := s.Sync(res.animeID, res.held, res.missing)
	if err != nil {
		logger.Logger.Warn().Err(err).Int("anime_id", res.animeID).Msg("Failed to save the releases held for review")
		return
	}
	notifyHeld(configs, res.animeID, added)
}

// holdLargeNow holds a click's large downloads for the user's OK at once (Find again, Get now),
// for its missing episodes only: the release the click found may not be in the stored sweep yet,
// so waiting for a check to hold it would leave To review empty until then (decisions/196).
func holdLargeNow(configs *files.Config, anime anilist.MediaList, rows []heldRow, missing []int) {
	s := reviewStore.Load()
	if s == nil || len(rows) == 0 || len(missing) == 0 {
		return
	}
	added, err := s.Hold(anime.Media.Id, heldFor(anime, rows, missing))
	if err != nil {
		logger.Logger.Warn().Err(err).Int("anime_id", anime.Media.Id).Msg("Failed to save the large download held for review")
		return
	}
	notifyHeld(configs, anime.Media.Id, added)
}

// notifyHeld logs what was newly held and sends approval_needed for the large downloads among it,
// once per release (decisions/196).
func notifyHeld(configs *files.Config, animeID int, added []files.HeldRelease) {
	unsure := 0
	var asks []notifications.Episode
	for _, h := range added {
		if h.Kind != files.HeldKindLarge {
			unsure++
			continue
		}
		logger.Logger.Info().Int("anime_id", animeID).Str("torrent", h.Name).Int64("size_bytes", h.Size).Msg("Large download held for the user's OK")
		asks = append(asks, notifications.Episode{
			AnimeID:   h.AnimeID,
			AnimeName: h.AnimeName,
			Text:      fmt.Sprintf("%s: %s (%s) waits for your OK", h.AnimeName, h.Name, notifications.Gigabytes(uint64(max(h.Size, 0)))),
		})
	}
	if unsure > 0 {
		logger.Logger.Info().Int("anime_id", animeID).Int("held", unsure).Msg("Releases held for review: close to the title but not a sure match")
	}
	if len(asks) > 0 && configs != nil {
		notifications.NotifyAll(configs, notifications.ApprovalNeeded, asks)
	}
}

// ErrReviewsUnavailable: the daemon runs without a review store.
var ErrReviewsUnavailable = errors.New("the review store is not available")

// AcceptHeld downloads a held release and keeps its title as an alias of the anime, so the next
// release named that way matches outright (decisions/172). The other held releases of the same
// title leave the list with it: they match outright now, and the next pass takes them. Returns the
// episode records written and the alias kept ("" when the anime already had it).
//
// It waits for a running check while ctx lives: the check saw the held episodes missing, so its end
// of pass would hold the accepted release again and could point the episodes at a torrent of its
// own (decisions/243).
func AcceptHeld(ctx context.Context, fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, id string) ([]files.EpisodeStruct, string, error) {
	s := reviewStore.Load()
	if s == nil {
		return nil, "", ErrReviewsUnavailable
	}
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return nil, "", ctx.Err()
	}
	defer unlock()
	h, err := s.Get(id)
	if err != nil {
		return nil, "", err
	}
	origin := files.ReleaseOriginReview
	if h.Kind == files.HeldKindLarge {
		origin = files.ReleaseOriginApproved
	}
	picked := PickedRelease{Name: h.Name, NyaaID: nyaa.ParseNyaaID(h.DetailURL), SizeBytes: h.Size, Origin: origin}

	var records []files.EpisodeStruct
	details, err := resolveAnimeDetails(fm, h.AnimeID, configs)
	if err != nil {
		return nil, "", err
	}
	if !h.IsBatch && len(h.Episodes) == 1 && !isAnimeMovie(details.mediaList) {
		ep, err := ManualDownloadEpisodeWithMagnet(fm, backend, h.AnimeID, h.Episodes[0], h.Magnet, configs, picked)
		if err != nil {
			return nil, "", err
		}
		records = []files.EpisodeStruct{ep}
	} else if records, err = acceptPack(fm, backend, configs, h, picked); err != nil {
		return nil, "", err
	}
	if len(records) > 0 {
		if err := fm.UpsertEpisodes(records); err != nil {
			return nil, "", fmt.Errorf("failed to save episodes: %w", err)
		}
	}

	// A large download already matched outright: its title is no news to the matcher.
	if h.Kind == files.HeldKindLarge {
		if _, err := s.Accepted(id); err != nil {
			logger.Logger.Warn().Err(err).Str("id", id).Msg("Failed to take the approved download off the review list")
		}
		return records, "", nil
	}
	alias := ""
	if h.Title != "" {
		added := false
		if _, err := fm.UpdateAnimeSettings(h.AnimeID, func(s *files.AnimeSettings) bool {
			added = s.AddAlias(h.Title, false, time.Now().UTC())
			return added
		}); err != nil {
			logger.Logger.Warn().Err(err).Int("anime_id", h.AnimeID).Msg("Failed to keep the accepted release's title as an alias")
		} else if added {
			alias = h.Title
		}
	}
	if _, err := s.Accepted(id); err != nil {
		logger.Logger.Warn().Err(err).Str("id", id).Msg("Failed to take the accepted release off the review list")
	}
	return records, alias, nil
}

// packCovers is which of the episodes a pack covers, on the entry's numbering axis, the way the
// pass maps a chosen pack (packSet.covering, decisions/079). detail nil reads the name's range only;
// a pack whose range stays unknown counts as covering, as in the pass.
func packCovers(axis packAxis, pack nyaa.TorrentResult, detail func(nyaa.TorrentResult) (nyaa.BatchInfo, bool), episodes []int) []int {
	set := newPackSet([]nyaa.TorrentResult{pack}, detail)
	var out []int
	for _, e := range episodes {
		if batch, _ := set.covering(axis, e); batch != nil {
			out = append(out, e)
		}
	}
	return out
}

// acceptPack adds a held pack (or movie) and records only the missing episodes it was held for
// that it covers, mapped like the pass maps a pack: an episode already downloaded keeps its own
// torrent.
func acceptPack(fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, h files.HeldRelease, picked PickedRelease) ([]files.EpisodeStruct, error) {
	if _, err := backend.Ensure(configs.CompletedAnimePath); err != nil {
		return nil, err
	}
	details, err := resolveAnimeDetails(fm, h.AnimeID, configs)
	if err != nil {
		return nil, err
	}
	target := manualTarget(configs, details.mediaList, 0, true)
	target.root = animeRoot(fm, h.AnimeID)
	hash, err := addAndPrioritize(backend, h.Magnet, h.Size, configs, target)
	if err != nil || hash == "" {
		return nil, fmt.Errorf("failed to add torrent: %w", err)
	}
	ml := details.mediaList
	now := time.Now()
	var records []files.EpisodeStruct
	if isAnimeMovie(ml) {
		records = movieMagnetRecords(ml, h.AnimeID, details.title, hash, now)
	} else {
		total := mediaTotalEpisodes(ml)
		_, part := seasonPartOf(ml.Media)
		axis := newPackAxis(ml, part, resolveSeriesIndex([]int{h.AnimeID}, nil), total)
		pack := nyaa.TorrentResult{Name: h.Name, MagnetLink: h.Magnet, DetailURL: h.DetailURL, Size: h.Size, IsBatch: true, UnlabeledPack: h.Unlabeled}
		set := newPackSet([]nyaa.TorrentResult{pack}, func(tr nyaa.TorrentResult) (nyaa.BatchInfo, bool) {
			return nyaa.PackFileRange(tr.DetailURL, total)
		})
		for _, e := range h.Episodes {
			batch, info := set.covering(axis, e)
			if batch == nil {
				continue
			}
			rec := magnetEpisodeRecord(h.AnimeID, details.title, hash, e, now, true, info.StartEpisode, info.EndEpisode)
			if info.EndEpisode > 0 {
				rec.EpisodeName = packDisplayName(details.title, info.StartEpisode, info.EndEpisode)
			}
			rec.TorrentSize = h.Size
			records = append(records, rec)
		}
	}
	picked.record(hash, h.Magnet, h.AnimeID, recordNumbers(records)...)
	return records, nil
}

// magnetHash names a held row that has no Nyaa page (only tests and pasted rows have none).
func magnetHash(magnet string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(magnet))
	return strconv.FormatUint(h.Sum64(), 16)
}

// AnimeAliases are an anime's alias names as the search uses them now: typed ones only while
// typed_aliases is on (decisions/173). The pickers' handlers pass them to the previews.
func AnimeAliases(fm FileManagerInterface, configs *files.Config, mediaID int) []string {
	settings, err := fm.LoadAnimeSettings(mediaID)
	if err != nil || settings == nil {
		return nil
	}
	return settings.MatchAliases(configs.TypedAliases)
}

// heldFromAnimeSearch keeps the anime search's unsure rows that pass the pass's own pack and
// episode filters (partitionSearchResults): each pack for the wanted episodes it covers on the
// pass's numbering axis (decisions/079), each episode the pass wants.
func heldFromAnimeSearch(configs *files.Config, anime anilist.MediaList, season *int, axis packAxis, unsure []nyaa.TorrentResult, want []int) []heldRow {
	if len(unsure) == 0 {
		return nil
	}
	packs, singles, _ := partitionSearchResults(configs, anime, season, unsure)
	var rows []heldRow
	for _, p := range packs {
		if covered := packCovers(axis, p, nil, want); len(covered) > 0 {
			rows = append(rows, heldRow{tr: p, episodes: covered})
		}
	}
	for _, s := range singles {
		if s.Episode != nil && slices.Contains(want, *s.Episode) {
			rows = append(rows, heldRow{tr: s, episodes: []int{*s.Episode}})
		}
	}
	return rows
}

// movieEpisodes is what a movie release stands for: the pending episodes, or 1.
func movieEpisodes(pending []anilist.AiringNode) []int {
	if eps := episodeNumbers(pending); len(eps) > 0 {
		return eps
	}
	return []int{1}
}

// stillMissing are the episodes the pass wanted and did not add.
func stillMissing(wanted []anilist.AiringNode, added []files.EpisodeStruct) []int {
	var out []int
	for _, ep := range wanted {
		if !slices.ContainsFunc(added, func(e files.EpisodeStruct) bool { return e.EpisodeNumber == ep.Episode }) {
			out = append(out, ep.Episode)
		}
	}
	return out
}
