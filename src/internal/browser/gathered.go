package browser

import (
	"crypto/sha1"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// The gathered list: what the gathering add-on read from the pages browsed in the app's Firefox
// (the in-app browser spec, step 4). Every page's title and links are kept; the release links among
// them (magnet, .torrent, a Nyaa listing's rows) are lifted into releases, which the web UI lists
// first and can send to an anime. Kept GatheredDays (30) days after last seen; a starred or sent
// release stays until removed.

// Limits of what one page may bring; the add-on stops at the same number of links.
const (
	maxLinksPerPage    = 3000
	maxReleasesPerPage = 1000
	maxPages           = 5000
	maxTextLen         = 500
	maxURLLen          = 8192
)

// PagePost is what the add-on posts for a page (POST /api/v1/browser/pages).
type PagePost struct {
	URL      string        `json:"url"`
	Title    string        `json:"title"`
	Links    []Link        `json:"links"`
	Releases []ReleasePost `json:"releases"`
	// Clicked is a magnet link clicked in the page.
	Clicked *ClickPost `json:"clicked,omitempty"`
}

// Link is one link of a page and its text.
type Link struct {
	Href string `json:"href"`
	Text string `json:"text,omitempty"`
}

// ReleasePost is one row of a Nyaa listing or a Nyaa torrent page, as the add-on reads it.
type ReleasePost struct {
	Name     string `json:"name"`
	View     string `json:"view"`
	Magnet   string `json:"magnet"`
	Torrent  string `json:"torrent"`
	Size     string `json:"size"`
	Date     string `json:"date"`
	Seeders  int    `json:"seeders"`
	Leechers int    `json:"leechers"`
	Category string `json:"category"`
}

// ClickPost is a clicked magnet link and the text of its row.
type ClickPost struct {
	Href    string `json:"href"`
	Text    string `json:"text"`
	Context string `json:"context"`
}

// Release is one gathered release.
type Release struct {
	// ID is "nyaa-<id>" for a Nyaa release, "btih-<info hash>" for another magnet, "url-<hash>" for
	// a .torrent link.
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Magnet     string     `json:"magnet,omitempty"`
	TorrentURL string     `json:"torrent_url,omitempty"`
	ViewURL    string     `json:"view_url,omitempty"`
	NyaaID     int        `json:"nyaa_id,omitempty"`
	Size       string     `json:"size,omitempty"`
	SizeBytes  int64      `json:"size_bytes,omitempty"`
	Seeders    int        `json:"seeders,omitempty"`
	Leechers   int        `json:"leechers,omitempty"`
	Category   string     `json:"category,omitempty"`
	Published  *time.Time `json:"published,omitempty"`
	PageURL    string     `json:"page_url"`
	PageTitle  string     `json:"page_title,omitempty"`
	FirstSeen  time.Time  `json:"first_seen"`
	LastSeen   time.Time  `json:"last_seen"`
	ClickedAt  *time.Time `json:"clicked_at,omitempty"`
	Starred    bool       `json:"starred"`
	// SentTo are the anime (AniList media ids) it was sent to, SentAt the last time.
	SentTo []int      `json:"sent_to,omitempty"`
	SentAt *time.Time `json:"sent_at,omitempty"`
}

// keep reports whether the retention spares it whatever its age.
func (r *Release) keep() bool { return r.Starred || len(r.SentTo) > 0 }

// Page is one gathered page with its links.
type Page struct {
	URL      string    `json:"url"`
	Title    string    `json:"title"`
	Seen     time.Time `json:"seen"`
	Links    []Link    `json:"links"`
	Releases int       `json:"releases"`
}

// PageSummary is a page without its links, for the list.
type PageSummary struct {
	URL      string    `json:"url"`
	Title    string    `json:"title"`
	Seen     time.Time `json:"seen"`
	Links    int       `json:"links"`
	Releases int       `json:"releases"`
}

// Gathered is what GET /api/v1/browser/gathered answers.
type Gathered struct {
	Releases []Release     `json:"releases"`
	Pages    []PageSummary `json:"pages"`
	// Total counts before the limit.
	TotalReleases int `json:"total_releases"`
	TotalPages    int `json:"total_pages"`
}

// AddResult says what a posted page brought.
type AddResult struct {
	NewReleases int      `json:"new_releases"`
	Releases    int      `json:"releases"`
	Clicked     *Release `json:"clicked,omitempty"`
}

// ErrReleaseNotFound is an id the list doesn't have.
var ErrReleaseNotFound = errors.New("no gathered release with that id")

// GatheredFile is where the gathered list lived, under the data folder, until decisions/218: now the
// gathered table of the data folder's database, one row per release ("release:<id>") and per page
// ("page:<url>"), which imports it once.
var GatheredFile = filepath.Join("browser", "gathered.json")

// Store keeps the gathered list in memory and in the gathered table, saved a few seconds after a
// change.
type Store struct {
	table *state.Table
	days  func() int
	now   func() time.Time

	mu       sync.Mutex
	releases map[string]*Release
	pages    map[string]*Page
	timer    *time.Timer
	pruned   time.Time
}

// storeFile is the old gathered.json, read only by the import.
type storeFile struct {
	Releases []*Release `json:"releases"`
	Pages    []*Page    `json:"pages"`
}

const (
	releaseRowPrefix = "release:"
	pageRowPrefix    = "page:"
)

// saveDelay is how long after a change the list is saved. A var for tests.
var saveDelay = 3 * time.Second

func parseGatheredFile(data []byte) ([]state.Row, error) {
	var f storeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return gatheredRows(f.Releases, f.Pages)
}

func gatheredRows(releases []*Release, pages []*Page) ([]state.Row, error) {
	var rows []state.Row
	for _, r := range releases {
		if r == nil || r.ID == "" {
			continue
		}
		body, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		rows = append(rows, state.Row{Key: releaseRowPrefix + r.ID, Body: body})
	}
	for _, p := range pages {
		if p == nil || p.URL == "" {
			continue
		}
		body, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		rows = append(rows, state.Row{Key: pageRowPrefix + p.URL, Body: body})
	}
	return rows, nil
}

// NewStore loads the gathered table of dataDir's database (unreadable: an empty list, logged). days
// is the retention setting, read at each prune; 0 keeps everything.
func NewStore(dataDir string, days func() int) *Store {
	path := filepath.Join(dataDir, GatheredFile)
	s := &Store{
		table: state.ForFile(path, state.Map, parseGatheredFile).InDatabaseOf(dataDir),
		days:  days, now: time.Now, releases: map[string]*Release{}, pages: map[string]*Page{},
	}
	rows, err := s.table.Rows()
	if err != nil {
		logger.Logger.Warn().Err(err).Str("path", path).Msg("Browser: the gathered list is unreadable; starting empty")
	}
	for _, row := range rows {
		var err error
		switch {
		case strings.HasPrefix(row.Key, releaseRowPrefix):
			var r Release
			if err = json.Unmarshal(row.Body, &r); err == nil && r.ID != "" {
				s.releases[r.ID] = &r
			}
		case strings.HasPrefix(row.Key, pageRowPrefix):
			var p Page
			if err = json.Unmarshal(row.Body, &p); err == nil && p.URL != "" {
				s.pages[p.URL] = &p
			}
		}
		if err != nil {
			logger.Logger.Warn().Err(err).Msg("Browser: skipped an unreadable entry of the gathered list")
		}
	}
	s.mu.Lock()
	s.pruneLocked()
	s.mu.Unlock()
	return s
}

// Add records a posted page: it replaces the page's previous visit and updates its releases.
func (s *Store) Add(p PagePost) AddResult {
	now := s.now()
	pageURL := clipURL(p.URL)
	title := clip(p.Title)
	links := make([]Link, 0, min(len(p.Links), maxLinksPerPage))
	for _, l := range p.Links {
		if len(links) == maxLinksPerPage {
			break
		}
		if l.Href == "" {
			continue
		}
		links = append(links, Link{Href: clipURL(l.Href), Text: clip(l.Text)})
	}

	found := extractReleases(p, links)
	s.mu.Lock()
	defer s.mu.Unlock()
	res := AddResult{Releases: len(found)}
	for _, r := range found {
		r.PageURL, r.PageTitle, r.LastSeen = pageURL, title, now
		if old, ok := s.releases[r.ID]; ok {
			merge(old, r)
			continue
		}
		r.FirstSeen = now
		s.releases[r.ID] = r
		res.NewReleases++
	}
	if p.Clicked != nil && strings.HasPrefix(p.Clicked.Href, "magnet:") {
		r := releaseFromMagnet(p.Clicked.Href, firstNonEmpty(p.Clicked.Context, p.Clicked.Text))
		if r != nil {
			if old, ok := s.releases[r.ID]; ok {
				r = old
			} else {
				r.PageURL, r.PageTitle, r.FirstSeen, r.LastSeen = pageURL, title, now, now
				s.releases[r.ID] = r
				res.NewReleases++
			}
			r.ClickedAt = &now
			c := *r
			res.Clicked = &c
		}
	}
	if pageURL != "" {
		s.pages[pageURL] = &Page{URL: pageURL, Title: title, Seen: now, Links: links, Releases: len(found)}
	}
	if now.Sub(s.pruned) > time.Hour {
		s.pruneLocked()
	}
	s.scheduleSaveLocked()
	return res
}

// merge refreshes a known release with what a new sighting read, keeping the user's marks.
func merge(old, r *Release) {
	old.LastSeen, old.PageURL, old.PageTitle = r.LastSeen, r.PageURL, r.PageTitle
	if r.Name != "" {
		old.Name = r.Name
	}
	for _, f := range []struct{ dst, src *string }{
		{&old.Magnet, &r.Magnet}, {&old.TorrentURL, &r.TorrentURL}, {&old.ViewURL, &r.ViewURL},
		{&old.Size, &r.Size}, {&old.Category, &r.Category},
	} {
		if *f.src != "" {
			*f.dst = *f.src
		}
	}
	if r.SizeBytes > 0 {
		old.SizeBytes = r.SizeBytes
	}
	if r.Seeders > 0 || r.Leechers > 0 {
		old.Seeders, old.Leechers = r.Seeders, r.Leechers
	}
	if r.Published != nil {
		old.Published = r.Published
	}
}

// List answers the releases (clicked first, then the latest seen) and the pages (latest first)
// whose text holds every word of q, at most limit of each (0: all).
func (s *Store) List(q string, limit int) Gathered {
	words := strings.Fields(strings.ToLower(q))
	match := func(parts ...string) bool {
		hay := strings.ToLower(strings.Join(parts, " "))
		for _, w := range words {
			if !strings.Contains(hay, w) {
				return false
			}
		}
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Gathered{Releases: []Release{}, Pages: []PageSummary{}}
	for _, r := range s.releases {
		if match(r.Name, r.PageTitle, r.Category) {
			out.Releases = append(out.Releases, *r)
		}
	}
	for _, p := range s.pages {
		if match(p.Title, p.URL) {
			out.Pages = append(out.Pages, PageSummary{URL: p.URL, Title: p.Title, Seen: p.Seen, Links: len(p.Links), Releases: p.Releases})
		}
	}
	slices.SortFunc(out.Releases, func(a, b Release) int {
		if c := laterFirst(a.ClickedAt, b.ClickedAt); c != 0 {
			return c
		}
		if c := b.LastSeen.Compare(a.LastSeen); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	slices.SortFunc(out.Pages, func(a, b PageSummary) int { return b.Seen.Compare(a.Seen) })
	out.TotalReleases, out.TotalPages = len(out.Releases), len(out.Pages)
	if limit > 0 {
		out.Releases = out.Releases[:min(limit, len(out.Releases))]
		out.Pages = out.Pages[:min(limit, len(out.Pages))]
	}
	return out
}

// laterFirst orders a set time before a missing one, and later before earlier.
func laterFirst(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return b.Compare(*a)
}

// Page answers one gathered page with its links.
func (s *Store) Page(pageURL string) (Page, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pages[pageURL]
	if !ok {
		return Page{}, false
	}
	return *p, true
}

// Get answers one release.
func (s *Store) Get(id string) (Release, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.releases[id]
	if !ok {
		return Release{}, false
	}
	return *r, true
}

// Update stars or unstars a release, or marks it sent to an anime.
func (s *Store) Update(id string, starred *bool, sentTo int) (Release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.releases[id]
	if !ok {
		return Release{}, ErrReleaseNotFound
	}
	if starred != nil {
		r.Starred = *starred
	}
	if sentTo > 0 {
		now := s.now()
		r.SentAt = &now
		if !slices.Contains(r.SentTo, sentTo) {
			r.SentTo = append(r.SentTo, sentTo)
		}
	}
	s.scheduleSaveLocked()
	return *r, nil
}

// Remove drops one release.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.releases[id]; !ok {
		return ErrReleaseNotFound
	}
	delete(s.releases, id)
	s.scheduleSaveLocked()
	return nil
}

// Clear empties the list: every page, and every release but the starred ones.
func (s *Store) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range s.releases {
		if !r.Starred {
			delete(s.releases, id)
		}
	}
	s.pages = map[string]*Page{}
	s.scheduleSaveLocked()
}

// pruneLocked drops what wasn't seen for the retention days, and the oldest pages past maxPages.
func (s *Store) pruneLocked() {
	now := s.now()
	s.pruned = now
	if days := s.days(); days > 0 {
		cutoff := now.AddDate(0, 0, -days)
		for id, r := range s.releases {
			if !r.keep() && r.LastSeen.Before(cutoff) {
				delete(s.releases, id)
			}
		}
		for u, p := range s.pages {
			if p.Seen.Before(cutoff) {
				delete(s.pages, u)
			}
		}
	}
	if len(s.pages) > maxPages {
		all := make([]*Page, 0, len(s.pages))
		for _, p := range s.pages {
			all = append(all, p)
		}
		slices.SortFunc(all, func(a, b *Page) int { return b.Seen.Compare(a.Seen) })
		for _, p := range all[maxPages:] {
			delete(s.pages, p.URL)
		}
	}
}

func (s *Store) scheduleSaveLocked() {
	if s.timer != nil {
		return
	}
	s.timer = time.AfterFunc(saveDelay, func() {
		s.mu.Lock()
		s.timer = nil
		s.mu.Unlock()
		s.Flush()
	})
}

// Flush saves the list now (the app's shutdown, tests): the rows that changed.
func (s *Store) Flush() {
	s.mu.Lock()
	releases := make([]*Release, 0, len(s.releases))
	pages := make([]*Page, 0, len(s.pages))
	for _, r := range s.releases {
		c := *r
		releases = append(releases, &c)
	}
	for _, p := range s.pages {
		c := *p
		pages = append(pages, &c)
	}
	s.mu.Unlock()
	rows, err := gatheredRows(releases, pages)
	if err == nil {
		err = s.table.Save(rows)
	}
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Browser: failed to save the gathered list")
	}
}

