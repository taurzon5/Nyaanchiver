package files

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// FiltersFileName is the file the filters' table imports once, next to lists.json and for the same
// reason (decisions/199, decisions/200).
const FiltersFileName = "filters.json"

// What a filter does with a field the release name doesn't state (decisions/201): the smart defaults
// of nyaa.ParseRelease (decisions/181) then the known-groups table; the smart defaults only; an
// unstated field passes; an unstated field fails any check on it.
const (
	NotStatedSmartAndGroups = "smart_and_groups"
	NotStatedSmart          = "smart"
	NotStatedPasses         = "not_stated_passes"
	NotStatedFails          = "not_stated_fails"
)

// NotStatedModes are filters_when_not_stated's values, the default first.
var NotStatedModes = []string{NotStatedSmartAndGroups, NotStatedSmart, NotStatedPasses, NotStatedFails}

// The kinds of release a filter can be limited to.
const (
	FilterKindEpisode = "episode"
	FilterKindPack    = "pack"
	FilterKindMovie   = "movie"
)

// FilterKinds are a filter's kinds.
var FilterKinds = []string{FilterKindEpisode, FilterKindPack, FilterKindMovie}

// ValueSet is one field of a filter, autobrr-style: a release passes when one of its values is in
// Match (all of Match with Logic "all", for the fields a release can hold several of) and none is
// in Except. Except wins over Match. Empty, the field checks nothing. Values compare without case;
// release groups take * and ? wildcards.
type ValueSet struct {
	Match  []string `json:"match,omitempty"`
	Except []string `json:"except,omitempty"`
	Logic  string   `json:"logic,omitempty"`
}

// IsZero reports a field that checks nothing.
func (v ValueSet) IsZero() bool { return len(v.Match) == 0 && len(v.Except) == 0 }

// NamePatterns is the whole-name check: wildcards, or Go regular expressions with Regex.
type NamePatterns struct {
	Match  []string `json:"match,omitempty"`
	Except []string `json:"except,omitempty"`
	Regex  bool     `json:"regex,omitempty"`
}

// Range bounds a number; a nil end is open.
type Range struct {
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

// IsZero reports a range that checks nothing.
func (r Range) IsZero() bool { return r.Min == nil && r.Max == nil }

// Filter is a named set of conditions on a release (decisions/200): it applies to the anime of its
// lists, and a release is taken by the highest-priority filter that accepts it. Every field set must
// pass; a field left empty matches anything.
type Filter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Lists are the ids of the lists (the lists table) whose anime the filter applies to.
	Lists    []string `json:"lists,omitempty"`
	Priority int      `json:"priority"`
	// Kinds limits the filter to episodes, packs or movies; empty is all three.
	Kinds []string `json:"kinds,omitempty"`
	// WhenNotStated is the filter's own NotStated mode; "" follows filters_when_not_stated.
	WhenNotStated string `json:"when_not_stated,omitempty"`

	Resolutions       ValueSet     `json:"resolutions,omitzero"`
	Sources           ValueSet     `json:"sources,omitzero"`
	Services          ValueSet     `json:"services,omitzero"`
	VideoCodecs       ValueSet     `json:"video_codecs,omitzero"`
	BitDepths         ValueSet     `json:"bit_depths,omitzero"`
	AudioCodecs       ValueSet     `json:"audio_codecs,omitzero"`
	AudioChannels     ValueSet     `json:"audio_channels,omitzero"`
	AudioLanguages    ValueSet     `json:"audio_languages,omitzero"`
	SubtitleLanguages ValueSet     `json:"subtitle_languages,omitzero"`
	Subtitles         ValueSet     `json:"subtitles,omitzero"`
	Containers        ValueSet     `json:"containers,omitzero"`
	ReleaseGroups     ValueSet     `json:"release_groups,omitzero"`
	Other             ValueSet     `json:"other,omitzero"`
	Releases          NamePatterns `json:"releases,omitzero"`
	SizeGBPerEpisode  Range        `json:"size_gb_per_episode,omitzero"`
	Seeders           Range        `json:"seeders,omitzero"`
}

// The values the closed fields can take; an unknown one is refused, since it would never match.
var (
	filterSubtitles = []string{"hardsub", "softsub"}
	filterOther     = []string{"uncensored", "repack", "batch", "trusted", "remake"}
)

