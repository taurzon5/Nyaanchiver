package browser

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeAMO serves AMO's addon answer and the file, counting the requests.
func fakeAMO(t *testing.T, file []byte, hash string) (*int32, func()) {
	t.Helper()
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.URL.Path == "/file.xpi" {
			_, _ = w.Write(file)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"current_version": map[string]any{
			"file": map[string]any{"url": "http://" + r.Host + "/file.xpi", "hash": hash},
		}})
	}))
	oldURL := amoAddonURL
	amoAddonURL = srv.URL + "/api/"
	return &hits, func() { amoAddonURL = oldURL; srv.Close() }
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// uBlock Origin is downloaded once, checked against AMO's sha256, and never again while it's there.
func TestEnsureUBlock_DownloadsOnceAndChecks(t *testing.T) {
	file := []byte("xpi bytes")
	hits, done := fakeAMO(t, file, sha(file))
	defer done()
	profile := t.TempDir()
	if err := os.MkdirAll(filepath.Join(profile, "extensions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ensureUBlock(context.Background(), profile); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(profile, "extensions", uBlockID+".xpi"))
	if err != nil || !bytes.Equal(got, file) {
		t.Fatalf("installed %q, %v", got, err)
	}
	before := atomic.LoadInt32(hits)
	if err := ensureUBlock(context.Background(), profile); err != nil || atomic.LoadInt32(hits) != before {
		t.Errorf("second call: %v, %d more requests", err, atomic.LoadInt32(hits)-before)
	}
}

func TestEnsureUBlock_RefusesAMismatch(t *testing.T) {
	_, done := fakeAMO(t, []byte("tampered"), sha([]byte("original")))
	defer done()
	profile := t.TempDir()
	_ = os.MkdirAll(filepath.Join(profile, "extensions"), 0o700)
	if err := ensureUBlock(context.Background(), profile); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("err = %v, want a sha256 mismatch", err)
	}
	if _, err := os.Stat(filepath.Join(profile, "extensions", uBlockID+".xpi")); !os.IsNotExist(err) {
		t.Error("a mismatching file was installed")
	}
}

// The add-on is the embedded files plus a config.js with the app's address; the same address gives
// the same bytes, so Firefox doesn't reinstall it at every start.
func TestBuildGatherAddon(t *testing.T) {
	a, err := buildGatherAddon("http://127.0.0.1:8091", "tok")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := buildGatherAddon("http://127.0.0.1:8091", "tok")
	if !bytes.Equal(a, b) {
		t.Error("two builds differ")
	}
	zr, err := zip.NewReader(bytes.NewReader(a), int64(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(data)
	}
	if files["config.js"] != "const APP_URL = \"http://127.0.0.1:8091\";\nconst APP_TOKEN = \"tok\";\n" {
		t.Errorf("config.js = %q", files["config.js"])
	}
	var manifest struct {
		BSS struct {
			Gecko struct {
				ID string `json:"id"`
			} `json:"gecko"`
		} `json:"browser_specific_settings"`
		Background struct {
			Scripts []string `json:"scripts"`
		} `json:"background"`
	}
	if err := json.Unmarshal([]byte(files["manifest.json"]), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.BSS.Gecko.ID != GatherAddonID || manifest.Background.Scripts[0] != "config.js" {
		t.Errorf("manifest = %+v", manifest)
	}
	for _, f := range []string{"content.js", "background.js"} {
		if files[f] == "" {
			t.Errorf("%s missing", f)
		}
	}
}

// writeProfile writes user.js and the add-on even when uBlock Origin can't be downloaded, and says
// why it is missing.
func TestWriteProfile_WithoutUBlock(t *testing.T) {
	_, done := fakeAMO(t, []byte("x"), "md5:nope")
	defer done()
	profile := t.TempDir()
	ublockErr, err := writeProfile(context.Background(), profile, "http://127.0.0.1:8091", "tok", 1)
	if err != nil || ublockErr == nil {
		t.Fatalf("err %v, ublockErr %v", err, ublockErr)
	}
	js, _ := os.ReadFile(filepath.Join(profile, "user.js"))
	if !strings.Contains(string(js), `"xpinstall.signatures.required", false`) {
		t.Errorf("user.js = %s", js)
	}
	if _, err := os.Stat(filepath.Join(profile, "extensions", GatherAddonID+".xpi")); err != nil {
		t.Error(err)
	}
}

func TestAppURL(t *testing.T) {
	for in, want := range map[string]string{
		":8091": "http://127.0.0.1:8091", "0.0.0.0:8092": "http://127.0.0.1:8092",
		"192.168.1.5:8091": "http://192.168.1.5:8091", "localhost:9000": "http://127.0.0.1:9000",
	} {
		if got := AppURL(in); got != want {
			t.Errorf("AppURL(%q) = %q, want %q", in, got, want)
		}
	}
}
