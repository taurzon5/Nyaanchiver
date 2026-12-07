package nyaa

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Creditless openings and endings (NCOP/NCED), which the app can take on their own into a series'
// Extras folder (decisions/211). Not menus, previews or promotional videos: IsCreditlessOrMenu is
// the wider test that keeps every one of them out of a pack's episode range.

var (
	// reEpisodeLike is a file name that numbers an episode ("Show - 12 - The Ending", "S01E12",
	// "Episode 12"): an "opening"/"ending" word or an OP/ED token in it is the episode's title, not
	// a creditless video.
	reEpisodeLike = regexp.MustCompile(`(?i)(?:\bS\d{1,2}E\d{1,4}\b|\bEp(?:isode)?\s*\d{1,4}\b|\s-\s\d{1,4}(?:v\d)?(?:\s|\.|$))`)
	// reNameSignalsOPED is a release name that says it carries creditless videos: the standalone
	// OP/ED releases and the BD batches that name their extras.
	reNameSignalsOPED = regexp.MustCompile(`(?i)(?:\bNC(?:OP|ED)\d*\b|creditless|textless|\bNC\b)`)
	// reOPEDWords are the words a creditless release adds to the title ("Frieren - Creditless OP &
	// ED"): left out of the name before the title match, whose word overlap they would sink.
	reOPEDWords   = regexp.MustCompile(`(?i)\b(?:NC(?:OP|ED)?\d*|creditless|textless|clean|OP\d*|ED\d*|openings?|endings?|and)\b|[&+]`)
	reFileOpening = regexp.MustCompile(`(?i)(?:\bNCOP\d*\b|\bopenings?\b|(?:^|[\s\[\]_\-\.])OP(?:[\s\]_\.\d]|$))`)
	reFileEnding  = regexp.MustCompile(`(?i)(?:\bNCED\d*\b|\bendings?\b|(?:^|[\s\[\]_\-\.])ED(?:[\s\]_\.\d]|$))`)
)

// IsCreditlessOPED reports a creditless opening or ending: a video named NCOP/NCED or creditless,
// or in a folder that is (NC, NCOP, NCED, Creditless). An "opening"/"ending" word or a bare OP/ED
// token counts only on a file that numbers no episode. A menu, preview, trailer or promotional
// video is never one, even in a creditless folder. parent is the folder the file sits in.
func IsCreditlessOPED(parent, name string) bool {
	if !IsVideoFile(name) {
		return false
	}
	name = strings.ReplaceAll(name, "_", " ")
	parent = strings.ReplaceAll(parent, "_", " ")
	if reFilePV.MatchString(name) || reFileMenu.MatchString(name) {
		return false
	}
	if reFileNCOPNCED.MatchString(name) || reFileCreditless.MatchString(name) || isCreditlessFolder(parent) {
		return true
	}
	if reEpisodeLike.MatchString(name) {
		return false
	}
	return reFileOpenEnding.MatchString(name) || reFileOPtoken.MatchString(name)
}

// isCreditlessFolder is isOPEDFolder without the preview and menu folders.
func isCreditlessFolder(parent string) bool {
	low := strings.ToLower(strings.TrimSpace(parent))
	switch low {
	case "nc", "ncop", "nced":
		return true
	}
	return strings.Contains(low, "creditless") || strings.Contains(low, "textless")
}

// OPEDSide says whether a creditless video is an opening ("op"), an ending ("ed"), or can't tell
// (""). The choice between torrents prefers one with both.
func OPEDSide(name string) string {
	name = strings.ReplaceAll(path.Base(name), "_", " ")
	op, ed := reFileOpening.MatchString(name), reFileEnding.MatchString(name)
	switch {
	case op && !ed:
		return "op"
	case ed && !op:
		return "ed"
	}
	return ""
}

// NameSignalsOPED reports a release name that says it carries creditless videos.
func NameSignalsOPED(name string) bool { return reNameSignalsOPED.MatchString(name) }

