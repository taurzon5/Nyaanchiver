package diagnostics

import (
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// The log export (decisions/222): every log the app and what runs beside it keep, redacted, in one
// zip the user hands over to look for a bug. Like the report it reads files only, never the
// running daemon, so the CLI builds it with the daemon dead (decisions/102).

// ExportOptions is what the export asks: titles as the report's switch, and how far back.
type ExportOptions struct {
	// Titles keeps anime titles. Off, the free-text logs (qBittorrent, the browser, the journal),
	// which name anime in words no redaction can find, are left out.
	Titles bool
	// Since keeps only what was logged in the last Since; 0 keeps everything still on disk.
	Since time.Duration
	// Journal asks journalctl for the service's lines: the CLI run as root can read them, the
	// daemon's own user usually can't.
	Journal bool
}

const (
	// textLogTail bounds each free-text log: the newest part is what a bug report needs.
	textLogTail = 4 << 20
	// journalLines bounds the journal's lines.
	journalLines = 20000
	// SystemServiceUnit is the unit install.sh --system installs.
	SystemServiceUnit = "nyaanchiver.service"
)

// ExportLogs writes the zip to w: README.txt (what is in it and what is missing), report.md (the
// bug report), logs/daemon.log (every rotated file and the current one, oldest first, request lines
// kept), the crash files, and the qBittorrent, browser and journal logs where they exist.
func ExportLogs(dir string, opts ExportOptions, w io.Writer) error {
	now := time.Now()
	var cutoff time.Time
	if opts.Since > 0 {
		cutoff = now.Add(-opts.Since)
	}
	r := redactorFor(dir, opts.Titles)
	z := zip.NewWriter(w)
	var included, missing []string

	add := func(name string, write func(io.Writer) error) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		if err := write(f); err != nil {
			return err
		}
		included = append(included, name)
		return nil
	}

	report := Build(dir, Options{Titles: opts.Titles})
	if err := add("report.md", func(w io.Writer) error {
		_, err := io.WriteString(w, report.Bundle)
		return err
	}); err != nil {
		return err
	}

	daemonLogs := daemonLogFiles(dir, cutoff)
	if len(daemonLogs) == 0 {
		missing = append(missing, "logs/daemon.log: no daemon.log in "+r.scrub(dir))
	} else if err := add("logs/daemon.log", func(w io.Writer) error {
		return writeDaemonLog(w, daemonLogs, cutoff, r)
	}); err != nil {
		return err
	}

	for _, crash := range crashFiles(dir) {
		name := "logs/crashes/" + filepath.Base(crash)
		if filepath.Base(crash) == pendingCrashName {
			name = "logs/" + pendingCrashName
		}
		if err := add(name, func(w io.Writer) error { return writeTextTail(w, crash, r) }); err != nil {
			return err
		}
	}

	for _, t := range sideLogs(dir) {
		if _, err := os.Stat(t.path); err != nil {
			missing = append(missing, t.name+": not on this machine (or not readable)")
			continue
		}
		if !opts.Titles {
			missing = append(missing, t.name+": left out, titles are hidden and this log is free text")
			continue
		}
		path := t.path
		if err := add(t.name, func(w io.Writer) error { return writeTextTail(w, path, r) }); err != nil {
			return err
		}
	}

	switch {
	case !opts.Journal:
		missing = append(missing, "logs/journal.log: not asked for (the CLI's `logs export` run as root adds it)")
	case !opts.Titles:
		missing = append(missing, "logs/journal.log: left out, titles are hidden and the journal is free text")
	default:
		if out, why := readJournal(opts.Since); why != "" {
			missing = append(missing, "logs/journal.log: "+why)
		} else if err := add("logs/journal.log", func(w io.Writer) error {
			_, err := io.WriteString(w, r.scrubFreeText(out))
			return err
		}); err != nil {
			return err
		}
	}

	readme := exportReadme(now, opts, included, missing)
	if err := add("README.txt", func(w io.Writer) error {
		_, err := io.WriteString(w, readme)
		return err
	}); err != nil {
		return err
	}
	return z.Close()
}

