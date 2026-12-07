package nyaa

import (
	"regexp"
	"sort"
	"strings"
)

// Pre-compiled regexes used across the nyaa package.
// Compiling on first call vs at package init is a significant speedup since
// these are called inside per-torrent loops.

var (
	// Season stripping from query names
	reSeasonStrip = regexp.MustCompile(`(?i)\s+(?:season\s*\d+|s\s*\d+|\d+(?:st|nd|rd|th)\s+season|cour\s*\d+)`)

	// Batch detection patterns
	// A roman numeral closing a title, with an optional ": subtitle" (romanSequelBase).
	reRomanSeasonTitle = regexp.MustCompile(`^(.+?)\s+(II|III|IV|V|VI|VII|VIII|IX)(?:\s*:.*)?$`)

	reBatchPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\(batch\)|\[batch\]|\s+batch\s+`),
		regexp.MustCompile(`(?i)\(unofficial\s+batch\)`),
		regexp.MustCompile(`(?i)\(complete\)|\[complete\]|\s+complete\s+`),
		regexp.MustCompile(`(?i)complete\s+series|complete\s+season`),
		regexp.MustCompile(`(?i)\(season\s+\d+.*complete\)`),
		regexp.MustCompile(`(?i)\(s\d{1,2}\)|\[s\d{1,2}\]`),
		regexp.MustCompile(`(?i)\(season\s+\d+\)|\[season\s+\d+\]`),
		regexp.MustCompile(`(?i)\(\d{1,2}st\s+season\)|\(\d{1,2}nd\s+season\)|\(\d{1,2}rd\s+season\)|\(\d{1,2}th\s+season\)`),
		regexp.MustCompile(`(?i)\bseason\s+\d+\s*\([^)]*\)`),
		regexp.MustCompile(`(?i)\.s\d{1,2}\.`),
		regexp.MustCompile(`(?i)\bs\d{1,2}\s+\(.*bd`),
		regexp.MustCompile(`(?i)s\d{1,2}\s+\(1080p\)|s\d{1,2}\s+\(720p\)|s\d{1,2}\s+\(480p\)`),
		regexp.MustCompile(`(?i)s\d{1,2}\s+1080p|s\d{1,2}\s+720p`),
		regexp.MustCompile(`(?i)s\d{1,2}\.+1080p|s\d{1,2}\.+720p`),
	}

	// reBatchNumberRanges are the batch markers that are a pair of numbers, "(01-12)", "01-12",
	// "01~12". IsBatch counts a pair only when it goes up: "Mob Psycho 100 - 05" and "Level 99 - 05"
	// are a title's number before the episode (decisions/251).
	reBatchNumberRanges = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\((\d{1,4})\s*[-~]\s*(\d{1,4})\)`),
		// The end of the range can be a space, the end of the name, an extension or a bracket: requiring
		// a space let "One Piece EP 001-501" and "One Piece 001-501.mkv" through — 500-episode packs that
		// the episode search read as "episode 1" (see decisions/053).
		regexp.MustCompile(`(?i)\s(\d{2,4})\s*[-~]\s*(\d{2,4})(?:\s|$|\.|\[)`),
		regexp.MustCompile(`(?i)\s(\d{2,4})~(\d{2,4})\s`),
	}

	// Batch info extraction
	reBatchRange = regexp.MustCompile(`(?i)(\d{1,4})\s*[-~]\s*(\d{1,4})`)
	// reSeasonRangePrefix is what precedes a reBatchRange match that counts seasons, not episodes:
	// "S01-05", "Season 1-3", "Seasons 1 ~ 3". Anchored at the end of the text before the match, so
	// "S2 01-12" and "S01E01-12" (an episode range after the marker) still count.
	reSeasonRangePrefix = regexp.MustCompile(`(?i)(?:\bS|\bseasons?\s*)$`)

	// reSeasonRanges read a pack that carries several seasons: "S01-05" and "S01-S05", "Season 1-3"
	// (singular: no spaces, since "Season 2 - 07" is season 2, episode 7) and "Seasons 1 ~ 3"
	// (plural: any spacing). "S2 01-12" and "S01E01-12" are an episode range after the marker and
	// match none of them.
	reSeasonRanges = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bS(\d{1,2})-S?(\d{1,2})\b`),
		regexp.MustCompile(`(?i)\bSeason\s*(\d{1,2})[-~](\d{1,2})\b`),
		regexp.MustCompile(`(?i)\bSeasons\s*(\d{1,2})\s*(?:-|~|to|&)\s*(\d{1,2})\b`),
		// Plus lists: "S01+S02+S03" and "(Season 1+2+3+4+5+Movie)". Go keeps the LAST repetition of a
		// repeated group, which is the range's end. "Season 4 Part 03+04" is a part list, not this:
		// the plus must follow the season number itself.
		regexp.MustCompile(`(?i)\bS(\d{1,2})(?:\s*\+\s*S(\d{1,2}))+\b`),
		regexp.MustCompile(`(?i)\bSeasons?\s*(\d{1,2})(?:\s*\+\s*(\d{1,2}))+\b`),
	}

	// Movie keyword patterns
	reMovieKeywords = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\(movie\)|\[movie\]|\smovie\s`),
		regexp.MustCompile(`(?i)\(film\)|\[film\]`),
		regexp.MustCompile(`(?i)gekijouban`),
		regexp.MustCompile(`(?i)theater\s+version`),
		regexp.MustCompile(`(?i)theatrical`),
	}
	// \b is required: without it "ona" matches inside "Persona", "ova" inside "Nova", and the anime
	// title is read as an OVA marker.
	reOvaPattern     = regexp.MustCompile(`(?i)\b(ova|ona)\b|original\s+(video|net)\s+animation`)
	reSpecialPattern = regexp.MustCompile(`(?i)\(special\)|\[special\]|\sspecial\s|(tv\s+special|episode\s+sp)`)
	reHasEpisode     = regexp.MustCompile(`(?i)(-\s?\d{1,4}|episode\s*\d{1,4}|s\d{1,2}e\d{1,4})`)

	// Fansub extraction
	reFansub = regexp.MustCompile(`(?i)^\[([^\]]+)\]|^\(([^\)]+)\)`)
	// reSceneGroup is a scene-style group at the end of the name, glued to the last tag by a dash:
	// "… AAC2.0 H.264-VARYG.mkv". A spaced " - 07" is an episode, not a group.
	reSceneGroup = regexp.MustCompile(`[^\s-]-([A-Za-z][A-Za-z0-9]{1,15})(?:\.(?:mkv|mp4|avi))?\s*$`)

	// Episode number patterns (ordered by specificity)
	reEpisodePatterns = []struct {
		re   *regexp.Regexp
		desc string
	}{
		// 4 digits: long anime (One Piece 1123+). Exception: `[05]` stays at 3 digits because `[2025]` (a
		// year) is far more common than a 4-digit episode in brackets.
		{regexp.MustCompile(`(?i)S\d{1,2}E(\d{1,4})`), "S01E05"},
		{regexp.MustCompile(`(?i)\s+-\s+(\d{1,4})(?:\s|v\d+|$|\[)`), "- 05, - 05v2"},
		{regexp.MustCompile(`(?i)\s+-\s+(\d{1,4})\s*\(`), "- 05 (1080p)"},
		{regexp.MustCompile(`(?i)EP\s*(\d{1,4})\b`), "EP05"},
		{regexp.MustCompile(`(?i)Episode\s*(\d{1,4})\b`), "Episode 05"},
		{regexp.MustCompile(`(?i)\bE(\d{1,4})\b`), "E05"},
		{regexp.MustCompile(`(?i)\[(\d{1,3})\]`), "[05]"},
		{regexp.MustCompile(`(?i)\s(\d{1,4})(?:\s*v\d+)?\s*\(`), " 05 (, 05 v2 ("},
		{videoExtEpisodeRegexp(), " 05.<video ext>"},
		{regexp.MustCompile(`(?i)\s(\d{1,4})$`), " 5"},
	}

	// Season number patterns (ordered by specificity). bareNumber marks the forms whose season is a
	// bare number before the episode: seasonMatch skips one that belongs to the title.
	reSeasonPatterns = []seasonPattern{
		{regexp.MustCompile(`(?i)\bS(\d{1,2})E`), "S01E05", false},
		{regexp.MustCompile(`(?i)\bS(\d{1,2})\b`), "S01", false},
		{regexp.MustCompile(`(?i)Season\s*(\d{1,2})`), "Season 1", false},
		{regexp.MustCompile(`(?i)(\d{1,2})(?:st|nd|rd|th)\s+Season`), "1st Season", false},
		{regexp.MustCompile(`(?i)\b(\d{1,2})\s+-\s+\d{1,2}`), "2 - 07", true},
		{regexp.MustCompile(`(?i)\b(\d{1,2})\s+EP\d{1,3}`), "2 EP07", true},
	}

	// reTitleNumberBefore is what, right before a bare number, makes it the title's own number and
	// not a season (decisions/251): a word that numbers the thing it follows ("Kaiju No. 8", "Level
	// 99", "Part 2", which ExtractPart reads, "Cour 2", a part too per decisions/010), another
	// number it is joined to ("22/7", "009-1", "Ver1.1"), or nothing but the group tag: a season
	// follows a title, and a number that opens the name is the title ("86 - 05").
	reTitleNumberBefore = regexp.MustCompile(`(?i)(?:\b(?:no|nr|part|cour|level|lvl?|vol)\.?\s*|#\s*|\d[-/.])$|^\s*(?:\[[^\]]*\]\s*|\([^)]*\)\s*)?$`)

	// reCourMarker is "Cour N" as a place to CUT a torrent name (firstMarkerIndex), not as a
	// season: a cour is a part (decisions/010, ExtractPart reads it). It used to sit in
	// reSeasonPatterns, so ExtractSeason read "… Cour 2 - Eris the Goblin Slayer" (141534, the second
	// half of season 1) as season 2 and the pack path dropped every release without a season marker.
	reCourMarker = regexp.MustCompile(`(?i)Cour\s*(\d{1,2})`)

	// Roman numeral season marker, e.g. "Katainaka no Ossan, Kensei ni Naru II".
	// Tried as a fallback after reSeasonPatterns (lower confidence than an explicit
	// "Season 2"/"S2" marker) since fansub groups often release sequels using the
	// anime's own title verbatim, with no separate season marker beyond the numeral.
	// Kept out of reSeasonPatterns because that slice also drives truncateAtFirstMarker
	// (nyaa_match.go), which must not cut the title before a numeral that's part of it.
	reRomanSeason = regexp.MustCompile(`\b(II|III|IV|V|VI|VII|VIII|IX|X)\b`)

	// Resolution patterns
	reResolutionPatterns = []struct {
		re   *regexp.Regexp
		desc string
	}{
		{regexp.MustCompile(`(?i)\b(\d{3,4}p)\b`), "1080p"},
		{regexp.MustCompile(`(?i)\b(\d{3,4}x\d{3,4})\b`), "1920x1080"},
		{regexp.MustCompile(`(?i)\b(4K)\b`), "4K"},
		{regexp.MustCompile(`(?i)\b(8K)\b`), "8K"},
		{regexp.MustCompile(`(?i)\b(F?HD)\b`), "HD/FHD"},
		{regexp.MustCompile(`(?i)\b(UHD)\b`), "UHD"},
	}

	// Source patterns
	reSourcePatterns = []struct {
		re     *regexp.Regexp
		source string
	}{
		// "BD Remux" and "Blu-ray Remux" are remuxes too: read as BD, a 44.7 GiB remux ranked as an
		// encode and the BD sources list couldn't put it after one (decisions/195).
		{regexp.MustCompile(`(?i)BD[\s-]?Remux|Blu-?\s*ray[\s-]?Remux`), "BDRemux"},
		{regexp.MustCompile(`(?i)BDRip|BD\s*Ray`), "BDRip"},
		{regexp.MustCompile(`(?i)Blu-ray|Blu\s*ray`), "BD"},
		{regexp.MustCompile(`(?i)\[BD\]|\bBD\b`), "BD"},
		{regexp.MustCompile(`(?i)WEB-DL`), "WEB-DL"},
		{regexp.MustCompile(`(?i)WEBRip`), "WEBRip"},
		{regexp.MustCompile(`(?i)HDTV`), "HDTV"},
		{regexp.MustCompile(`(?i)\bTV\s*Rip|\[TV\]`), "TV"},
		{regexp.MustCompile(`(?i)DVD`), "DVD"},
	}

	// Codec patterns
	reCodecPatterns = []struct {
		re    *regexp.Regexp
		codec string
	}{
		// H.265 is HEVC's other name: ToonsHub writes "1080p BILI WEB-DL AAC2.0 H.265". Unread, it was
		// "no codec", which ties with every codec and made the sort go in circles (207329, 2026-12-01).
		{regexp.MustCompile(`(?i)HEVC|\s*x265\s*|\bh\.?265\b`), "HEVC"},
		{regexp.MustCompile(`(?i)AV1`), "AV1"},
		// AVC is H.264's other name: Erai-raws writes "[1080p CR WEB-DL AVC AAC]"; Yameii writes "H264".
		{regexp.MustCompile(`(?i)H\.?264|\s*x264\s*|\bAVC\b`), "H.264"},
		{regexp.MustCompile(`(?i)XviD`), "XviD"},
	}

	// Audio patterns
	reAudioPatterns = []struct {
		re    *regexp.Regexp
		audio string
	}{
		{regexp.MustCompile(`(?i)FLAC`), "FLAC"},
		{regexp.MustCompile(`(?i)DTS-HD`), "DTS-HD"},
		{regexp.MustCompile(`(?i)TrueHD`), "TrueHD"},
		// E-AC-3 is Dolby Digital Plus: before AC3, which would read "EAC3" as plain AC3.
		{regexp.MustCompile(`(?i)DDP|Dolby\s*Digital\s*Plus|\bE-?AC-?3`), "DDP"},
		{regexp.MustCompile(`(?i)AAC`), "AAC"},
		{regexp.MustCompile(`(?i)AC3|Dolby\s*Digital`), "AC3"},
		{regexp.MustCompile(`(?i)MP3`), "MP3"},
		// Plain DTS only when the name has no other codec: "DTS + AAC" keeps ranking as AAC, as it
		// did before DTS was read.
		{regexp.MustCompile(`(?i)\bDTS\b`), "DTS"},
		// Last: a name with Opus and another codec ranks by the other one, as before Opus was read.
		{regexp.MustCompile(`(?i)\bOpus\b`), "Opus"},
	}

	// Season/Part name stripping patterns (used to sanitize batch search queries)
	reSeasonNamePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\s+Season\s*\d+`),
		regexp.MustCompile(`(?i)\s+S\s*\d+`),
		regexp.MustCompile(`(?i)\s+\d+(?:st|nd|rd|th)\s+Season`),
		regexp.MustCompile(`(?i)\s+Cour\s*\d+`),
		regexp.MustCompile(`(?i)\s+Part\s*\d+`),
	}

	// Part/Cour number extraction (ordered by specificity)
	rePartPatterns = []struct {
		re   *regexp.Regexp
		desc string
	}{
		{regexp.MustCompile(`(?i)\|\s*Part\s*0*(\d+)`), "| Part 02"},
		{regexp.MustCompile(`(?i)\(Part\s*(\d+)\)`), "(Part 2)"},
		{regexp.MustCompile(`(?i)\[Part\s*(\d+)\]`), "[Part 2]"},
		{regexp.MustCompile(`(?i)\bPart\s*(\d+)\b`), "Part 2"},
		{regexp.MustCompile(`(?i)\bCour\s*(\d+)\b`), "Cour 2"},
	}

	// Any part/cour declaration in the name, to detect MULTIPLE ones: "(Part 1 + Part 2)" and "(Season
	// 4 Part 03+04)" are not packs of part 1/3 (see ExtractPart). The optional group covers the
	// compact form, where the second number doesn't repeat the word "Part".
	reAnyPart = regexp.MustCompile(`(?i)\b(?:part|cour)\s*0*(\d+)(?:\s*[+&]\s*0*(\d+))?`)

	// Part stripping from query names (companion to reSeasonStrip)
	rePartStrip = regexp.MustCompile(`(?i)\s+(?:part\s*\d+|cour\s*\d+)`)

	// Size parsing
	reParseSizeRe = regexp.MustCompile(`(?i)^([\d.]+)\s*([KMGT]?i?B)$`)

	// Everything that isn't a letter, digit or space, for removeSpecialCharacters. It DELETES what
	// matches ("Re:Zero" -> "rezero"); not to be confused with reMatchNonAlpha (nyaa_match.go), which
	// replaces with a space ("Re:Zero" -> "re zero"). The two normalizations differ on purpose: this
	// one builds the search query, that one tokenizes to match titles.
	reSpecialChars = regexp.MustCompile(`[^a-z0-9\s]`)

	// File-level extras for PackFileRange min-max. hasMovieMarker is too wide on a file name
	// ("Special Training!"). Immediate parent folder only: the torrent root is often
	// "(S1 + OVA + Specials)".
	reFileNCOPNCED   = regexp.MustCompile(`(?i)\bNC(?:OP|ED)\d*\b`)
	reFileOpenEnding = regexp.MustCompile(`(?i)\b(?:opening|ending)s?\b`)
	reFileCreditless = regexp.MustCompile(`(?i)creditless`)
	reFileOPtoken    = regexp.MustCompile(`(?i)(?:^|[\s\[\]_\-\.])(?:OP|ED)(?:[\s\]_\.\d]|$)`)
	reFilePV         = regexp.MustCompile(`(?i)\b(?:PV|preview|trailer|teaser)\d*\b`)
	reFileMenu       = regexp.MustCompile(`(?i)\b(?:bd\s*)?menus?\b`)
	reFileOVA        = regexp.MustCompile(`(?i)\b(?:ova|oad|ona)\d*\b`)
	reFileS00E       = regexp.MustCompile(`(?i)S00E`)
	reFileFracEp     = regexp.MustCompile(`(?i)(?:S\d{1,2}E|\s-\s+|\bE|\bEpisode\s+|\s)(\d{1,3}\.(?:25|5|50|75))\b`)
	// Guardian Fitz / Erai-raws " - 00". Does not eat 001 of a long series.
	reFileE00 = regexp.MustCompile(`(?i)(?:S\d{1,2}E00\b|\bE00\b|\s-\s+00(?:\s|v\d+|$|\[|\.))`)
)

// videoExtEpisodeRegexp is the " 05.mkv" pattern over every key of videoExtensions. Built from the
// map so a new extension cannot number in IsVideoFile and stay unnumbered here. The dash terminator
// stays without `\.`: `- 17.5 (OVA)` would then parse as 17.
func videoExtEpisodeRegexp() *regexp.Regexp {
	exts := make([]string, 0, len(videoExtensions))
	for ext := range videoExtensions {
		exts = append(exts, regexp.QuoteMeta(strings.TrimPrefix(ext, ".")))
	}
	sort.Strings(exts)
	return regexp.MustCompile(`(?i)\s(\d{1,4})\.(?:` + strings.Join(exts, "|") + `)`)
}

// seasonPattern is one form of season marker in a release name.
type seasonPattern struct {
	re   *regexp.Regexp
	desc string
	// bareNumber: the season is a number standing alone before the episode ("Machikado Mazoku 2 -
	// 07"), which can also be the title's own number.
	bareNumber bool
}

// seasonMatch is the submatch indices of p's first match in name that is a season marker, nil when
// there is none. A bare number the title owns ("Kaiju No. 8 - 05", "22/7 - 05") is skipped and the
// search goes on past it (decisions/251).
func seasonMatch(p seasonPattern, name string) []int {
	if !p.bareNumber {
		return p.re.FindStringSubmatchIndex(name)
	}
	for _, loc := range p.re.FindAllStringSubmatchIndex(name, -1) {
		if !reTitleNumberBefore.MatchString(name[:loc[2]]) {
			return loc
		}
	}
	return nil
}
