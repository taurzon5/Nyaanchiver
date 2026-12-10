package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"2.11.0", "2.10.3", true},
		{"v2.10.10", "2.10.9", true},
		{"2.10.0", "2.10.0", false},
		{"2.9.9", "2.10.0", false},
		{"3.0.0", "2.99.99", true},
		{"2.10.0", "2.10.0-rc1", true},
		{"2.10.0-rc1", "2.10.0", false},
		// Someone running a release candidate (tags vX.Y.Z-rc.N): the older stable that
		// releases/latest still returns is not offered, the stable of the same numbers is.
		{"0.2.0", "0.2.1-rc.1", false},
		{"0.2.1", "0.2.1-rc.1", true},
		{"0.2.1", "0.2.1-rc.2", true},
		// The pre-release channel goes from one rc to the next, never back (decisions/282).
		{"0.2.2-rc.2", "0.2.2-rc.1", true},
		{"v0.2.2-rc.10", "0.2.2-rc.9", true},
		{"0.2.2-rc.1", "0.2.2-rc.2", false},
		{"0.2.2-rc.2", "0.2.2-rc.2", false},
		{"0.2.3-rc.1", "0.2.2", true},
		{"0.2.2-beta", "0.2.2-rc.1", false},
		{"garbage", "2.10.0", false},
		{"2.11.0", "dev", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestEffectiveChannel(t *testing.T) {
	cases := []struct{ setting, current, want string }{
		{ChannelAuto, "0.2.1", ChannelStable},
		{ChannelAuto, "0.2.2-rc.1", ChannelPreRelease},
		{ChannelAuto, "dev", ChannelStable},
		{ChannelStable, "0.2.2-rc.1", ChannelStable},
		{ChannelPreRelease, "0.2.1", ChannelPreRelease},
	}
	for _, c := range cases {
		if got := EffectiveChannel(c.setting, c.current); got != c.want {
			t.Errorf("EffectiveChannel(%q, %q) = %q, want %q", c.setting, c.current, got, c.want)
		}
	}
	for _, s := range []string{"", "stable", "pre-release"} {
		if !ValidChannel(s) {
			t.Errorf("ValidChannel(%q) = false", s)
		}
	}
	if ValidChannel("beta") {
		t.Error(`ValidChannel("beta") = true`)
	}
}

// fakeGitHub answers releases/latest with the stable release and the release list with everything:
// a draft, an unparsable tag, and rcs out of date order.
func fakeGitHub(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case releasePath:
			w.Write([]byte(`{"tag_name":"v0.2.1","html_url":"https://example.invalid/v0.2.1","draft":false}`))
		case "/repos/taurzon5/Nyaanchiver/releases":
			if r.URL.Query().Get("per_page") != "20" {
				t.Errorf("the release list was asked without per_page=20: %s", r.URL)
			}
			w.Write([]byte(`[
				{"tag_name":"v0.3.0-rc.1","html_url":"https://example.invalid/v0.3.0-rc.1","draft":true,"prerelease":true},
				{"tag_name":"v0.2.2-rc.2","html_url":"https://example.invalid/v0.2.2-rc.2","prerelease":true},
				{"tag_name":"nightly","html_url":"https://example.invalid/nightly","prerelease":true},
				{"tag_name":"v0.2.2-rc.10","html_url":"https://example.invalid/v0.2.2-rc.10","prerelease":true},
				{"tag_name":"v0.2.1","html_url":"https://example.invalid/v0.2.1"}
			]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchLatestFollowsTheChannel(t *testing.T) {
	srv := fakeGitHub(t)

	version, url, err := fetchLatest(context.Background(), srv.URL, ChannelStable)
	if err != nil || version != "0.2.1" || url != "https://example.invalid/v0.2.1" {
		t.Errorf("stable: got %q %q %v", version, url, err)
	}
	// The highest version in the list, not its first entry; a draft never counts.
	version, url, err = fetchLatest(context.Background(), srv.URL, ChannelPreRelease)
	if err != nil || version != "0.2.2-rc.10" || url != "https://example.invalid/v0.2.2-rc.10" {
		t.Errorf("pre-release: got %q %q %v", version, url, err)
	}
}

func TestFetchLatest_ErrorsDoNotPanic(t *testing.T) {
	for _, body := range []string{`{"tag_name":"nightly"}`, `not json`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		if _, _, err := fetchLatest(context.Background(), srv.URL, ChannelStable); err == nil {
			t.Errorf("%s: expected an error", body)
		}
		srv.Close()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[]`)) }))
	defer srv.Close()
	if _, _, err := fetchLatest(context.Background(), srv.URL, ChannelPreRelease); err == nil {
		t.Error("an empty release list must be an error")
	}
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer forbidden.Close()
	if _, _, err := fetchLatest(context.Background(), forbidden.URL, ChannelStable); err == nil {
		t.Error("a 403 (rate limit) must be an error")
	}
}

func TestStart_DevBuildNeverStarts(t *testing.T) {
	Start(context.Background(), "dev", func() CheckSettings { t.Error("settings asked on a dev build"); return CheckSettings{} }, func(string, string) {})
}

func shortenChecks(t *testing.T, srvURL string) {
	t.Helper()
	t.Setenv("GITHUB_API_URL", srvURL)
	firstCheckDelay, checkEvery = time.Millisecond, time.Hour
	t.Cleanup(func() { firstCheckDelay, checkEvery = 2*time.Minute, 24*time.Hour; setLatest("", "") })
}

func TestStart_ReportsNewerAndKeepsLatest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v2.11.0","html_url":"https://example.invalid/v2.11.0"}`))
	}))
	defer srv.Close()
	shortenChecks(t, srv.URL)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan string, 1)
	Start(ctx, "2.10.0", func() CheckSettings { return CheckSettings{Enabled: true} }, func(v, _ string) { got <- v })

	select {
	case v := <-got:
		if v != "2.11.0" {
			t.Errorf("onNewer(%q)", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("onNewer never called")
	}
	if v, u := Latest(); v != "2.11.0" || u != "https://example.invalid/v2.11.0" {
		t.Errorf("Latest() = %q %q", v, u)
	}
}

// An install on an rc, channel automatic, hears of the next rc; switched to stable and rechecked,
// it hears of nothing older than itself.
func TestStart_ChannelAndRecheck(t *testing.T) {
	srv := fakeGitHub(t)
	shortenChecks(t, srv.URL)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	channel := make(chan string, 2)
	channel <- ChannelAuto
	current := ChannelAuto
	asked := make(chan string, 4)
	got := make(chan string, 4)
	Start(ctx, "0.2.2-rc.1", func() CheckSettings {
		select {
		case current = <-channel:
		default:
		}
		asked <- current
		return CheckSettings{Enabled: true, Channel: current}
	}, func(v, _ string) { got <- v })

	select {
	case v := <-got:
		if v != "0.2.2-rc.10" {
			t.Errorf("automatic on an rc offered %q, want the newest rc", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("onNewer never called")
	}
	<-asked

	channel <- ChannelStable
	Recheck()
	select {
	case c := <-asked:
		if c != ChannelStable {
			t.Fatalf("the recheck read channel %q", c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Recheck did not check again")
	}
	select {
	case v := <-got:
		t.Errorf("stable offered %q to an install on 0.2.2-rc.1", v)
	case <-time.After(200 * time.Millisecond):
	}
	if v, _ := Latest(); v != "" {
		t.Errorf("Latest() = %q after switching to stable, where 0.2.1 is older than the running rc", v)
	}
}
