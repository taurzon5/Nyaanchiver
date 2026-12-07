package browser

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The app's Firefox gets its extensions through its own profile, never a system policies.json:
// on a desktop that file would reach the user's own Firefox too (the in-app browser spec, step 3).
// A .xpi in <profile>/extensions/ named after the add-on id is installed at start; the prefs below
// keep it enabled, make Firefox notice a new or replaced file, and let ESR load the unsigned
// gathering add-on (decisions/186). The last three keep Firefox's disk writes down while it runs:
// its cache in memory only, and its session saved every 5 minutes instead of every 15 seconds
// (decisions/225).
const userJSBase = `// Written by Nyaanchiver at every start of its browser; edits here are lost.
user_pref("extensions.autoDisableScopes", 0);
user_pref("extensions.enabledScopes", 15);
user_pref("extensions.startupScanScopes", 1);
user_pref("xpinstall.signatures.required", false);
user_pref("browser.startup.homepage", "https://nyaa.si/");
user_pref("browser.startup.page", 3);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.tabs.warnOnClose", false);
user_pref("datareporting.policy.dataSubmissionEnabled", false);
user_pref("datareporting.healthreport.uploadEnabled", false);
user_pref("toolkit.telemetry.reportingpolicy.firstRun", false);
user_pref("browser.sessionstore.resume_from_crash", true);
user_pref("browser.newtabpage.enabled", false);
user_pref("browser.newtabpage.activity-stream.showSponsored", false);
user_pref("browser.newtabpage.activity-stream.showSponsoredTopSites", false);
user_pref("browser.urlbar.suggest.quicksuggest.sponsored", false);
user_pref("extensions.pocket.enabled", false);
user_pref("browser.cache.disk.enable", false);
user_pref("browser.cache.memory.enable", true);
user_pref("browser.sessionstore.interval", 300000);
`

// userJS is the prefs file for a viewer screen of the given pixel ratio. Above 1, Firefox draws at
// that scale: the page's frame then renders at the screen's real pixels (HiDPI, the user's choice
// on 2026-11-28), and Firefox at 1x would show everything at half size or less.
func userJS(scale float64) string {
	return userJSBase + fmt.Sprintf("user_pref(\"layout.css.devPixelsPerPx\", %q);\n", scalePref(scale))
}

// scalePref is devPixelsPerPx's value: "-1.0" (Firefox's own default) at 1x.
func scalePref(scale float64) string {
	if scale <= 1 {
		return "-1.0"
	}
	return strconv.FormatFloat(scale, 'f', 2, 64)
}

// NormalizeScale keeps a viewer's pixel ratio between 1 and 4, to two decimals; anything else
// (missing, NaN) is 1.
func NormalizeScale(ratio float64) float64 {
	if !(ratio > 1) {
		return 1
	}
	return math.Round(min(ratio, 4)*100) / 100
}

// writeUserJS rewrites the prefs file; Firefox reads it at its next start.
func writeUserJS(profile string, scale float64) error {
	return os.WriteFile(filepath.Join(profile, "user.js"), []byte(userJS(scale)), 0o600)
}

// firstPage is what the first start opens; later starts restore the last session.
const firstPage = "https://nyaa.si/"

// hasSession reports whether Firefox saved a session in the profile to restore.
func hasSession(profile string) bool {
	for _, f := range []string{"sessionstore.jsonlz4", filepath.Join("sessionstore-backups", "recovery.jsonlz4")} {
		if _, err := os.Stat(filepath.Join(profile, f)); err == nil {
			return true
		}
	}
	return false
}

// uBlockID is uBlock Origin's add-on id, also the name its .xpi takes in the profile.
const uBlockID = "uBlock0@raymondhill.net"

// GatherAddonID is the gathering add-on's id. It keeps the name from before the rename to
// Nyaanchiver: Firefox keeps an add-on by its id in each profile, and a new id would install a second
// gathering add-on beside the old one (decisions/227).
const GatherAddonID = "gather@autoanimedownloader.local"

// amoAddonURL is AMO's API answer for uBlock Origin: its current file's URL and sha256. A var for
// tests.
var amoAddonURL = "https://addons.mozilla.org/api/v5/addons/addon/ublock-origin/"

