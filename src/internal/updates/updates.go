// Package updates asks GitHub whether a newer release of the app exists (this file), and asks the
// updater installed next to the app to install one (install.go). The check never blocks anything
// and never fails loudly: an unreachable GitHub is a Debug line and another try tomorrow.
package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultAPIURL = "https://api.github.com"
	releasePath   = "/repos/taurzon5/Nyaanchiver/releases/latest"
	// releasesPath is the release list, newest first, pre-releases included: what the pre-release
	// channel reads, as install.sh --pre-release does (decisions/282).
	releasesPath = "/repos/taurzon5/Nyaanchiver/releases?per_page=20"
	// ReleasePageURL is a tag's release notes; its %s is the tag (with the v).
	ReleasePageURL = "https://github.com/taurzon5/Nyaanchiver/releases/tag/%s"
)

// The update channels (update_channel). "" is automatic: the channel of the running version.
const (
	ChannelAuto       = ""
	ChannelStable     = "stable"
	ChannelPreRelease = "pre-release"
)

// ValidChannel reports whether s is an update_channel value.
func ValidChannel(s string) bool {
	return s == ChannelAuto || s == ChannelStable || s == ChannelPreRelease
}

// EffectiveChannel is the channel a setting means for the running version: automatic follows it, so
// an install on an rc keeps hearing of rcs and a stable one only of stable releases (decisions/282).
func EffectiveChannel(setting, current string) string {
	if setting == ChannelStable || setting == ChannelPreRelease {
		return setting
	}
	if _, pre, ok := parse(current); ok && pre != "" {
		return ChannelPreRelease
	}
	return ChannelStable
}

// The first check waits so it doesn't compete with the first verification pass; then once a day.
// The unauthenticated GitHub limit is 60 requests an hour per IP, so a day is nothing. Vars only so
// the tests can shorten them.
var (
	firstCheckDelay = 2 * time.Minute
	checkEvery      = 24 * time.Hour
)

var (
	mu        sync.RWMutex
	latest    string
	latestURL string
	// recheck wakes the checker before its next tick: a changed channel is checked at once.
	recheck = make(chan struct{}, 1)
)

// Latest is the newer version found by the last check and its release page, both "" when there is
// none: no newer version on the channel, the check is off, it has not run yet, or the build is
// "dev".
func Latest() (version, url string) {
	mu.RLock()
	defer mu.RUnlock()
	return latest, latestURL
}

func setLatest(version, url string) {
	mu.Lock()
	defer mu.Unlock()
	latest, latestURL = version, url
}

// Recheck forgets what the last check found and checks again now, for a changed channel or the
// check turned back on. It doesn't wait; a check already asked for is not asked twice.
func Recheck() {
	setLatest("", "")
	select {
	case recheck <- struct{}{}:
	default:
	}
}

// CheckSettings is what the checker reads before every check: check_for_updates and update_channel.
type CheckSettings struct {
	Enabled bool
	Channel string
}

// Start runs the checker until ctx ends. A "dev" build never starts it. settings is asked before
// every check, so turning check_for_updates off stops the requests without a restart (and clears
// what Latest reports), and a new channel applies at the next check (Recheck makes it now).
// onNewer gets every newer version found — deduping the announcement is the caller's.
func Start(ctx context.Context, current string, settings func() CheckSettings, onNewer func(version, url string)) {
	if current == "dev" || current == "" {
		return
	}
	go func() {
		wait := firstCheckDelay
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			case <-recheck:
			}
			wait = checkEvery
			s := settings()
			if !s.Enabled {
				setLatest("", "")
				continue
			}
			channel := EffectiveChannel(s.Channel, current)
			version, url, err := fetchLatest(ctx, apiURL(), channel)
			if err != nil {
				logger.Logger.Debug().Err(err).Str("channel", channel).Msg("Update check failed; trying again tomorrow")
				continue
			}
			if !Newer(version, current) {
				setLatest("", "")
				continue
			}
			setLatest(version, url)
			onNewer(version, url)
		}
	}()
}

func apiURL() string {
	if u := os.Getenv("GITHUB_API_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return defaultAPIURL
}

type release struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// fetchLatest returns the newest release on the channel: its version (no "v") and page. The stable
// channel reads releases/latest, which leaves drafts and pre-releases out, so a stable install is
// never offered a vX.Y.Z-rc.N (decisions/221). The pre-release channel reads the release list and
// takes its highest version, rc or not (decisions/282).
func fetchLatest(ctx context.Context, base, channel string) (version, url string, err error) {
	if channel == ChannelPreRelease {
		var list []release
		if err := getJSON(ctx, base+releasesPath, &list); err != nil {
			return "", "", err
		}
		for _, r := range list {
			v := strings.TrimPrefix(r.TagName, "v")
			if _, _, ok := parse(v); !ok || r.Draft {
				continue
			}
			if version == "" || Newer(v, version) {
				version, url = v, r.HTMLURL
			}
		}
		if version == "" {
			return "", "", fmt.Errorf("no release in the list")
		}
		return version, url, nil
	}
	var r release
	if err := getJSON(ctx, base+releasePath, &r); err != nil {
		return "", "", err
	}
	version = strings.TrimPrefix(r.TagName, "v")
	if _, _, ok := parse(version); !ok {
		return "", "", fmt.Errorf("unparsable tag %q", r.TagName)
	}
	return version, r.HTMLURL, nil
}

func getJSON(ctx context.Context, url string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github answered %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		return fmt.Errorf("unreadable release: %w", err)
	}
	return nil
}

// Newer reports whether a is a later version than b ("2.11.0" vs "2.10.3"; a leading "v" is fine).
// A prerelease of the same numbers is older than the release: 2.10.0 is newer than 2.10.0-rc1, and
// rc.N is newer than rc.M for N > M (the pre-release channel goes from one rc to the next). An
// unparsable side is never newer. No semver dependency: the tags are always X.Y.Z, or X.Y.Z-rc.N
// for a pre-release; infra/linux/nyaanchiver-update.sh's newer() is the same rule in bash.
func Newer(a, b string) bool {
	an, apre, ok := parse(a)
	if !ok {
		return false
	}
	bn, bpre, ok := parse(b)
	if !ok {
		return false
	}
	for i := range an {
		if an[i] != bn[i] {
			return an[i] > bn[i]
		}
	}
	switch {
	case apre == "" || bpre == "":
		return apre == "" && bpre != ""
	default:
		ar, aok := rcNumber(apre)
		br, bok := rcNumber(bpre)
		return aok && bok && ar > br
	}
}

// rcNumber is N of "rc.N" (the tags' form) or "rcN".
func rcNumber(pre string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimPrefix(pre, "rc"), "."))
	return n, err == nil && n >= 0
}

func parse(v string) (nums [3]int, pre string, ok bool) {
	v = strings.TrimPrefix(v, "v")
	v, pre, _ = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nums, "", false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nums, "", false
		}
		nums[i] = n
	}
	return nums, pre, true
}