// redactorFor builds the redactor the report uses, from dir's config.
func redactorFor(dir string, titles bool) *redactor {
	configData, _ := os.ReadFile(filepath.Join(dir, configFileName))
	var cfg rawConfig
	_ = json.Unmarshal(configData, &cfg)
	home, _ := os.UserHomeDir()
	return newRedactor(titles, home, configUsernames(cfg), webhookSecrets(cfg))
}

func exportReadme(now time.Time, opts ExportOptions, included, missing []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Logs exported %s.\n", now.Format(time.RFC3339))
	if opts.Since > 0 {
		fmt.Fprintf(&b, "Only what was logged in the last %s.\n", opts.Since)
	} else {
		b.WriteString("Everything still on disk.\n")
	}
	if opts.Titles {
		b.WriteString("Anime titles are kept. Passwords, keys, webhook URLs and account names are redacted.\n")
	} else {
		b.WriteString("Anime titles are replaced by <title-N>. Passwords, keys, webhook URLs and account names are redacted.\n")
	}
	b.WriteString("\nIncluded:\n")
	for _, name := range included {
		b.WriteString("  " + name + "\n")
	}
	b.WriteString("  README.txt\n")
	if len(missing) > 0 {
		b.WriteString("\nNot included:\n")
		for _, m := range missing {
			b.WriteString("  " + m + "\n")
		}
	}
	b.WriteString("\nEvery line logged during a check carries its check_id, a Nyaa search its search_id and an\n" +
		"API request its request_id: search daemon.log for one id to follow one bug.\n")
	return b.String()
}

// daemonLogFiles is lumberjack's rotated files (daemon-<time>.log.gz, named by when they were
// rotated out, which is when their last line was written) oldest first, then daemon.log. A rotated
// file that ended before cutoff has nothing to keep.
func daemonLogFiles(dir string, cutoff time.Time) []string {
	backups, _ := filepath.Glob(filepath.Join(dir, "daemon-*.log.gz"))
	sort.Strings(backups)
	var files []string
	for _, b := range backups {
		if !cutoff.IsZero() {
			if ended, ok := backupTime(filepath.Base(b)); ok && ended.Before(cutoff) {
				continue
			}
		}
		files = append(files, b)
	}
	if _, err := os.Stat(filepath.Join(dir, logFileName)); err == nil {
		files = append(files, filepath.Join(dir, logFileName))
	}
	return files
}

// backupTime reads lumberjack's backup name, daemon-2006-01-02T15-04-05.000.log.gz, in UTC:
// lumberjack writes the stamp in UTC unless LocalTime is set, and logger.newRotator leaves it off.
// Read as local time, the export's cutoff and the viewer's "ended" were off by the UTC offset.
func backupTime(name string) (time.Time, bool) {
	stamp := strings.TrimSuffix(strings.TrimPrefix(name, "daemon-"), ".log.gz")
	t, err := time.ParseInLocation("2006-01-02T15-04-05.000", stamp, time.UTC)
	return t, err == nil
}

func writeDaemonLog(w io.Writer, files []string, cutoff time.Time, r *redactor) error {
	bw := bufio.NewWriter(w)
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		var src io.Reader = f
		if strings.HasSuffix(path, ".gz") {
			gz, err := gzip.NewReader(f)
			if err != nil {
				f.Close()
				continue
			}
			src = gz
		}
		var writeErr error
		// A read error (a truncated backup) ends that file only; the export goes on with the next.
		_ = logger.EachLine(src, func(line string) error {
			if line == "" || (!cutoff.IsZero() && lineBefore(line, cutoff)) {
				return nil
			}
			_, writeErr = bw.WriteString(r.anyLogLine(line) + "\n")
			return writeErr
		})
		f.Close()
		if writeErr != nil {
			return writeErr
		}
	}
	return bw.Flush()
}

