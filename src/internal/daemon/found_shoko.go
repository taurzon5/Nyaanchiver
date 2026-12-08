package daemon

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/shoko"
)

// FOUND FILES SHOKO RECOGNIZED (decisions/270)
//
// A scanned file Shoko identified (by its hash, through AniDB) names its anime through Shoko,
// before any name is read: the file is one of Shoko's by its path inside an import folder and its
// exact size, Shoko's own episode list says which regular episode of which series it is, and the
// series is mapped to an AniList anime the way the app maps its anime to Shoko's series
// (decisions/146), read backwards: a match confirmed by hand on an anime page, else the series' MAL
// ids under MatchEntry's rules. Anything that doesn't name exactly one anime leaves the file to its
// names (animeIdentifier). The anime still only picks the search; the hashes decide the match
// (decisions/215).

// foundGuess is a found file's anime: its AniList id and the name the list shows.
type foundGuess struct {
	id   int
	name string
}

// shokoScanTimeout bounds the Shoko requests of one scan's look at Shoko (AniList's have their own).
const shokoScanTimeout = 5 * time.Minute

// shokoFoundAnime is the anime Shoko names for each of found's files it recognized, by path. nil
// with Shoko off or never fully read from this server, or when Shoko didn't answer: the names
// decide then. It writes nothing.
func shokoFoundAnime(cfg *files.Config, settings map[int]files.AnimeSettings, svc *ShokoService, found []files.FoundFile) map[string]foundGuess {
	if svc == nil || cfg == nil || len(found) == 0 || !cfg.ShokoEnabled || cfg.ShokoURL == "" || cfg.ShokoAPIKey == "" {
		return nil
	}
	known := svc.Store().Snapshot()
	// The MAL ids rule needs every series Shoko has, to see two series list one MAL id: only after
	// a full read of this very server.
	if known.URL != cfg.ShokoURL || known.LastFullSync.IsZero() {
		return nil
	}
	client, err := shoko.NewClient(cfg.ShokoURL, cfg.ShokoAPIKey)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), shokoScanTimeout)
	defer cancel()
	recognized, err := client.RecognizedFiles(ctx)
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Found files: Shoko didn't list its files; the anime are guessed from the names")
		return nil
	}
	hits := shokoFilesOf(found, recognized)
	if len(hits) == 0 {
		return nil
	}
	r := &shokoResolver{ctx: ctx, client: client, series: known.Series, settings: settings,
		episodes: map[int][]shoko.Episode{}}
	for _, sr := range known.Series {
		r.all = append(r.all, sr)
	}
	r.prepare(hits)
	out := map[string]foundGuess{}
	for path, list := range hits {
		if g, ok := r.animeOf(list); ok {
			out[path] = g
		}
	}
	logger.Logger.Info().Int("files", len(hits)).Int("resolved", len(out)).Msg("Found files: Shoko named the anime of the files it recognized")
	return out
}

// shokoFilesOf pairs each found file with the Shoko files of exactly its size one of whose
// locations its path ends with. Shoko's path is relative to its import folder, so no path map is
// needed: the folder above it is whatever each side mounts.
func shokoFilesOf(found []files.FoundFile, recognized []shoko.RecognizedFile) map[string][]shoko.RecognizedFile {
	bySize := map[int64][]shoko.RecognizedFile{}
	for _, r := range recognized {
		bySize[r.Size] = append(bySize[r.Size], r)
	}
	out := map[string][]shoko.RecognizedFile{}
	for _, f := range found {
		p := filepath.ToSlash(f.Path)
		for _, r := range bySize[f.Size] {
			if slices.ContainsFunc(r.Paths, func(rel string) bool { return pathEndsWith(p, rel) }) {
				out[f.Path] = append(out[f.Path], r)
			}
		}
	}
	return out
}