var (
	reNyaaView     = regexp.MustCompile(`^https?://(?:www\.)?(?:sukebei\.)?nyaa\.(?:si|land)/view/(\d+)`)
	reNyaaDownload = regexp.MustCompile(`^https?://(?:www\.)?(?:sukebei\.)?nyaa\.(?:si|land)/download/(\d+)\.torrent`)
)

// extractReleases lifts the releases out of a page: the add-on's Nyaa rows first, then every
// magnet and .torrent link not already among them.
func extractReleases(p PagePost, links []Link) []*Release {
	var out []*Release
	seen := map[string]bool{}
	add := func(r *Release) {
		if r == nil || seen[r.ID] || len(out) == maxReleasesPerPage {
			return
		}
		seen[r.ID] = true
		for _, k := range []string{r.Magnet, r.TorrentURL} {
			if k != "" {
				seen[k] = true
			}
		}
		out = append(out, r)
	}
	for _, row := range p.Releases {
		r := &Release{
			Name: clip(row.Name), Magnet: clipURL(row.Magnet), TorrentURL: clipURL(row.Torrent), ViewURL: clipURL(row.View),
			Size: clip(row.Size), SizeBytes: parseSize(row.Size), Seeders: row.Seeders, Leechers: row.Leechers,
			Category: clip(row.Category),
		}
		if ts, err := strconv.ParseInt(row.Date, 10, 64); err == nil && ts > 0 {
			t := time.Unix(ts, 0).UTC()
			r.Published = &t
		}
		if m := reNyaaView.FindStringSubmatch(r.ViewURL); m != nil {
			r.NyaaID, _ = strconv.Atoi(m[1])
		} else if m := reNyaaDownload.FindStringSubmatch(r.TorrentURL); m != nil {
			r.NyaaID, _ = strconv.Atoi(m[1])
		}
		if r.Name == "" {
			r.Name = magnetName(r.Magnet)
		}
		if r.ID = releaseID(r); r.ID != "" {
			add(r)
		}
	}
	for _, l := range links {
		if seen[l.Href] {
			continue
		}
		switch {
		case strings.HasPrefix(l.Href, "magnet:"):
			add(releaseFromMagnet(l.Href, l.Text))
		case isTorrentURL(l.Href):
			r := &Release{Name: firstNonEmpty(l.Text, torrentFileName(l.Href)), TorrentURL: l.Href}
			if m := reNyaaDownload.FindStringSubmatch(l.Href); m != nil {
				r.NyaaID, _ = strconv.Atoi(m[1])
			}
			r.ID = releaseID(r)
			add(r)
		}
	}
	return out
}