// lineBefore reads a JSON line's "time" field; a line without one is kept.
func lineBefore(line string, cutoff time.Time) bool {
	_, rest, ok := strings.Cut(line, `"time":"`)
	if !ok {
		return false
	}
	stamp, _, ok := strings.Cut(rest, `"`)
	if !ok {
		return false
	}
	t, err := time.Parse(time.RFC3339, stamp)
	return err == nil && t.Before(cutoff)
}

// crashFiles is the pending crash and the handled ones, oldest first.
func crashFiles(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, crashHistoryDir, "crash-*.log"))
	sort.Strings(files)
	if _, err := os.Stat(filepath.Join(dir, pendingCrashName)); err == nil {
		files = append(files, filepath.Join(dir, pendingCrashName))
	}
	return files
}

// writeTextTail writes the newest textLogTail bytes of a free-text log, scrubbed line by line.
func writeTextTail(w io.Writer, path string, r *redactor) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > textLogTail {
		if _, err := f.Seek(info.Size()-textLogTail, io.SeekStart); err != nil {
			return err
		}
	}
	bw := bufio.NewWriter(w)
	var writeErr error
	_ = logger.EachLine(f, func(line string) error {
		_, writeErr = bw.WriteString(r.scrubFreeText(line) + "\n")
		return writeErr
	})
	if writeErr != nil {
		return writeErr
	}
	return bw.Flush()
}

// readJournal asks journalctl for the app's and qBittorrent's service lines. why says what kept it
// from them.
func readJournal(since time.Duration) (out, why string) {
	if runtime.GOOS != "linux" {
		return "", "journald is Linux only"
	}
	if _, err := exec.LookPath("journalctl"); err != nil {
		return "", "journalctl is not installed"
	}
	if since <= 0 {
		since = 7 * 24 * time.Hour
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", "--no-pager", "-o", "short-iso",
		"-n", fmt.Sprint(journalLines), fmt.Sprintf("--since=-%ds", int(since.Seconds())),
		"-u", SystemServiceUnit, "-u", "qbittorrent-nox@*")
	data, err := cmd.Output()
	if err != nil {
		return "", "journalctl failed: " + err.Error()
	}
	text := string(data)
	if strings.TrimSpace(text) == "" || strings.HasPrefix(strings.TrimSpace(text), "-- No entries --") {
		return "", "no journal lines (no system service here, or not allowed to read them: run as root)"
	}
	return text, ""
}

// sideLog is a log of what runs beside the daemon.
type sideLog struct{ name, title, path string }

// sideLogs are qBittorrent's log (in the same home: the LXC runs it as the app's user) and the
// in-app browser's.
func sideLogs(dir string) []sideLog {
	home := filepath.Dir(dir)
	return []sideLog{
		{"logs/qbittorrent.log", "qBittorrent log", filepath.Join(home, ".local", "share", "qBittorrent", "logs", "qbittorrent.log")},
		{"logs/browser/firefox.log", "Browser: Firefox log", filepath.Join(dir, "browser", "run", "firefox.log")},
		{"logs/browser/kasmvnc.log", "Browser: KasmVNC log", filepath.Join(dir, "browser", "run", "kasmvnc.log")},
	}
}

// tailLines is the last n lines of the newest textLogTail bytes of path.
func tailLines(path string, n int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > textLogTail {
		if _, err := f.Seek(info.Size()-textLogTail, io.SeekStart); err != nil {
			return nil
		}
	}
	lines, _, _ := logger.TailLines(f, n)
	return lines
}

func lastN(lines []string, n int) []string {
	if len(lines) > n {
		return lines[len(lines)-n:]
	}
	return lines
}

// ParseSince reads how far back an export goes: a Go duration ("36h", "90m") or a number of days
// ("7d"). Empty or "0" is everything.
func ParseSince(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		var n int
		if _, err := fmt.Sscanf(days, "%d", &n); err == nil && n >= 0 && fmt.Sprint(n) == days {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("since %q is not a duration like 24h, 90m or 7d", s)
	}
	return d, nil
}

// ExportFileName is the zip's name: nyaanchiver-logs-20261203-2055.zip.
func ExportFileName(now time.Time) string {
	return "nyaanchiver-logs-" + now.Format("20060102-1504") + ".zip"
}
