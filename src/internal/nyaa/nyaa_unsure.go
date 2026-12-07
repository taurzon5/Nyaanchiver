package nyaa

import (
	"path"
	"slices"
	"strings"
)

// MatchVerdict is how sure a release name is of an anime title.
type MatchVerdict int

const (
	// MatchNone: another anime, or too far from the title to ask about.
	MatchNone MatchVerdict = iota
	// MatchUnsure: close to the title without passing titleMatchesQuery's two checks. Held for
	// review, never downloaded on its own.
	MatchUnsure
	// MatchSure: titleMatchesQuery's two checks hold.
	MatchSure
)

// unsureBand is the strip under titleMatchesQuery's bars where a name is held for review instead
// of dropped.
type unsureBand struct {
	// allPresent: with every title word in the name, unsure from this share of the Jaccard bar
	// (0.75 of 0.8 is 0.6). 0 = never.
	allPresent float64
	// missing: with a title word missing, unsure from this Jaccard. 0 = never.
	missing float64
}

var activeUnsureBand = unsureBand{allPresent: 0.75, missing: 0.5}

// matchScore is one attempt of titleMatchesQuery's measured instead of decided.
type matchScore struct {
	allPresent bool
	jaccard    float64
	bar        float64
}

func scoreTokens(torrentTokens, queryTokens []string) matchScore {
	s := matchScore{bar: jaccardThreshold(len(queryTokens))}
	if len(torrentTokens) == 0 {
		return s
	}
	set := make(map[string]bool, len(torrentTokens))
	for _, t := range torrentTokens {
		set[t] = true
	}
	s.allPresent = !slices.ContainsFunc(queryTokens, func(q string) bool { return !set[q] })
	s.jaccard = jaccardSimilarity(torrentTokens, queryTokens)
	return s
}

func (s matchScore) better(o matchScore) bool {
	if s.allPresent != o.allPresent {
		return s.allPresent
	}
	return s.jaccard > o.jaccard
}

// bestScore walks the same attempts as titleMatchesQuery (the cut name, then each second-attempt
// candidate, each retried without an optional "x") and keeps the closest.
func bestScore(torrentName string, queryTokens, titleNumbers []string, xOptional bool) matchScore {
	attempts := partsOf(torrentName).attempts(titleNumbers)
	isX := func(t string) bool { return t == "x" }
	bareQuery := slices.DeleteFunc(slices.Clone(queryTokens), isX)
	var best matchScore
	for _, tokens := range attempts {
		if s := scoreTokens(tokens, queryTokens); s.better(best) {
			best = s
		}
		if xOptional && len(bareQuery) > 0 {
			if s := scoreTokens(slices.DeleteFunc(slices.Clone(tokens), isX), bareQuery); s.better(best) {
				best = s
			}
		}
	}
	return best
}

func (b unsureBand) holds(s matchScore) bool {
	if s.allPresent {
		return b.allPresent > 0 && s.jaccard >= b.allPresent*s.bar
	}
	return b.missing > 0 && s.jaccard >= b.missing
}

// titleVerdict is titleMatchesQuery with the unsure band under it.
func titleVerdict(torrentName, query string, band unsureBand) MatchVerdict {
	if titleMatchesQuery(torrentName, query) {
		return MatchSure
	}
	q := partsOf(query)
	if cjkQuery := q.cjk; len(cjkQuery) > 0 {
		if band.holds(scoreTokens(partsOf(torrentName).cjk, cjkQuery)) {
			return MatchUnsure
		}
		return MatchNone
	}
	queryTokens, titleNumbers := q.queryWords()
	if len(queryTokens) == 0 {
		return MatchNone
	}
	if band.holds(bestScore(torrentName, queryTokens, titleNumbers, xJoinerOptional(query, queryTokens))) {
		return MatchUnsure
	}
	return MatchNone
}