// pathEndsWith reports whether p, with slashes, ends with Shoko's relative path rel at a folder
// boundary. Shoko on Windows writes backslashes.
func pathEndsWith(p, rel string) bool {
	rel = strings.Trim(strings.ReplaceAll(rel, `\`, "/"), "/")
	return rel != "" && (p == rel || strings.HasSuffix(p, "/"+rel))
}

// shokoResolver maps Shoko's series and episodes to AniList anime for one scan. Shoko is asked for
// a series' episodes once; AniList is asked once for the whole scan (prepare).
type shokoResolver struct {
	ctx      context.Context
	client   *shoko.Client
	series   map[int]shoko.Series
	all      []shoko.Series
	settings map[int]files.AnimeSettings
	episodes map[int][]shoko.Episode
	// malAnime is AniList's anime for each MAL id of the series the scan met; a MAL id missing from
	// it (AniList doesn't know it, or didn't answer) names nothing.
	malAnime map[int][]anilist.MALAnime
	// handCounts are the AniList facts of the anime matched by hand to one of those series, and
	// handKnown false when AniList didn't answer for them: they name nothing then.
	handCounts map[int]anilist.MALFacts
	handKnown  bool
}

// prepare reads what resolving the hits needs before any file is resolved: the series the store
// doesn't know (Shoko), then in one go AniList's anime for every MAL id of every series met and the
// counts of the anime matched to them by hand. One request per 50 ids, never one per series
// (decisions/065).
func (r *shokoResolver) prepare(hits map[string][]shoko.RecognizedFile) {
	met := map[int]bool{}
	var mal []int
	for _, list := range hits {
		for _, f := range list {
			for _, s := range f.Series {
				if met[s] {
					continue
				}
				met[s] = true
				if sr, ok := r.seriesOf(s); ok {
					mal = append(mal, sr.MAL...)
				}
			}
		}
	}
	slices.Sort(mal)
	mal = slices.Compact(mal)
	if len(mal) > 0 {
		got, err := anilist.AnimeOfMALIDs(mal, anilist.PriorityCritical)
		if err != nil {
			logger.Logger.Debug().Err(err).Int("count", len(mal)).Msg("Found files: AniList didn't map Shoko's MAL ids")
		}
		r.malAnime = got
	}
	var hand []int
	for id, st := range r.settings {
		if m := st.Shoko; m != nil && !m.None && met[m.SeriesID] {
			hand = append(hand, id)
		}
	}
	if len(hand) > 0 {
		slices.Sort(hand)
		facts, err := anilist.MALFactsOf(hand, anilist.PriorityCritical)
		r.handCounts, r.handKnown = facts, err == nil
	}
}

// animeOf is the one anime every series and regular episode of these Shoko files points to; false
// when none does or more than one does, when one is a special, or when Shoko or AniList didn't
// answer.
func (r *shokoResolver) animeOf(recognized []shoko.RecognizedFile) (foundGuess, bool) {
	var got []foundGuess
	for _, f := range recognized {
		if len(f.Series) == 0 {
			return foundGuess{}, false
		}
		for _, s := range f.Series {
			numbers := r.episodeNumbers(s, f.ID)
			if len(numbers) == 0 {
				return foundGuess{}, false
			}
			for _, n := range numbers {
				g, ok := r.animeAt(s, n)
				if !ok {
					return foundGuess{}, false
				}
				if !slices.ContainsFunc(got, func(o foundGuess) bool { return o.id == g.id }) {
					got = append(got, g)
				}
			}
		}
	}
	if len(got) != 1 {
		return foundGuess{}, false
	}
	return got[0], true
}

// episodeNumbers are the regular episodes of series s the Shoko file fileID is a file of: none for a
// special or a credit, which Shoko's episode list leaves out (Client.OwnedEpisodes).
func (r *shokoResolver) episodeNumbers(s, fileID int) []int {
	eps, ok := r.episodes[s]
	if !ok {
		var err error
		if eps, err = r.client.OwnedEpisodes(r.ctx, s); err != nil {
			logger.Logger.Debug().Err(err).Int("id", s).Msg("Found files: Shoko didn't list the series' episodes")
		}
		r.episodes[s] = eps
	}
	var out []int
	for _, ep := range eps {
		if slices.ContainsFunc(ep.Files, func(f shoko.File) bool { return f.ID == fileID }) {
			out = append(out, ep.Number)
		}
	}
	return out
}

// animeAt is the AniList anime whose episode is series s's regular episode n: the one anime whose
// match set by hand covers it, else the one MAL id of the series MatchEntry matches at an offset
// that covers it, when AniList has exactly one anime for that MAL id. An anime whose series the
// user set by hand is never reached through the MAL ids.
func (r *shokoResolver) animeAt(s, n int) (foundGuess, bool) {
	var byHand []int
	for id, st := range r.settings {
		if m := st.Shoko; m != nil && !m.None && m.SeriesID == s && n-m.Offset >= 1 {
			byHand = append(byHand, id)
		}
	}
	if len(byHand) > 0 {
		if !r.handKnown {
			return foundGuess{}, false
		}
		var covers []int
		for _, id := range byHand {
			facts, ok := r.handCounts[id]
			if !ok {
				continue // no such anime on AniList
			}
			// A count of 0 is one AniList doesn't know yet (airing): every episode after the offset.
			if facts.Episodes == 0 || n-r.settings[id].Shoko.Offset <= facts.Episodes {
				covers = append(covers, id)
			}
		}
		if len(covers) != 1 {
			return foundGuess{}, false
		}
		return foundGuess{id: covers[0], name: r.handName(covers[0], s)}, true
	}

	sr, ok := r.seriesOf(s)
	if !ok || len(sr.MAL) == 0 {
		return foundGuess{}, false
	}
	count := func(mal int) (int, bool) {
		a := r.malAnime[mal]
		if len(a) != 1 || a[0].Episodes <= 0 {
			return 0, false
		}
		return a[0].Episodes, true
	}
	var hit []int
	for _, mal := range sr.MAL {
		episodes, _ := count(mal)
		m := shoko.MatchEntry(shoko.Entry{MalID: mal, Episodes: episodes}, r.all, count)
		if m.Status != shoko.Matched || m.SeriesID != s {
			continue
		}
		if e := n - m.Offset; e >= 1 && (episodes == 0 || e <= episodes) {
			hit = append(hit, mal)
		}
	}
	if len(hit) != 1 || len(r.malAnime[hit[0]]) != 1 {
		return foundGuess{}, false
	}
	a := r.malAnime[hit[0]][0]
	if st, ok := r.settings[a.ID]; ok && st.Shoko != nil {
		return foundGuess{}, false
	}
	return foundGuess{id: a.ID, name: displayTitle(a.Title)}, true
}

// handName is a hand-matched anime's name for the list: the last check's title, else the Shoko
// series' name. No AniList request, so the persisted AniList cache doesn't grow for it.
func (r *shokoResolver) handName(animeID, s int) string {
	if ml, ok := snapshotOf(animeID); ok {
		return getAnimeTitleSafe(ml)
	}
	return r.series[s].Name
}

// seriesOf is series s as the store knows it, else as Shoko answers for one imported since the
// last read.
func (r *shokoResolver) seriesOf(s int) (shoko.Series, bool) {
	if sr, ok := r.series[s]; ok {
		return sr, true
	}
	sr, err := r.client.SeriesByID(r.ctx, s)
	if err != nil {
		return shoko.Series{}, false
	}
	r.series[s] = sr
	r.all = append(r.all, sr)
	return sr, true
}