// releaseFromMagnet is a release for a bare magnet link, named after its dn (a link's text is
// often only "Magnet" or an icon), else the text.
func releaseFromMagnet(href, text string) *Release {
	r := &Release{Magnet: clipURL(href)}
	r.Name = firstNonEmpty(magnetName(href), clip(text))
	if r.ID = releaseID(r); r.ID == "" {
		return nil
	}
	return r
}

// releaseID keys a release by what names it best: its Nyaa id, its info hash, its .torrent URL.
func releaseID(r *Release) string {
	if r.NyaaID > 0 {
		return "nyaa-" + strconv.Itoa(r.NyaaID)
	}
	if h := infoHash(r.Magnet); h != "" {
		return "btih-" + h
	}
	if r.TorrentURL != "" {
		sum := sha1.Sum([]byte(r.TorrentURL))
		return "url-" + hex.EncodeToString(sum[:8])
	}
	return ""
}

// infoHash is a magnet's v1 info hash as 40 lowercase hex digits, "" when it has none.
func infoHash(magnet string) string {
	u, err := url.Parse(magnet)
	if err != nil || u.Scheme != "magnet" {
		return ""
	}
	for _, xt := range u.Query()["xt"] {
		raw, ok := strings.CutPrefix(strings.ToLower(xt), "urn:btih:")
		if !ok {
			continue
		}
		switch len(raw) {
		case 40:
			if _, err := hex.DecodeString(raw); err == nil {
				return raw
			}
		case 32:
			if b, err := base32.StdEncoding.DecodeString(strings.ToUpper(raw)); err == nil {
				return hex.EncodeToString(b)
			}
		}
	}
	return ""
}

func magnetName(magnet string) string {
	u, err := url.Parse(magnet)
	if err != nil {
		return ""
	}
	return clip(u.Query().Get("dn"))
}

func isTorrentURL(href string) bool {
	u, err := url.Parse(href)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && strings.HasSuffix(strings.ToLower(u.Path), ".torrent")
}

func torrentFileName(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	name, _ := url.PathUnescape(filepath.Base(u.Path))
	return name
}

var reSize = regexp.MustCompile(`(?i)^\s*([\d.]+)\s*([KMGT]i?B|B)\s*$`)

// parseSize reads "1.4 GiB" or "700 MB" as bytes; 0 when it can't.
func parseSize(s string) int64 {
	m := reSize.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToUpper(m[2])
	base := 1000.0
	if strings.Contains(unit, "I") {
		base = 1024
	}
	exp := strings.Index("BKMGT", unit[:1])
	for range exp {
		n *= base
	}
	return int64(n)
}

// clip trims a text to maxTextLen bytes.
func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxTextLen {
		s = s[:maxTextLen]
	}
	return s
}

// clipURL trims an address to maxURLLen bytes: long enough for a magnet with many trackers.
func clipURL(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxURLLen {
		s = s[:maxURLLen]
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
