package daemon

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// needsAsk reports whether the pass must ask before adding tr: ask_first is on and tr is bigger
// than ask_first_above_gb (decisions/196). A size that couldn't be read (0) doesn't ask, the same
// rule as the size ceilings.
func needsAsk(configs *files.Config, tr nyaa.TorrentResult) bool {
	return configs != nil && configs.AskFirst && configs.AskFirstAboveGB > 0 && tr.Size > int64(configs.AskFirstAboveGB*(1<<30))
}

// skippedByUser reports a release the user skipped for the anime (Skip on a large download, a
// remembered Reject): the pass leaves it out so the next candidate goes (decisions/196).
func skippedByUser(animeID int, tr nyaa.TorrentResult) bool {
	return reviewStore.Load().Skipped(animeID, tr.Name)
}

// withoutUserSkipped drops the releases the user skipped, before a pack is chosen: the next pack
// gets the window, not the one skipped.
func withoutUserSkipped(animeID int, results []nyaa.TorrentResult) []nyaa.TorrentResult {
	out := results[:0:0]
	for _, tr := range results {
		if !skippedByUser(animeID, tr) {
			out = append(out, tr)
		}
	}
	return out
}

// askFirst splits an episode's ranked candidates by ask_first_above_gb (decisions/196). The best
// candidate that isn't skipped decides: over the size, it is returned as ask and nothing is kept —
// the episode waits for the user's OK instead of taking a smaller release. Under it, the candidates
// under the size are kept, in order; a large one further down is never added without an OK. skipped
// counts the candidates the user skipped.
func askFirst(configs *files.Config, animeID int, candidates []nyaa.TorrentResult) (kept []nyaa.TorrentResult, ask *nyaa.TorrentResult, skipped int) {
	for _, tr := range candidates {
		if skippedByUser(animeID, tr) {
			skipped++
			continue
		}
		if needsAsk(configs, tr) {
			if len(kept) == 0 {
				return nil, &tr, skipped
			}
			continue
		}
		kept = append(kept, tr)
	}
	return kept, nil, skipped
}