// TitleSet is every name a release may match for one anime (decisions/172). Its titles (romaji,
// English, native) and aliases match outright; AniList's synonyms only hold a release for review:
// some name another entry ("Meitantei Conan: Keisaku Gakkou Hen - Wild Police Story" for Detective
// Conan), so a match on one is never a download on its own.
type TitleSet struct {
	Titles   []string
	Synonyms []string
}

// Verdict is the best verdict of a name over the set. A title with no word the matcher reads (a
// synonym in Cyrillic or Greek) is skipped: it matches nothing (decisions/250).
func (ts TitleSet) Verdict(name string) MatchVerdict {
	best := MatchNone
	for _, title := range ts.Titles {
		if !hasMatchWords(title) {
			continue
		}
		if best = max(best, titleVerdict(name, title, activeUnsureBand)); best == MatchSure {
			return best
		}
	}
	// A name carrying two of the anime's titles before the marker ("[Judas] <romaji> (<English>) -
	// S01E09"): the second dilutes the first's Jaccard. When a parenthesized group is itself one of
	// the anime's titles, the name without it gets the same look (decisions/207). A group that names
	// nothing of the anime (an arc's "(Hashira Geiko-hen)") stays, so a bare base title never takes
	// an arc's episodes.
	if rest, ok := ts.withoutTitleGroup(name); ok {
		for _, title := range ts.Titles {
			if hasMatchWords(title) && titleMatchesQuery(rest, title) {
				return MatchSure
			}
		}
	}
	for _, synonym := range ts.Synonyms {
		if hasMatchWords(synonym) && titleMatchesQuery(name, synonym) {
			return MatchUnsure
		}
	}
	return best
}

// withoutTitleGroup is name without the parenthesized groups before its episode marker that match
// one of the titles on their own; false when none does.
func (ts TitleSet) withoutTitleGroup(name string) (string, bool) {
	marker := firstMarkerIndex(name)
	if marker <= 0 {
		return "", false
	}
	head := name[:marker]
	dropped := false
	head = reParenGroup.ReplaceAllStringFunc(head, func(g string) string {
		inner := reParenGroup.FindStringSubmatch(g)[1]
		for _, title := range ts.Titles {
			if hasMatchWords(title) && len(titleTokens(inner)) > 0 && titleMatchesQuery(inner, title) {
				dropped = true
				return " "
			}
		}
		return g
	})
	if !dropped {
		return "", false
	}
	return head + name[marker:], true
}

func hasMatchWords(title string) bool {
	p := partsOf(title)
	words, _ := p.queryWords()
	return len(words) > 0 || len(p.cjk) > 0
}

// ReleaseTitle is a release name's title part, readable: the name cut at its first marker, without
// the group tag, the [..] groups and the tag-only (..) groups ("[HorribleSubs] Tokyo Ghoul re - 05
// [1080p].mkv" → "Tokyo Ghoul re"). It is what Accept keeps as an alias, so the next release named
// the same way matches outright, and what a title-wide Reject remembers (decisions/172).
func ReleaseTitle(name string) string {
	if IsVideoFile(name) {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	t := reLeadingBracket.ReplaceAllString(truncateAtFirstMarker(name), "")
	t = reBracketGroup.ReplaceAllString(t, " ")
	t = reParenGroup.ReplaceAllStringFunc(t, func(g string) string {
		if len(titleTokens(reParenGroup.FindStringSubmatch(g)[1])) == 0 && len(cjkTitleTokens(g)) == 0 {
			return " "
		}
		return g
	})
	if !strings.Contains(t, " ") {
		t = strings.NewReplacer("_", " ", ".", " ").Replace(t)
	} else {
		t = strings.ReplaceAll(t, "_", " ")
	}
	return strings.Trim(strings.Join(strings.Fields(t), " "), " -–|:~")
}

// TitleKey is what two titles are compared by: their title words, in order, both scripts; for a
// title made only of numbers, its numbers (decisions/250).
func TitleKey(title string) string {
	p := partsOf(title)
	words, _ := p.queryWords()
	return strings.Join(slices.Concat(words, p.cjk), " ")
}
