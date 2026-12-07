package nyaa

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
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
	// cutNumbers and altNumbers are the plain numbers of the cut name and of each alt, which their
	// tokens leave out: only a title made of numbers is matched on them (decisions/250).
	cutNumbers []string
	altNumbers [][]string
	// noLetters: the text has no letter of any script ("22/7"), so its numbers are all it says.
	noLetters bool
}

// queryWords is what a title is matched on: its title words, or for a title made only of numbers
// ("22/7", "86", "009-1") those numbers, which then come back as titleNumbers (decisions/250).
// Nothing for any other title without words ("Movie 2", a Cyrillic synonym): it matches no release,
// never every release.
func (q *nameParts) queryWords() (words, titleNumbers []string) {
	if len(q.cut) > 0 {
		return q.cut, nil
	}
	if !q.noLetters {
		return nil, nil
	}
	return q.cutNumbers, q.cutNumbers
}

// withTitleNumbers is tokens plus those of numbers the title is made of. With no titleNumbers it is
// tokens itself: a number of a release name is no title word against a title with words.
func withTitleNumbers(tokens, numbers, titleNumbers []string) []string {
	if len(titleNumbers) == 0 {
		return tokens
	}
	out := slices.Clone(tokens)
	for _, n := range numbers {
		if slices.Contains(titleNumbers, n) {
			out = append(out, n)
		}
	}
	return out
}

// attempts are the token sets the title check tries in turn: the cut name, then each second-attempt
// candidate, each with the title's numbers it holds (withTitleNumbers).
func (p *nameParts) attempts(titleNumbers []string) [][]string {
	out := make([][]string, 0, 1+len(p.alts))
	out = append(out, withTitleNumbers(p.cut, p.cutNumbers, titleNumbers))
	for i, alt := range p.alts {
		out = append(out, withTitleNumbers(alt, p.altNumbers[i], titleNumbers))
	}
	return out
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
	p := &nameParts{cjk: cjkTitleTokens(name), noLetters: !strings.ContainsFunc(name, unicode.IsLetter)}
	p.cut, p.cutNumbers = extractTitleTokens(name)
	for _, alt := range secondAttemptCandidates(name) {
		words, numbers := titleWords(alt)
		p.alts = append(p.alts, words)
		p.altNumbers = append(p.altNumbers, numbers)
	}
	if cachedNames.Add(1) > maxCachedNames {
		namePartsCache.Store(&sync.Map{})
		cachedNames.Store(1)
		cache = namePartsCache.Load()
	}
	cache.Store(name, p)
	return p
}