// httpClient fetches from AMO. A var for tests.
var httpClient = &http.Client{Timeout: 60 * time.Second}

//go:embed addon
var addonFS embed.FS

// writeProfile prepares the profile folder for a start: user.js, the gathering add-on pointed at
// appURL with its token, and uBlock Origin when it isn't there yet. A failed uBlock download doesn't stop the
// start: it is returned for the status, and the next start tries again.
func writeProfile(ctx context.Context, profile, appURL, token string, scale float64) (ublockErr error, err error) {
	if err := os.MkdirAll(filepath.Join(profile, "extensions"), 0o700); err != nil {
		return nil, err
	}
	if err := writeUserJS(profile, scale); err != nil {
		return nil, err
	}
	xpi, err := buildGatherAddon(appURL, token)
	if err != nil {
		return nil, err
	}
	if err := writeIfChanged(filepath.Join(profile, "extensions", GatherAddonID+".xpi"), xpi); err != nil {
		return nil, err
	}
	return ensureUBlock(ctx, profile), nil
}

// writeIfChanged leaves the file alone when it already holds data: Firefox reinstalls an add-on
// whose file changed, so an identical rewrite would cost a reinstall at every start.
func writeIfChanged(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// buildGatherAddon zips the embedded add-on with a config.js that tells it where the app listens
// and the token it sends (decisions/234). The zip's timestamps are fixed, so the same address and
// token give the same bytes.
func buildGatherAddon(appURL, token string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	stamp := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	add := func(name string, data []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	err := fs.WalkDir(addonFS, "addon", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := addonFS.ReadFile(path)
		if err != nil {
			return err
		}
		return add(strings.TrimPrefix(path, "addon/"), data)
	})
	if err != nil {
		return nil, err
	}
	cfg, _ := json.Marshal(appURL)
	tok, _ := json.Marshal(token)
	if err := add("config.js", []byte("const APP_URL = "+string(cfg)+";\nconst APP_TOKEN = "+string(tok)+";\n")); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ensureUBlock downloads uBlock Origin's current file from AMO into the profile, checked against
// the sha256 AMO gives for it, when the profile has none. Once installed, Firefox updates it from
// AMO itself.
func ensureUBlock(ctx context.Context, profile string) error {
	dest := filepath.Join(profile, "extensions", uBlockID+".xpi")
	if _, err := os.Stat(dest); err == nil {
		return nil
	}
	var meta struct {
		CurrentVersion struct {
			File struct {
				URL  string `json:"url"`
				Hash string `json:"hash"`
			} `json:"file"`
		} `json:"current_version"`
	}
	if err := getJSON(ctx, amoAddonURL, &meta); err != nil {
		return fmt.Errorf("asking addons.mozilla.org for uBlock Origin: %w", err)
	}
	file := meta.CurrentVersion.File
	want, ok := strings.CutPrefix(file.Hash, "sha256:")
	if file.URL == "" || !ok {
		return errors.New("addons.mozilla.org gave no uBlock Origin file with a sha256")
	}
	data, err := getBytes(ctx, file.URL, 32<<20)
	if err != nil {
		return fmt.Errorf("downloading uBlock Origin: %w", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != strings.ToLower(want) {
		return errors.New("the uBlock Origin download doesn't match the sha256 addons.mozilla.org gave")
	}
	return writeIfChanged(dest, data)
}

func getJSON(ctx context.Context, url string, v any) error {
	data, err := getBytes(ctx, url, 4<<20)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func getBytes(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, req.URL.Host)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// installedUBlockVersion reads uBlock Origin's version from the extensions.json Firefox keeps in
// the profile; "" before Firefox first ran with it.
func installedUBlockVersion(profile string) string {
	data, err := os.ReadFile(filepath.Join(profile, "extensions.json"))
	if err != nil {
		return ""
	}
	var doc struct {
		Addons []struct {
			ID      string `json:"id"`
			Version string `json:"version"`
			Active  bool   `json:"active"`
		} `json:"addons"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return ""
	}
	for _, a := range doc.Addons {
		if a.ID == uBlockID && a.Active {
			return a.Version
		}
	}
	return ""
}
