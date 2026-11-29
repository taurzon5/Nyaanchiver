package nyaa

import (
	"sync"
	"sync/atomic"
)

// nameParts is what the title check reads from a release name, whatever the query: the cut name's
// tokens, each second-attempt candidate's, and the name's words in Japanese, Chinese or Korean
// script. Working them out is regex work, nearly all of the check's cost; a search over a day of
// stored uploads judges every name against every title of every anime, so each name is worked out
// once (decisions/190).
type nameParts struct {
	cut  []string
	alts [][]string
	cjk  []string
}

// maxCachedNames bounds the cache: past it the cache starts over, which costs one round of
// tokenizing. A 30-day catch-up is about 10 000 names.
const maxCachedNames = 50000

var (
	namePartsCache atomic.Pointer[sync.Map]
	cachedNames    atomic.Int64
)

func init() { namePartsCache.Store(&sync.Map{}) }

// partsOf is name's nameParts, from the cache when already worked out. The slices are shared:
// callers clone before changing them.
func partsOf(name string) *nameParts {
	cache := namePartsCache.Load()
	if p, ok := cache.Load(name); ok {
		return p.(*nameParts)
	}
	p := &nameParts{cut: extractTitleTokens(name), cjk: cjkTitleTokens(name)}
	for _, alt := range secondAttemptCandidates(name) {
		p.alts = append(p.alts, titleTokens(alt))
	}
	if cachedNames.Add(1) > maxCachedNames {
		namePartsCache.Store(&sync.Map{})
		cachedNames.Store(1)
		cache = namePartsCache.Load()
	}
	cache.Store(name, p)
	return p
}
