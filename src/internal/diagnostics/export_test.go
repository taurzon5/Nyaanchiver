package diagnostics

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readZip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

// The export holds the report, every daemon.log line (rotated files first, request lines kept with
// their request_id), the crash files and the side logs, secrets redacted (decisions/222).
func TestExportLogs_EverythingRedacted(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".nyaanchiver")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "browser", "run"), 0o700))
	must(os.MkdirAll(filepath.Join(home, ".local", "share", "qBittorrent", "logs"), 0o700))
	must(os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"qbittorrent_password":"hunter2secret"}`), 0o600))
	now := time.Now()
	old := now.Add(-48 * time.Hour).Format(time.RFC3339)
	recent := now.Add(-time.Hour).Format(time.RFC3339)
	writeGzip(t, filepath.Join(dir, "daemon-"+now.Add(-47*time.Hour).UTC().Format("2006-01-02T15-04-05.000")+".log.gz"),
		`{"level":"info","time":"`+old+`","message":"rotated line"}`+"\n")
	must(os.WriteFile(filepath.Join(dir, "daemon.log"), []byte(
		`{"level":"info","time":"`+recent+`","request_id":"r1d","method":"GET","path":"/api/v1/x","remote_addr":"10.0.0.9:5","status":500,"message":"HTTP request"}`+"\n"+
			`{"level":"error","time":"`+recent+`","check_id":"c1d","error":"auth hunter2secret refused","message":"Failed"}`+"\n"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "crash-pending.log"), []byte("panic: boom\n"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "browser", "run", "firefox.log"), []byte("firefox started\n"), 0o600))
	must(os.WriteFile(filepath.Join(home, ".local", "share", "qBittorrent", "logs", "qbittorrent.log"), []byte("(N) 2026-12-03T21:00:01 - Detected external IP. IP: \"203.0.113.7\"\n(W) WebAPI login failure. IP: 2001:db8::42\n"), 0o600))

	var buf bytes.Buffer
	must(ExportLogs(dir, ExportOptions{Titles: true}, &buf))
	files := readZip(t, buf.Bytes())
	for _, name := range []string{"README.txt", "report.md", "logs/daemon.log", "logs/crash-pending.log", "logs/browser/firefox.log", "logs/qbittorrent.log"} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing %s; have %v", name, keys(files))
		}
	}
	log := files["logs/daemon.log"]
	if !strings.HasPrefix(log, `{"level":"info","time":"`+old+`","message":"rotated line"}`) {
		t.Errorf("rotated lines first:\n%s", log)
	}
	if !strings.Contains(log, `"request_id":"r1d"`) || !strings.Contains(log, `"check_id":"c1d"`) {
		t.Errorf("trace ids lost:\n%s", log)
	}
	for name, content := range files {
		if strings.Contains(content, "hunter2secret") || strings.Contains(content, "10.0.0.9") ||
			strings.Contains(content, "203.0.113.7") || strings.Contains(content, "2001:db8::42") {
			t.Errorf("%s leaks a secret or an address:\n%s", name, content)
		}
	}

	if !strings.Contains(files["logs/qbittorrent.log"], `IP: "<ip>"`) || !strings.Contains(files["report.md"], "## qBittorrent log") {
		t.Errorf("qBittorrent's log not in, or its address not masked:\n%s", files["logs/qbittorrent.log"])
	}

	buf.Reset()
	must(ExportLogs(dir, ExportOptions{Titles: false, Since: 24 * time.Hour}, &buf))
	files = readZip(t, buf.Bytes())
	if strings.Contains(files["logs/daemon.log"], "rotated line") {
		t.Error("since 24h kept a line from two days ago")
	}
	for _, name := range []string{"logs/browser/firefox.log", "logs/qbittorrent.log"} {
		if _, ok := files[name]; ok {
			t.Errorf("titles hidden, yet the free-text %s is in", name)
		}
	}
	if !strings.Contains(files["README.txt"], "titles are hidden") {
		t.Errorf("README doesn't say why the side logs are out:\n%s", files["README.txt"])
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// A daemon.log line longer than any scanner buffer (a stack trace, a response body) is exported
// whole, and the lines after it are not lost.
func TestExportLogs_KeepsTheLinesAfterOneLongerThanFourMiB(t *testing.T) {
	dir := t.TempDir()
	longMessage := strings.Repeat("x", 5<<20)
	daemonLog := `{"level":"info","message":"before"}` + "\n" +
		`{"level":"error","message":"` + longMessage + `"}` + "\n" +
		`{"level":"info","message":"after"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "daemon.log"), []byte(daemonLog), 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := ExportLogs(dir, ExportOptions{Titles: true}, &buf); err != nil {
		t.Fatal(err)
	}
	exported := readZip(t, buf.Bytes())["logs/daemon.log"]
	if !strings.Contains(exported, `"message":"after"`) {
		t.Errorf("the line after the long one is missing (%d bytes exported)", len(exported))
	}
	if !strings.Contains(exported, longMessage) {
		t.Error("the long line is not exported whole")
	}
}

func TestParseSince(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 0, "0": 0, "24h": 24 * time.Hour, "90m": 90 * time.Minute, "7d": 7 * 24 * time.Hour} {
		if got, err := ParseSince(in); err != nil || got != want {
			t.Errorf("ParseSince(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"soon", "-1h", "1.5d", "d"} {
		if _, err := ParseSince(bad); err == nil {
			t.Errorf("ParseSince(%q) accepted", bad)
		}
	}
}

// The free-text logs lose their addresses; a clock time, loopback and the unspecified address stay.
func TestScrubFreeText_Addresses(t *testing.T) {
	r := newRedactor(true, "", nil, nil)
	in := "21:03:05 from 192.168.1.20 and fe80::1ff:fe23:4567:890a, listening on 0.0.0.0 and ::1 and 127.0.0.1"
	want := "21:03:05 from <ip> and <ip>, listening on 0.0.0.0 and ::1 and 127.0.0.1"
	if got := r.scrubFreeText(in); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