// OPEDFiles is the creditless openings and endings in a torrent's file list, for the anime's
// season (nil reads as 1): a file whose name or folder gives another season is left out. A file
// that gives none is the anime's, unless another creditless file of the list gives a season: the
// torrent then holds several seasons, and an unmarked file is season 1's. The paths are the
// list's own.
func OPEDFiles(files []TorrentFile, season *int) []TorrentFile {
	want := 1
	if season != nil {
		want = *season
	}
	type found struct {
		f      TorrentFile
		season int
		marked bool
	}
	var all []found
	anyMarked := false
	for _, f := range files {
		p := strings.ReplaceAll(f.Name, "\\", "/")
		dir, name := path.Split(p)
		dir = strings.TrimSuffix(dir, "/")
		parent := ""
		if dir != "" {
			parent = path.Base(dir)
		}
		if !IsCreditlessOPED(parent, name) {
			continue
		}
		s, ok := FileSeason(parent, name)
		// A season folder one level up ("Season 2/NC/NCOP.mkv", or the torrent's own "Show S2 BD").
		if !ok && strings.Contains(dir, "/") {
			s, ok = FileSeason(path.Base(path.Dir(dir)), "")
		}
		anyMarked = anyMarked || ok
		all = append(all, found{f: f, season: s, marked: ok})
	}
	var out []TorrentFile
	for _, c := range all {
		switch {
		case c.marked && c.season != want:
		case !c.marked && anyMarked && want != 1:
		default:
			out = append(out, c.f)
		}
	}
	return out
}

// opedQueries are the two searches one OP/ED search runs, on Nyaa's whole anime section (1_0: the
// standalone creditless releases sit in Anime Music Video, 1_1): the releases that name their
// creditless videos, then the BD releases, whose file lists often hold them. Nyaa reads
// "a (b|c)" as a and (b or c), measured 2026-12-01.
func opedQueries(title string) []string {
	return []string{
		title + " (NCOP|NCED|creditless|textless|NC)",
		title + " (BD|Blu-ray|BluRay|BDRip)",
	}
}

// opedSearchURL is page 1 of query over Nyaa's whole anime section, sorted by seeders.
func opedSearchURL(query string, trustedOnly bool) string {
	params := url.Values{}
	params.Set("f", filterNone)
	if trustedOnly {
		params.Set("f", filterTrustedOnly)
	}
	params.Set("c", "1_0")
	params.Set("q", query)
	params.Set("s", "seeders")
	params.Set("o", "desc")
	return fmt.Sprintf("%s/?%s", getNyaaBaseURL(), params.Encode())
}

// ScrapNyaaForOPED finds the releases that may carry the anime's creditless openings and endings:
// one page of each opedQueries search, rows whose name matches title (a sure match: an unsure one
// is never taken on its own) and passes the ignore list. The seasons are judged on the file list
// (OPEDFiles), not here: a creditless release rarely names one. It fails only when no search
// answered.
func ScrapNyaaForOPED(title string, trustedOnly bool) ([]TorrentResult, error) {
	query := strings.TrimSpace(extractSeasonFromName(title))
	if query == "" {
		return nil, nil
	}
	// The words left out of a release name are left out of the title too: kept there, "Spice and
	// Wolf" and "takt op.Destiny" had a title word no release name could hold.
	titleQuery := reOPEDWords.ReplaceAllString(query, " ")
	var results []TorrentResult
	var firstErr error
	answered := false
	for _, q := range opedQueries(query) {
		doc, err := fetchNyaaPage(opedSearchURL(q, trustedOnly))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		answered = true
		for _, r := range listRows(doc, "") {
			if r.Name == "" || ShouldIgnore(r.Name) || titleVerdict(reOPEDWords.ReplaceAllString(r.Name, " "), titleQuery, activeUnsureBand) != MatchSure {
				continue
			}
			tr := r.result(Scope{})
			tr.Category = ""
			tr.IsBatch = IsBatch(r.Name)
			results = append(results, tr)
		}
	}
	if !answered {
		return nil, firstErr
	}
	return deduplicateByMagnet(results), nil
}
