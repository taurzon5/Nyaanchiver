package browser

import (
	"path/filepath"
	"testing"
	"time"
)

// gib14 is 1.4 GiB in bytes, as parseSize truncates it.
var gib14 = int64(gib14f)

var gib14f = 1.4 * float64(1<<30)

const frierenMagnet = "magnet:?xt=urn:btih:987d4cb4a6e247fd8b44fa619ad8f2274f43f0d7&dn=%5BErai-raws%5D%20Frieren%20-%2002&tr=udp%3A%2F%2Ftracker.example%3A1337"

func newTestStore(t *testing.T, days int) (*Store, *time.Time) {
	t.Helper()
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	s := NewStore(filepath.Join(t.TempDir(), "gathered.json"), func() int { return days })
	s.now = func() time.Time { return now }
	return s, &now
}

func nyaaPage() PagePost {
	return PagePost{
		URL:   "https://nyaa.si/?q=frieren",
		Title: "frieren :: Nyaa",
		Links: []Link{
			{Href: "https://nyaa.si/view/1960000", Text: "[Erai-raws] Frieren - 02"},
			{Href: frierenMagnet, Text: ""},
			{Href: "https://nyaa.si/download/1960000.torrent"},
			{Href: "https://nyaa.si/user/Erai-raws", Text: "Erai-raws"},
		},
		Releases: []ReleasePost{{
			Name: "[Erai-raws] Frieren - 02", View: "https://nyaa.si/view/1960000", Magnet: frierenMagnet,
			Torrent: "https://nyaa.si/download/1960000.torrent", Size: "1.4 GiB", Date: "1764000000",
			Seeders: 8, Leechers: 1, Category: "Anime - English-translated",
		}},
	}
}

// A Nyaa row becomes one release keyed by its Nyaa id, with what the row read; its own magnet and
// .torrent links aren't counted again; every link is kept on the page.
func TestStoreAdd_NyaaRowIsOneRelease(t *testing.T) {
	s, _ := newTestStore(t, 30)
	res := s.Add(nyaaPage())
	if res.Releases != 1 || res.NewReleases != 1 {
		t.Fatalf("result = %+v, want 1 release, 1 new", res)
	}
	got := s.List("", 0)
	if len(got.Releases) != 1 {
		t.Fatalf("releases = %+v", got.Releases)
	}
	r := got.Releases[0]
	if r.ID != "nyaa-1960000" || r.NyaaID != 1960000 || r.Magnet != frierenMagnet || r.Seeders != 8 ||
		r.SizeBytes != gib14 || r.Published == nil || r.PageTitle != "frieren :: Nyaa" {
		t.Errorf("release = %+v", r)
	}
	if len(got.Pages) != 1 || got.Pages[0].Links != 4 || got.Pages[0].Releases != 1 {
		t.Errorf("pages = %+v", got.Pages)
	}
	// Seen again: no new release, the marks stay.
	starred := true
	if _, err := s.Update(r.ID, &starred, 0); err != nil {
		t.Fatal(err)
	}
	if res := s.Add(nyaaPage()); res.NewReleases != 0 {
		t.Errorf("second visit brought %d new", res.NewReleases)
	}
	if r, _ := s.Get("nyaa-1960000"); !r.Starred {
		t.Error("the star was lost on a new visit")
	}
}

// On any other site, magnet links and .torrent links are releases, named after the magnet's dn.
func TestStoreAdd_MagnetAndTorrentLinksElsewhere(t *testing.T) {
	s, _ := newTestStore(t, 30)
	base32Magnet := "magnet:?xt=urn:btih:TB5UZNFG4JD7XC2E7JQZV2HYRCHU6PYH&dn=Other"
	s.Add(PagePost{URL: "https://example.org/", Title: "Example", Links: []Link{
		{Href: frierenMagnet, Text: "Magnet"},
		{Href: base32Magnet, Text: "dl"},
		{Href: "https://example.org/files/Some%20Show%2001.torrent", Text: ""},
		{Href: "https://example.org/about", Text: "About"},
	}})
	got := s.List("", 0)
	names := map[string]string{}
	for _, r := range got.Releases {
		names[r.ID] = r.Name
	}
	if names["btih-987d4cb4a6e247fd8b44fa619ad8f2274f43f0d7"] != "[Erai-raws] Frieren - 02" {
		t.Errorf("magnet release named %q, want its dn", names["btih-987d4cb4a6e247fd8b44fa619ad8f2274f43f0d7"])
	}
	if len(got.Releases) != 3 {
		t.Errorf("want 3 releases (two magnets, one .torrent), got %+v", got.Releases)
	}
	var torrent *Release
	for i := range got.Releases {
		if got.Releases[i].TorrentURL != "" {
			torrent = &got.Releases[i]
		}
	}
	if torrent == nil || torrent.Name != "Some Show 01.torrent" {
		t.Errorf("torrent release = %+v, want named after the file", torrent)
	}
}

