package daemon

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/shoko"
)

// foundShokoServer answers like Shoko v5.3.3 for four series: Frieren (its shorts' MAL id listed
// too), two series sharing one MAL id, and one the user matched by hand. Its files: Frieren's
// episode 3 (with a Windows path), a file of a shared series, a Frieren file that is no regular
// episode, and the hand-matched series' episode 2.
func foundShokoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v3/Series":
			io.WriteString(w, `{"Total":4,"List":[`+
				`{"IDs":{"ID":1,"AniDB":17617,"MAL":[52991,56885]},"Name":"Sousou no Frieren","Sizes":{"Total":{"Episodes":28}}},`+
				`{"IDs":{"ID":2,"AniDB":2,"MAL":[500]},"Name":"Shared A","Sizes":{"Total":{"Episodes":12}}},`+
				`{"IDs":{"ID":3,"AniDB":3,"MAL":[500]},"Name":"Shared B","Sizes":{"Total":{"Episodes":12}}},`+
				`{"IDs":{"ID":4,"AniDB":4,"MAL":[600]},"Name":"By Hand","Sizes":{"Total":{"Episodes":12}}}]}`)
		case "/api/v3/File":
			io.WriteString(w, `{"Total":4,"List":[`+
				`{"ID":10,"Size":19,"Imported":"2026-11-01T00:00:00Z","Locations":[{"RelativePath":"Frieren\\third.mkv","IsAccessible":true}],"SeriesIDs":[{"SeriesID":{"ID":1}}]},`+
				`{"ID":11,"Size":20,"Imported":"2026-11-01T00:00:00Z","Locations":[{"RelativePath":"Shared/x.mkv","IsAccessible":true}],"SeriesIDs":[{"SeriesID":{"ID":2}}]},`+
				`{"ID":12,"Size":21,"Imported":"2026-11-01T00:00:00Z","Locations":[{"RelativePath":"Special/sp.mkv","IsAccessible":true}],"SeriesIDs":[{"SeriesID":{"ID":1}}]},`+
				`{"ID":13,"Size":22,"Imported":"2026-11-01T00:00:00Z","Locations":[{"RelativePath":"Hand/h.mkv","IsAccessible":true}],"SeriesIDs":[{"SeriesID":{"ID":4}}]}]}`)
		case "/api/v3/Series/1/Episode":
			io.WriteString(w, `{"Total":1,"List":[{"AniDB":{"Type":"Episode","EpisodeNumber":3},"Files":[{"ID":10,"Size":19}]}]}`)
		case "/api/v3/Series/2/Episode":
			io.WriteString(w, `{"Total":1,"List":[{"AniDB":{"Type":"Episode","EpisodeNumber":1},"Files":[{"ID":11,"Size":20}]}]}`)
		case "/api/v3/Series/4/Episode":
			io.WriteString(w, `{"Total":1,"List":[{"AniDB":{"Type":"Episode","EpisodeNumber":2},"Files":[{"ID":13,"Size":22}]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// foundShokoScan is a folder of the files foundShokoServer knows, plus one of another size under a
// path ending like Frieren's, and the Shoko service fully read from that server. The anime 777 is
// matched by hand to series 4 and was in the last check.
type foundShokoScan struct {
	store                                     *files.FoundStore
	svc                                       *ShokoService
	cfg                                       *files.Config
	settings                                  map[int]files.AnimeSettings
	folder                                    string
	frieren, shared, special, hand, otherSize string
}

func newFoundShokoScan(t *testing.T) foundShokoScan {
	t.Helper()
	s := foundShokoScan{store: withFoundStore(t)}
	RememberCheckedAnimes([]anilist.MediaList{foundAnime(777, "Picked By Hand", 12)})
	srv := foundShokoServer(t)
	s.svc = NewShokoService(t.TempDir())
	client, err := shoko.NewClient(srv.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Store().Sync(context.Background(), client, srv.URL, nil, nil, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.cfg = &files.Config{ShokoEnabled: true, ShokoURL: srv.URL, ShokoAPIKey: "key"}
	s.settings = map[int]files.AnimeSettings{777: {Shoko: &files.ShokoMatch{SeriesID: 4}}}
	s.folder = t.TempDir()
	s.frieren = filepath.Join(s.folder, "Frieren", "third.mkv")
	s.shared = filepath.Join(s.folder, "Shared", "x.mkv")
	s.special = filepath.Join(s.folder, "Special", "sp.mkv")
	s.hand = filepath.Join(s.folder, "Hand", "h.mkv")
	s.otherSize = filepath.Join(s.folder, "Elsewhere", "Frieren", "third.mkv")
	for path, size := range map[string]int{s.frieren: 19, s.shared: 20, s.special: 21, s.hand: 22, s.otherSize: 18} {
		writeFile(t, path, strings.Repeat("x", size))
	}
	return s
}

func (s foundShokoScan) scan(t *testing.T) {
	t.Helper()
	byShoko := func(found []files.FoundFile) map[string]foundGuess {
		return shokoFoundAnime(s.cfg, s.settings, s.svc, found)
	}
	if _, err := scanFoundFolder(s.store, &mockFileManagerForEpisodes{}, nil, s.folder, nil, nil, byShoko); err != nil {
		t.Fatal(err)
	}
}

// A scanned file Shoko recognized takes its anime from Shoko, even when its names say nothing: the
// file by its path in Shoko's import folder and its exact size, its regular episode from Shoko, the
// series through its MAL ids (Frieren, not its shorts) or a match the user set by hand. A series
// two Shoko series share a MAL id with, a file that is no regular episode and a file of another
// size are left to the names. AniList is asked once for every series met, not once per series
// (decisions/270).
func TestScanFoundFolder_TakesTheAnimeShokoRecognized(t *testing.T) {
	s := newFoundShokoScan(t)
	malQueries, factQueries := 0, 0
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		answer := `{"data":{"Page":{"media":[{"id":777,"idMal":600,"episodes":12}]}}}`
		if strings.Contains(string(body), "idMal_in") {
			malQueries++
			answer = `{"data":{"Page":{"media":[` +
				`{"id":154587,"idMal":52991,"episodes":28,"title":{"romaji":"Sousou no Frieren"}},` +
				`{"id":1,"idMal":56885,"episodes":10,"title":{"romaji":"Frieren shorts"}},` +
				`{"id":9,"idMal":500,"episodes":12,"title":{"romaji":"Shared"}},` +
				`{"id":778,"idMal":600,"episodes":12,"title":{"romaji":"Not the hand one"}}]}}}`
		} else {
			factQueries++
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(answer))}, nil
	})
	t.Cleanup(restore)

	s.scan(t)

	if f := foundByPath(t, s.store, s.frieren); f.AnimeID != 154587 || f.AnimeName != "Sousou no Frieren" || f.State != files.FoundWaiting {
		t.Errorf("Frieren's episode 3: %+v", f)
	}
	if f := foundByPath(t, s.store, s.hand); f.AnimeID != 777 || f.AnimeName != "Picked By Hand" {
		t.Errorf("the series matched by hand: %+v", f)
	}
	for _, p := range []string{s.shared, s.special, s.otherSize} {
		if f := foundByPath(t, s.store, p); f.AnimeID != 0 || f.State != files.FoundNoAnime {
			t.Errorf("%s: %+v, want it left to its names", p, f)
		}
	}
	if malQueries != 1 || factQueries != 1 {
		t.Errorf("AniList was asked %d times by MAL id and %d times for counts, want once each", malQueries, factQueries)
	}

	s.cfg.ShokoEnabled = false
	if got := shokoFoundAnime(s.cfg, s.settings, s.svc, []files.FoundFile{{Path: s.frieren, Size: 19}}); got != nil {
		t.Errorf("with Shoko off: %+v", got)
	}
}

// With AniList not answering, a match set by hand names no anime either: an unknown count would
// read as "every episode after the offset" and could hand a later cour's episode to the earlier
// one (decisions/270).
func TestScanFoundFolder_ShokoNamesNothingWhileAniListIsDown(t *testing.T) {
	s := newFoundShokoScan(t) // withFoundStore's AniList answers nothing

	s.scan(t)

	for _, p := range []string{s.frieren, s.hand} {
		if f := foundByPath(t, s.store, p); f.AnimeID != 0 {
			t.Errorf("%s: %+v, want it left to its names", p, f)
		}
	}
}
