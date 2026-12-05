package logger

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// log_level moves the level of the running logger, an unknown one is refused and leaves it, and a
// new rotation replaces the lumberjack logger while daemon.log keeps being written (decisions/222).
func TestConfigure_LevelAndRotation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	original := Logger
	pinned.Store(false)
	t.Cleanup(func() { Logger = original; zerolog.SetGlobalLevel(zerolog.TraceLevel) })

	Init(false)
	if zerolog.GlobalLevel() != zerolog.InfoLevel {
		t.Fatalf("production starts at info, got %v", zerolog.GlobalLevel())
	}
	if err := Configure("debug", Rotation{}); err != nil {
		t.Fatal(err)
	}
	if zerolog.GlobalLevel() != zerolog.DebugLevel {
		t.Fatalf("log_level debug: got %v", zerolog.GlobalLevel())
	}
	if err := Configure("loud", Rotation{}); err == nil {
		t.Fatal("an unknown level must be refused")
	}
	if zerolog.GlobalLevel() != zerolog.DebugLevel {
		t.Fatalf("a refused level must leave the level as it was, got %v", zerolog.GlobalLevel())
	}
	if err := Configure("", Rotation{}); err != nil || zerolog.GlobalLevel() != zerolog.InfoLevel {
		t.Fatalf(`"" is the default (info in production): got %v, %v`, zerolog.GlobalLevel(), err)
	}

	before := logFile
	if err := Configure("", Rotation{MaxSizeMB: 1, MaxFiles: 2, MaxAgeDays: 3}); err != nil {
		t.Fatal(err)
	}
	if logFile == before || logFile.MaxSize != 1 || logFile.MaxBackups != 2 || logFile.MaxAge != 3 {
		t.Fatalf("rotation not applied: %+v", logFile)
	}
	if err := Configure("", Rotation{MaxSizeMB: 1, MaxFiles: 2, MaxAgeDays: 3}); err != nil {
		t.Fatal(err)
	}
	Logger.Info().Msg("after the swap")
	data, err := os.ReadFile(logFilePath)
	if err != nil || !strings.Contains(string(data), "after the swap") {
		t.Fatalf("daemon.log not written after the rotation swap: %v\n%s", err, data)
	}
}

func TestConfigure_DebugRunStaysAtDebug(t *testing.T) {
	pinned.Store(true)
	t.Cleanup(func() { pinned.Store(false); zerolog.SetGlobalLevel(zerolog.TraceLevel) })
	zerolog.SetGlobalLevel(zerolog.DebugLevel)
	if err := Configure("error", Rotation{}); err != nil {
		t.Fatal(err)
	}
	if zerolog.GlobalLevel() != zerolog.DebugLevel {
		t.Fatalf("a debug run must keep debug, got %v", zerolog.GlobalLevel())
	}
}

// Every line logged while a check runs carries its check_id, and none after it ends.
func TestBeginCheck_TagsLinesUntilEnd(t *testing.T) {
	var buf bytes.Buffer
	l := zerolog.New(&buf).Hook(traceHook{})
	id, end := BeginCheck()
	l.Info().Msg("during")
	end()
	l.Info().Msg("after")
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"check_id":"`+id+`"`) || strings.Contains(lines[1], "check_id") {
		t.Fatalf("lines = %q", lines)
	}
	if CurrentCheck() != "" {
		t.Fatalf("check still current after end: %q", CurrentCheck())
	}
}

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]zerolog.Level{"debug": zerolog.DebugLevel, "INFO": zerolog.InfoLevel, "warning": zerolog.WarnLevel, " error ": zerolog.ErrorLevel} {
		if got, err := ParseLevel(in); err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseLevel("trace"); err == nil {
		t.Error("trace is not offered")
	}
}

// In production the console, a second copy of daemon.log on disk (the journal, Docker's log file),
// gets warnings and errors only; LOG_CONSOLE_LEVEL brings the rest back (decisions/225).
func TestConsoleGetsWarningsOnlyInProduction(t *testing.T) {
	var console bytes.Buffer
	l := zerolog.New(zerolog.MultiLevelWriter(minLevelWriter{w: &console, min: consoleLevel(false)}))
	l.Info().Msg("routine")
	l.Warn().Msg("worth seeing")
	if strings.Contains(console.String(), "routine") || !strings.Contains(console.String(), "worth seeing") {
		t.Fatalf("console got:\n%s", console.String())
	}
	if consoleLevel(true) != zerolog.TraceLevel {
		t.Error("a dev run's console gets everything")
	}
	t.Setenv("LOG_CONSOLE_LEVEL", "info")
	if consoleLevel(false) != zerolog.InfoLevel {
		t.Errorf("LOG_CONSOLE_LEVEL=info: got %v", consoleLevel(false))
	}
	t.Setenv("LOG_CONSOLE_LEVEL", "loud")
	if consoleLevel(false) != zerolog.WarnLevel {
		t.Error("an unknown LOG_CONSOLE_LEVEL falls back to the default")
	}
}

// Through Init itself, as the daemon starts: info stays out of stderr and goes to daemon.log, a
// warning goes to both. Catches the console writer losing its level filter (an io.MultiWriter
// instead of zerolog.MultiLevelWriter).
func TestInit_ConsoleGetsWarningsDaemonLogGetsAll(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LOG_CONSOLE_LEVEL", "")
	original, originalErr := Logger, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	pinned.Store(false)
	t.Cleanup(func() { Logger, os.Stderr = original, originalErr; zerolog.SetGlobalLevel(zerolog.TraceLevel) })

	Init(false)
	Logger.Info().Msg("routine line")
	Logger.Warn().Msg("warning line")
	os.Stderr = originalErr
	_ = w.Close()
	console, _ := io.ReadAll(r)
	file, _ := os.ReadFile(logFilePath)

	if strings.Contains(string(console), "routine line") || !strings.Contains(string(console), "warning line") {
		t.Errorf("stderr got:\n%s", console)
	}
	if !strings.Contains(string(file), "routine line") || !strings.Contains(string(file), "warning line") {
		t.Errorf("daemon.log got:\n%s", file)
	}
}