// A clicked magnet goes to the top of the list, marked clicked.
func TestStoreAdd_ClickedMagnetFirst(t *testing.T) {
	s, now := newTestStore(t, 30)
	s.Add(nyaaPage())
	*now = now.Add(time.Minute)
	res := s.Add(PagePost{URL: "https://example.org/", Clicked: &ClickPost{
		Href: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Clicked", Text: "Magnet",
	}})
	if res.Clicked == nil || res.Clicked.Name != "Clicked" || res.Clicked.ClickedAt == nil {
		t.Fatalf("clicked = %+v", res.Clicked)
	}
	if first := s.List("", 0).Releases[0]; first.ID != res.Clicked.ID {
		t.Errorf("first release = %s, want the clicked one", first.ID)
	}
}

// Releases and pages older than the retention go, but a starred or sent release stays; 0 days
// keeps everything.
func TestStorePrune(t *testing.T) {
	s, now := newTestStore(t, 30)
	s.Add(nyaaPage())
	s.Add(PagePost{URL: "https://example.org/", Links: []Link{{Href: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Sent"}}})
	if _, err := s.Update("btih-0123456789abcdef0123456789abcdef01234567", nil, 21); err != nil {
		t.Fatal(err)
	}
	*now = now.AddDate(0, 0, 31)
	s.mu.Lock()
	s.pruneLocked()
	s.mu.Unlock()
	got := s.List("", 0)
	if len(got.Releases) != 1 || got.Releases[0].SentTo[0] != 21 || len(got.Pages) != 0 {
		t.Errorf("after 31 days: releases %+v, pages %+v; want only the sent release", got.Releases, got.Pages)
	}

	keep, now2 := newTestStore(t, 0)
	keep.Add(nyaaPage())
	*now2 = now2.AddDate(1, 0, 0)
	keep.mu.Lock()
	keep.pruneLocked()
	keep.mu.Unlock()
	if len(keep.List("", 0).Releases) != 1 {
		t.Error("0 days dropped a release")
	}
}

// Clear empties the pages and every release but the starred ones; Remove drops one.
func TestStoreClearAndRemove(t *testing.T) {
	s, _ := newTestStore(t, 30)
	s.Add(nyaaPage())
	s.Add(PagePost{URL: "https://example.org/", Links: []Link{{Href: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Other"}}})
	starred := true
	if _, err := s.Update("nyaa-1960000", &starred, 0); err != nil {
		t.Fatal(err)
	}
	s.Clear()
	got := s.List("", 0)
	if len(got.Releases) != 1 || got.Releases[0].ID != "nyaa-1960000" || len(got.Pages) != 0 {
		t.Fatalf("after clear: %+v", got)
	}
	if err := s.Remove("nyaa-1960000"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("nyaa-1960000"); err != ErrReleaseNotFound {
		t.Errorf("second remove: %v", err)
	}
}

// The list filters by every word of q, in a release's name or page title.
func TestStoreList_Query(t *testing.T) {
	s, _ := newTestStore(t, 30)
	s.Add(nyaaPage())
	if n := len(s.List("frieren erai", 0).Releases); n != 1 {
		t.Errorf("frieren erai: %d releases", n)
	}
	if n := len(s.List("frieren judas", 0).Releases); n != 0 {
		t.Errorf("frieren judas: %d releases", n)
	}
}

// What was saved is there after a reload.
func TestStorePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gathered.json")
	s := NewStore(path, func() int { return 0 })
	s.Add(nyaaPage())
	s.Flush()
	again := NewStore(path, func() int { return 0 })
	if r, ok := again.Get("nyaa-1960000"); !ok || r.Magnet != frierenMagnet {
		t.Errorf("reloaded: %+v, %v", r, ok)
	}
	if p, ok := again.Page("https://nyaa.si/?q=frieren"); !ok || len(p.Links) != 4 {
		t.Errorf("reloaded page: %+v, %v", p, ok)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{
		"1.4 GiB": gib14, "700 MiB": 700 << 20, "2 GB": 2e9, "12 KiB": 12 << 10, "1 TiB": 1 << 40,
		"": 0, "big": 0,
	} {
		if got := parseSize(in); got != want {
			t.Errorf("parseSize(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestInfoHash(t *testing.T) {
	if got := infoHash(frierenMagnet); got != "987d4cb4a6e247fd8b44fa619ad8f2274f43f0d7" {
		t.Errorf("hex: %q", got)
	}
	// base32 of the same 20 bytes.
	if got := infoHash("magnet:?xt=urn:btih:TB6UZNFG4JD7XC2E7JQZV2HYRCHU6PYH"); len(got) != 40 {
		t.Errorf("base32: %q", got)
	}
	if got := infoHash("magnet:?xt=urn:btmh:1220abcd"); got != "" {
		t.Errorf("v2 only: %q", got)
	}
}
