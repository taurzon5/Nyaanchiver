package nyaa

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"

	"github.com/PuerkitoBio/goquery"
)

// Row is one upload as a Nyaa page lists it, before any search decides whether it belongs to an
// anime. Every search reads its pages into rows and judges them one by one (fetchSearchPages); the
// daily sweep stores them, so a later search can judge the same rows again without going online
// (Offline, decisions/190).
type Row struct {
	// ID is the upload's number on Nyaa (/view/<id>): it only grows, so the sweep remembers the
	// newest one it read and stops there the next time.
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Magnet    string    `json:"magnet"`
	Size      int64     `json:"size,omitempty"`
	Seeders   string    `json:"seeders"`
	Leechers  int       `json:"leechers,omitempty"`
	Date      time.Time `json:"date"`
	Trusted   bool      `json:"trusted,omitempty"`
	Remake    bool      `json:"remake,omitempty"`
	DetailURL string    `json:"detail_url,omitempty"`
	// Category is the app's name of the Nyaa category the row was listed in (CategoryEnglish…).
	Category string `json:"category"`
}

// result is the row as a search result of scope, before the search fills in what it parsed from
// the name.
func (r Row) result(scope Scope) TorrentResult {
	return TorrentResult{
		Name:       r.Name,
		Date:       r.Date,
		Seeders:    r.Seeders,
		Leechers:   r.Leechers,
		MagnetLink: r.Magnet,
		Size:       r.Size,
		DetailURL:  r.DetailURL,
		Trusted:    r.Trusted,
		Remake:     r.Remake,
		Category:   scope.category(),
	}
}

// listRows reads a listing or search page's rows, in the page's order.
func listRows(doc *goquery.Document, category string) []Row {
	sel := doc.Find(".torrent-list tbody tr")
	rows := make([]Row, 0, sel.Length())
	sel.Each(func(_ int, s *goquery.Selection) {
		rows = append(rows, rowFromSelection(s, category))
	})
	return rows
}

// rowFromSelection reads one <tr>. The cells by position: 1 the name (and a comments link, left
// out), 2 the .torrent and magnet links, 3 the size, 4 the upload time (its data-timestamp, else
// its text), 5 seeders, 6 leechers. The row's class says trusted (success) or remake (danger).
func rowFromSelection(s *goquery.Selection, category string) Row {
	cells := s.Find("td")
	link := cells.Eq(1).Find("a").Not(".comments")
	r := Row{
		Name:      strings.TrimSpace(link.Text()),
		Magnet:    cells.Eq(2).Find("a").Eq(1).AttrOr("href", ""),
		Size:      parseSize(strings.TrimSpace(cells.Eq(3).Text())),
		Seeders:   strings.TrimSpace(cells.Eq(5).Text()),
		Leechers:  ParseSeeders(strings.TrimSpace(cells.Eq(6).Text())),
		DetailURL: detailURL(link.AttrOr("href", "")),
		Category:  category,
	}
	r.ID = viewID(link.AttrOr("href", ""))
	dateCell := cells.Eq(4)
	if ts, err := strconv.ParseInt(dateCell.AttrOr("data-timestamp", ""), 10, 64); err == nil && ts > 0 {
		r.Date = time.Unix(ts, 0).UTC()
	} else if d, err := parseNyaaDate(strings.TrimSpace(dateCell.Text())); err == nil {
		r.Date = d
	}
	class := " " + s.AttrOr("class", "") + " "
	r.Trusted = strings.Contains(class, " success ")
	r.Remake = strings.Contains(class, " danger ")
	return r
}