// Validate refuses a filter with no name, an unknown kind or mode, a bad logic, an unknown subtitles
// or other value, a regex that doesn't compile, or a range whose min is over its max.
func (f Filter) Validate() error {
	if strings.TrimSpace(f.Name) == "" {
		return fmt.Errorf("a filter needs a name")
	}
	for _, k := range f.Kinds {
		if !slices.Contains(FilterKinds, k) {
			return fmt.Errorf("unknown kind %q (one of %s)", k, strings.Join(FilterKinds, ", "))
		}
	}
	if f.WhenNotStated != "" && !slices.Contains(NotStatedModes, f.WhenNotStated) {
		return fmt.Errorf("unknown when_not_stated %q (one of %s)", f.WhenNotStated, strings.Join(NotStatedModes, ", "))
	}
	for name, v := range f.valueSets() {
		if v.Logic != "" && v.Logic != "any" && v.Logic != "all" {
			return fmt.Errorf("%s: logic is \"any\" or \"all\", got %q", name, v.Logic)
		}
	}
	for _, closed := range []struct {
		name   string
		v      ValueSet
		values []string
	}{{"subtitles", f.Subtitles, filterSubtitles}, {"other", f.Other, filterOther}} {
		for _, x := range append(slices.Clone(closed.v.Match), closed.v.Except...) {
			if !slices.Contains(closed.values, strings.ToLower(x)) {
				return fmt.Errorf("%s: unknown value %q (one of %s)", closed.name, x, strings.Join(closed.values, ", "))
			}
		}
	}
	if f.Releases.Regex {
		for _, p := range append(slices.Clone(f.Releases.Match), f.Releases.Except...) {
			if _, err := regexp.Compile(p); err != nil {
				return fmt.Errorf("releases: %w", err)
			}
		}
	}
	for name, r := range map[string]Range{"size_gb_per_episode": f.SizeGBPerEpisode, "seeders": f.Seeders} {
		if r.Min != nil && r.Max != nil && *r.Min > *r.Max {
			return fmt.Errorf("%s: min is over max", name)
		}
		if (r.Min != nil && *r.Min < 0) || (r.Max != nil && *r.Max < 0) {
			return fmt.Errorf("%s: must be non-negative", name)
		}
	}
	return nil
}

// valueSets names the ValueSet fields by their JSON names.
func (f Filter) valueSets() map[string]ValueSet {
	return map[string]ValueSet{
		"resolutions": f.Resolutions, "sources": f.Sources, "services": f.Services,
		"video_codecs": f.VideoCodecs, "bit_depths": f.BitDepths, "audio_codecs": f.AudioCodecs,
		"audio_channels": f.AudioChannels, "audio_languages": f.AudioLanguages,
		"subtitle_languages": f.SubtitleLanguages, "subtitles": f.Subtitles,
		"containers": f.Containers, "release_groups": f.ReleaseGroups, "other": f.Other,
	}
}

// KnownGroup is a release group with one fixed pipeline (decisions/201): in the default "when the
// name doesn't say" mode, a field its release names leave out reads as the group's. Only groups
// whose output never varies belong here.
type KnownGroup struct {
	Group             string   `json:"group"`
	Service           string   `json:"service,omitempty"`
	Source            string   `json:"source,omitempty"`
	VideoCodec        string   `json:"video_codec,omitempty"`
	AudioCodec        string   `json:"audio_codec,omitempty"`
	AudioChannels     string   `json:"audio_channels,omitempty"`
	AudioLanguages    []string `json:"audio_languages,omitempty"`
	SubtitleLanguages []string `json:"subtitle_languages,omitempty"`
}

// DefaultKnownGroups ships SubsPlease only: CR WEB-DL, H.264, AAC 2.0, Japanese audio, English
// softsubs. ToonsHub's subtitles change with the streaming region, so it isn't one (the
// release-filters spec, §4).
func DefaultKnownGroups() []KnownGroup {
	return []KnownGroup{{
		Group: "SubsPlease", Service: "cr", Source: "web-dl", VideoCodec: "h.264",
		AudioCodec: "aac", AudioChannels: "2.0",
		AudioLanguages: []string{"ja"}, SubtitleLanguages: []string{"en"},
	}}
}

// FilterStore is the filters table, one row per filter by id (filters.json until decisions/218). Every change goes
// through it under one lock.
type FilterStore struct {
	table *state.Table
	mu    sync.Mutex
}

func filterKey(_ int, item Filter) string { return item.ID }

// NewFilterStore opens the store in the database of path's folder; path is the filters.json it imports once.
func NewFilterStore(path string) *FilterStore {
	return &FilterStore{table: state.ForFile(path, state.List, state.ParseList(filterKey))}
}

// All is the filters, in the order they were made.
func (s *FilterStore) All() ([]Filter, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *FilterStore) loadLocked() ([]Filter, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read filters: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	list, err := state.Decode[Filter](rows)
	if err != nil {
		return nil, fmt.Errorf("parse filters: %w", err)
	}
	return list, nil
}

// Update runs change over the saved filters and saves what it returns, unless it returns an error.
func (s *FilterStore) Update(change func([]Filter) ([]Filter, error)) ([]Filter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	next, err := change(list)
	if err != nil {
		return nil, err
	}
	if next == nil {
		next = []Filter{}
	}
	rows, err := state.Encode(next, filterKey)
	if err != nil {
		return nil, err
	}
	if err := s.table.Save(rows); err != nil {
		return nil, fmt.Errorf("write filters: %w", err)
	}
	return next, nil
}

// FilterID makes a stable id from a filter's name, unique against taken.
func FilterID(name string, taken func(string) bool) string {
	return slugID(name, "filter", "", taken)
}

// FindFilter is the filter with that id.
func FindFilter(list []Filter, id string) (Filter, bool) {
	i := slices.IndexFunc(list, func(f Filter) bool { return f.ID == id })
	if i < 0 {
		return Filter{}, false
	}
	return list[i], true
}
