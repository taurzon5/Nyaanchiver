// Package kitsu reads Kitsu's public manga API (no key, no account) for what the book scans need
// to know about a title AniList isn't asked about: its names, its kind (manga, light novel,
// one-shot) and its volume count (decisions/294). Kitsu covers light novels and one-shots, which
// MangaDex doesn't, and its search gives the kind and the volume count, which MangaUpdates' doesn't
// (measured 2026-12-19 on 40 live release titles: Kitsu 33 found, MangaUpdates 36, MangaDex 30).
package kitsu

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is Kitsu's API; the tests point baseURL at their own server, and the sandbox
// KITSU_URL at its mock.
const DefaultBaseURL = "https://kitsu.io/api/edge"

var (
	baseURL = DefaultBaseURL
	client  = &http.Client{Timeout: 20 * time.Second}
)

// apiURL is where the requests go: KITSU_URL when set, as NYAA_URL is for Nyaa.
func apiURL() string {
	if u := os.Getenv("KITSU_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return baseURL
}

// Host is the host the requests go to: what the live tests' VPN check asks about.
func Host() string {
	u, err := url.Parse(apiURL())
	if err != nil {
		return "kitsu.io"
	}
	return u.Hostname()
}

// Manga is one Kitsu manga entry, light novels and one-shots included.
type Manga struct {
	ID string
	// Canonical is Kitsu's main title (often the romaji); English its English title, "" when it
	// has none.
	Canonical string
	English   string
	// Names are every title it has: canonical, each language's, the abbreviations. Abbreviated are
	// those last ones alone: too short to look for a followed title's releases by ("CSM").
	Names       []string
	Abbreviated []string
	// Subtype is Kitsu's kind: manga, novel, oneshot, manhwa, manhua, oel, doujin.
	Subtype string
	// Volumes is its volume count, 0 when Kitsu doesn't know it; Status is Kitsu's publishing
	// status (finished, current, hiatus…). Read the count through FinishedVolumes.
	Volumes int
	Status  string
	// Cover is its cover's address, "" for none.
	Cover string
}

// Name is the title to file it under: Kitsu's canonical title, else the English one. Not the
// English first: Kitsu's English title is often an old fan translation ("Please don't bully me,
// Nagatoro", "To Be a Power in the Shadows!"), while the canonical one is the curated main title
// (read in the live dry run of 2026-12-19).
func (m Manga) Name() string {
	if strings.TrimSpace(m.Canonical) != "" {
		return strings.TrimSpace(m.Canonical)
	}
	return strings.TrimSpace(m.English)
}

// FinishedVolumes is the volume count when the series is finished, 0 otherwise: a running series'
// count on Kitsu lags (Chainsaw Man's said 11, its first part, with 19 out).
func (m Manga) FinishedVolumes() int {
	if m.Status != "finished" {
		return 0
	}
	return m.Volumes
}

// The search cache: one entry per term, for a day, at most cacheMax terms.
const (
	cacheTTL = 24 * time.Hour
	cacheMax = 2000
)

type cacheEntry struct {
	at    time.Time
	found []Manga
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cacheEntry{}
)

// entry is one manga in Kitsu's JSON:API answers.
type entry struct {
	ID         string `json:"id"`
	Attributes struct {
		Canonical   string            `json:"canonicalTitle"`
		Titles      map[string]string `json:"titles"`
		Abbreviated []string          `json:"abbreviatedTitles"`
		Subtype     string            `json:"subtype"`
		VolumeCount *int              `json:"volumeCount"`
		Status      string            `json:"status"`
		Poster      struct {
			Small string `json:"small"`
		} `json:"posterImage"`
	} `json:"attributes"`
}

func (d entry) manga() Manga {
	a := d.Attributes
	m := Manga{ID: d.ID, Canonical: a.Canonical, Subtype: a.Subtype, Status: a.Status, Cover: a.Poster.Small, Abbreviated: a.Abbreviated}
	m.English = a.Titles["en"]
	if m.English == "" {
		m.English = a.Titles["en_us"]
	}
	if a.VolumeCount != nil {
		m.Volumes = *a.VolumeCount
	}
	m.Names = append(m.Names, a.Canonical)
	for _, t := range a.Titles {
		m.Names = append(m.Names, t)
	}
	m.Names = append(m.Names, a.Abbreviated...)
	return m
}

// get reads path of the API into out. found is false for a 404.
func get(path string, out any) (found bool, err error) {
	req, err := http.NewRequest(http.MethodGet, apiURL()+path, nil)
	if err != nil {
		return false, err
	}
	// Kitsu answers 406 to anything but its JSON:API type.
	req.Header.Set("Accept", "application/vnd.api+json")
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, json.NewDecoder(resp.Body).Decode(out)
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("status %d", resp.StatusCode)
}

// Get is one manga by its Kitsu id, from the search that showed it when it is cached; nil when Kitsu
// has none with this id.
func Get(id int) (*Manga, error) {
	key := strconv.Itoa(id)
	cacheMu.Lock()
	for _, e := range cache {
		for i := range e.found {
			if e.found[i].ID == key && time.Since(e.at) < cacheTTL {
				m := e.found[i]
				cacheMu.Unlock()
				return &m, nil
			}
		}
	}
	cacheMu.Unlock()
	var body struct {
		Data entry `json:"data"`
	}
	found, err := get("/manga/"+key, &body)
	if err != nil {
		return nil, fmt.Errorf("kitsu manga %d: %w", id, err)
	}
	if !found || body.Data.ID == "" {
		return nil, nil
	}
	m := body.Data.manga()
	return &m, nil
}

// Search is Kitsu's manga search for term, the five best hits, cached for a day.
func Search(term string) ([]Manga, error) {
	key := strings.ToLower(strings.TrimSpace(term))
	cacheMu.Lock()
	if e, ok := cache[key]; ok && time.Since(e.at) < cacheTTL {
		cacheMu.Unlock()
		return e.found, nil
	}
	cacheMu.Unlock()

	q := url.Values{}
	q.Set("filter[text]", term)
	q.Set("page[limit]", "5")
	var body struct {
		Data []entry `json:"data"`
	}
	if ok, err := get("/manga?"+q.Encode(), &body); err != nil {
		return nil, fmt.Errorf("kitsu search: %w", err)
	} else if !ok {
		return nil, fmt.Errorf("kitsu search: status %d", http.StatusNotFound)
	}
	found := make([]Manga, 0, len(body.Data))
	for _, d := range body.Data {
		found = append(found, d.manga())
	}
	cacheMu.Lock()
	if len(cache) >= cacheMax {
		clear(cache)
	}
	cache[key] = cacheEntry{at: time.Now(), found: found}
	cacheMu.Unlock()
	return found, nil
}
