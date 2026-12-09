package diagnostics

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// The viewer's file list is daemon.log first, then the rotated files newest first, each with when
// its last line was written; the other files of the folder are not log files.
func TestDaemonLogFiles_CurrentFirstThenNewestRotated(t *testing.T) {
	dir := t.TempDir()
	// lumberjack names a rotated file in UTC (newRotator sets no LocalTime).
	older := time.Date(2026, 12, 6, 9, 30, 0, 0, time.UTC)
	newer := time.Date(2026, 12, 8, 14, 3, 11, 512e6, time.UTC)
	writeGzip(t, filepath.Join(dir, "daemon-"+older.Format("2006-01-02T15-04-05.000")+".log.gz"), "old 1\nold 2\n")
	writeGzip(t, filepath.Join(dir, "daemon-"+newer.Format("2006-01-02T15-04-05.000")+".log.gz"), "mid\n")
	if err := os.WriteFile(filepath.Join(dir, "daemon.log"), []byte("now\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	files := DaemonLogFiles(dir)
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	want := []string{"daemon.log", "daemon-2026-12-08T14-03-11.512.log.gz", "daemon-2026-12-06T09-30-00.000.log.gz"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("files = %v, want %v", names, want)
	}
	if !files[0].Current || files[1].Current {
		t.Errorf("current = %v, %v; want only daemon.log", files[0].Current, files[1].Current)
	}
	if !files[1].Ended.Equal(newer) || !files[2].Ended.Equal(older) {
		t.Errorf("ended = %v, %v; want the times in the names", files[1].Ended, files[2].Ended)
	}
}

// A rotated file is read decompressed, its last lines oldest first; a name that is not one of the
// listed log files reads nothing, a path into or out of the folder included.
func TestTailDaemonLogFile_ReadsARotatedFileAndNothingElse(t *testing.T) {
	dir := t.TempDir()
	name := "daemon-2026-12-06T09-30-00.000.log.gz"
	writeGzip(t, filepath.Join(dir, name), "one\ntwo\nthree\n")
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"anilist_password":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	lines, err := TailDaemonLogFile(dir, name, 2)
	if err != nil || !reflect.DeepEqual(lines, []string{"two", "three"}) {
		t.Fatalf("TailDaemonLogFile = (%q, %v), want the last two lines", lines, err)
	}
	for _, bad := range []string{"config.json", "../config.json", filepath.Join(dir, name), "daemon.log", ""} {
		if _, err := TailDaemonLogFile(dir, bad, 10); !errors.Is(err, ErrUnknownLogFile) {
			t.Errorf("TailDaemonLogFile(%q) error = %v, want ErrUnknownLogFile", bad, err)
		}
	}
}

// A rotated file's name is lumberjack's UTC stamp: read as UTC whatever the machine's zone, or
// "ended" and the export's cutoff move by the UTC offset.
func TestBackupTime_ReadsLumberjacksUTCStamp(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("UTC-5", -5*3600)
	t.Cleanup(func() { time.Local = old })
	got, ok := backupTime("daemon-2026-12-08T14-03-11.512.log.gz")
	want := time.Date(2026, 12, 8, 14, 3, 11, 512e6, time.UTC)
	if !ok || !got.Equal(want) {
		t.Fatalf("backupTime = (%v, %v), want %v", got, ok, want)
	}
}