// viewID is the number in a /view/<id> link (absolute or not), 0 when there is none.
func viewID(href string) int64 {
	i := strings.LastIndex(href, "/view/")
	if i < 0 {
		return 0
	}
	id, err := strconv.ParseInt(strings.TrimRight(href[i+len("/view/"):], "/"), 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// Offline is rows already read from Nyaa, by category: a scope carrying it (Scope.WithOffline)
// judges these rows instead of fetching pages. One search then reads every row of its category, so
// the rows should be a day or a few, not a month, on every check (decisions/190).
type Offline struct {
	byCategory map[string][]Row
}

// NewOffline groups rows by category.
func NewOffline(rows []Row) *Offline {
	o := &Offline{byCategory: map[string][]Row{}}
	for _, r := range rows {
		c := r.Category
		if c == "" {
			c = CategoryEnglish
		}
		o.byCategory[c] = append(o.byCategory[c], r)
	}
	return o
}

// Len is how many rows it holds.
func (o *Offline) Len() int {
	if o == nil {
		return 0
	}
	n := 0
	for _, rows := range o.byCategory {
		n += len(rows)
	}
	return n
}

// rows is what a search in scope reads: its category's rows, the trusted ones only when the scope
// keeps those (Nyaa's f=2 does the same online).
func (o *Offline) rows(scope Scope) []Row {
	all := o.byCategory[scope.category()]
	if !scope.TrustedOnly {
		return all
	}
	out := make([]Row, 0, len(all))
	for _, r := range all {
		if r.Trusted {
			out = append(out, r)
		}
	}
	return out
}

// WithOffline is the scope reading o's rows instead of Nyaa. nil reads Nyaa.
func (sc Scope) WithOffline(o *Offline) Scope {
	sc.offline = o
	return sc
}

// IsOffline reports a scope that reads stored rows.
func (sc Scope) IsOffline() bool { return sc.offline != nil }

// CategoryCode is a category's c= value, English-translated for an unknown name.
func CategoryCode(category string) string { return Scope{Category: category}.code() }

// listingURL is a category's plain listing, newest upload first: every uploader (trusted is a
// row's class), no query. Unlike a search, it isn't cut at 1000 results (measured 2026-11-29: page
// 100 answered with uploads from 39 days back).
// listingCode is a category's c= value: a Literature one's (decisions/231), else the anime one's.
func listingCode(category string) string {
	if code, ok := literatureCodes[category]; ok {
		return code
	}
	return CategoryCode(category)
}

func listingURL(category string, page int) string {
	params := url.Values{}
	params.Set("f", filterNone)
	params.Set("c", listingCode(category))
	params.Set("q", "")
	params.Set("s", "id")
	params.Set("o", "desc")
	if page > 1 {
		params.Set("p", strconv.Itoa(page))
	}
	return fmt.Sprintf("%s/?%s", getNyaaBaseURL(), params.Encode())
}

// maxListingPages bounds one category's read: 80 days of English-translated, the busiest
// category, at about 2.5 pages a day, past the longest catch-up (60 days).
const maxListingPages = 200

// ReadListing reads category's listing, newest first, page by page, and returns the uploads newer
// than afterID and not older than notBefore (zero: no bound), newest first, and how many pages it
// fetched. It stops at the first row past either bound, so a day costs the pages that day takes
// (about 2–3 for English-translated).
//
// Any page failing fails the whole read: the rows read so far would leave a hole between them and
// afterID, and the sweep would remember a newest id with uploads missing below it.
func ReadListing(category string, afterID int64, notBefore time.Time) ([]Row, int, error) {
	var out []Row
	// lowest is the oldest id read so far: an upload that arrives mid-read pushes every row down,
	// so the next page starts with rows already read, which are skipped.
	var lowest int64
	for page := 1; page <= maxListingPages; page++ {
		doc, err := fetchNyaaPage(listingURL(category, page))
		if err != nil {
			return nil, page, fmt.Errorf("reading %s listing page %d: %w", category, page, err)
		}
		rows := listRows(doc, category)
		if len(rows) == 0 {
			return out, page, nil
		}
		for _, r := range rows {
			if r.ID == 0 {
				continue
			}
			if lowest != 0 && r.ID >= lowest {
				continue
			}
			if r.ID <= afterID || (!notBefore.IsZero() && r.Date.Before(notBefore)) {
				return out, page, nil
			}
			out = append(out, r)
			lowest = r.ID
		}
	}
	logger.Logger.Warn().Str("category", category).Int("pages", maxListingPages).
		Msg("Nyaa listing read stopped at its page ceiling")
	return out, maxListingPages, nil
}

// feedURL is a category's RSS feed: its 75 newest uploads, every uploader.
func feedURL(category string) string {
	params := url.Values{}
	params.Set("page", "rss")
	params.Set("f", filterNone)
	params.Set("c", CategoryCode(category))
	return fmt.Sprintf("%s/?%s", getNyaaBaseURL(), params.Encode())
}

// nyaaTrackers are the trackers Nyaa's own magnets list, in its order: the feed gives only the
// info hash, so its magnet is built the way the listing's is.
var nyaaTrackers = []string{
	"http://nyaa.tracker.wf:7777/announce",
	"udp://open.stealth.si:80/announce",
	"udp://tracker.opentrackr.org:1337/announce",
	"udp://exodus.desync.com:6969/announce",
	"udp://tracker.torrent.eu.org:451/announce",
}

type feedItem struct {
	Title    string `xml:"title"`
	GUID     string `xml:"guid"`
	PubDate  string `xml:"pubDate"`
	Seeders  string `xml:"https://nyaa.si/xmlns/nyaa seeders"`
	Leechers string `xml:"https://nyaa.si/xmlns/nyaa leechers"`
	InfoHash string `xml:"https://nyaa.si/xmlns/nyaa infoHash"`
	Size     string `xml:"https://nyaa.si/xmlns/nyaa size"`
	Trusted  string `xml:"https://nyaa.si/xmlns/nyaa trusted"`
	Remake   string `xml:"https://nyaa.si/xmlns/nyaa remake"`
}

type feed struct {
	Items []feedItem `xml:"channel>item"`
}

// ReadFeed reads category's RSS feed, newest first: the right-away download's source for an airing
// episode (decisions/193). One request, through the same request gap as every Nyaa page.
func ReadFeed(category string) ([]Row, error) {
	waitForRequestSlot()
	u := feedURL(category)
	logger.Logger.Debug().Str("url", u).Msg("Fetching Nyaa RSS feed")
	resp, err := httpGet(u)
	if err != nil {
		return nil, fmt.Errorf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &nyaaHTTPError{Status: resp.StatusCode}
	}
	return parseFeed(resp.Body, category)
}

func parseFeed(body io.Reader, category string) ([]Row, error) {
	var f feed
	if err := xml.NewDecoder(body).Decode(&f); err != nil {
		return nil, fmt.Errorf("failed to parse the RSS feed: %v", err)
	}
	rows := make([]Row, 0, len(f.Items))
	for _, it := range f.Items {
		hash := strings.ToLower(strings.TrimSpace(it.InfoHash))
		name := strings.TrimSpace(it.Title)
		if hash == "" || name == "" {
			continue
		}
		r := Row{
			ID:        viewID(it.GUID),
			Name:      name,
			Magnet:    feedMagnet(hash, name),
			Size:      parseSize(strings.TrimSpace(it.Size)),
			Seeders:   strings.TrimSpace(it.Seeders),
			Leechers:  ParseSeeders(strings.TrimSpace(it.Leechers)),
			DetailURL: strings.TrimSpace(it.GUID),
			Trusted:   strings.EqualFold(strings.TrimSpace(it.Trusted), "yes"),
			Remake:    strings.EqualFold(strings.TrimSpace(it.Remake), "yes"),
			Category:  category,
		}
		if d, err := time.Parse(time.RFC1123Z, strings.TrimSpace(it.PubDate)); err == nil {
			r.Date = d.UTC()
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// feedMagnet is the magnet Nyaa's listing would give the upload.
func feedMagnet(hash, name string) string {
	var b strings.Builder
	b.WriteString("magnet:?xt=urn:btih:")
	b.WriteString(hash)
	b.WriteString("&dn=")
	b.WriteString(url.PathEscape(name))
	for _, tr := range nyaaTrackers {
		b.WriteString("&tr=")
		b.WriteString(url.QueryEscape(tr))
	}
	return b.String()
}
