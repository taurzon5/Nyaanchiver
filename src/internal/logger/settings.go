package logger

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/rs/zerolog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Rotation is how much of daemon.log is kept: the file rotates at MaxSizeMB, and the rotated files
// (gzipped) are kept up to MaxFiles of them and MaxAgeDays old, whichever comes first.
type Rotation struct {
	MaxSizeMB  int
	MaxFiles   int
	MaxAgeDays int
}

// DefaultRotation is what Init starts with and what config.json's log_* fields default to: enough
// to read back a few weeks of a debug-level log after a bug (decisions/222).
var DefaultRotation = Rotation{MaxSizeMB: 20, MaxFiles: 10, MaxAgeDays: 90}

// Levels are log_level's values, the empty default first: debug in a dev run, info otherwise.
var Levels = []string{"", "debug", "info", "warn", "error"}

// ParseLevel reads a log_level value; "" is the run's default.
func ParseLevel(s string) (zerolog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return defaultLevel(devDefault), nil
	case "debug":
		return zerolog.DebugLevel, nil
	case "info":
		return zerolog.InfoLevel, nil
	case "warn", "warning":
		return zerolog.WarnLevel, nil
	case "error":
		return zerolog.ErrorLevel, nil
	}
	return zerolog.NoLevel, fmt.Errorf("unknown log level %q (debug, info, warn, error, or empty for the default)", s)
}

func defaultLevel(development bool) zerolog.Level {
	if development {
		return zerolog.DebugLevel
	}
	return zerolog.InfoLevel
}

// Configure applies config.json's log settings to the running logger: the level at once, and a
// changed rotation by switching daemon.log to a new lumberjack logger. A debug run (InitDebug)
// keeps its debug level and has no daemon.log. An unknown level is reported and leaves the level
// as it was.
func Configure(level string, rot Rotation) error {
	var err error
	if !pinned.Load() {
		var l zerolog.Level
		if l, err = ParseLevel(level); err == nil && zerolog.GlobalLevel() != l {
			// Written while the lower of the two levels is on, so a move to warn is in the log too.
			if l > zerolog.GlobalLevel() {
				Logger.Info().Str("log_level", l.String()).Msg("Log level changed")
				zerolog.SetGlobalLevel(l)
			} else {
				zerolog.SetGlobalLevel(l)
				Logger.Info().Str("log_level", l.String()).Msg("Log level changed")
			}
		}
	}
	rot = rot.withDefaults()
	rotMu.Lock()
	defer rotMu.Unlock()
	if logFile == nil || current == rot {
		return err
	}
	old := logFile
	logFile = newRotator(logFilePath, rot)
	fileOut.set(logFile)
	_ = old.Close()
	return err
}

var (
	rotMu   sync.Mutex
	current = DefaultRotation
)

func (r Rotation) withDefaults() Rotation {
	if r.MaxSizeMB <= 0 {
		r.MaxSizeMB = DefaultRotation.MaxSizeMB
	}
	if r.MaxFiles <= 0 {
		r.MaxFiles = DefaultRotation.MaxFiles
	}
	if r.MaxAgeDays <= 0 {
		r.MaxAgeDays = DefaultRotation.MaxAgeDays
	}
	return r
}

func newRotator(path string, r Rotation) *lumberjack.Logger {
	r = r.withDefaults()
	rotMuCurrent(r)
	return &lumberjack.Logger{
		Filename:   path,
		MaxSize:    r.MaxSizeMB,
		MaxBackups: r.MaxFiles,
		MaxAge:     r.MaxAgeDays,
		Compress:   true,
	}
}

// rotMuCurrent records the rotation in use; callers hold rotMu or run before any logging (Init).
func rotMuCurrent(r Rotation) { current = r }

// swapWriter is an io.Writer whose target can be replaced while others write.
type swapWriter struct {
	mu sync.RWMutex
	w  io.Writer
}

func (s *swapWriter) set(w io.Writer) {
	s.mu.Lock()
	s.w = w
	s.mu.Unlock()
}

func (s *swapWriter) Write(p []byte) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.w == nil {
		return len(p), nil
	}
	return s.w.Write(p)
}

// minLevelWriter passes on only the lines at min or above: the console's copy of the log.
type minLevelWriter struct {
	w   io.Writer
	min zerolog.Level
}

func (m minLevelWriter) Write(p []byte) (int, error) { return m.w.Write(p) }

func (m minLevelWriter) WriteLevel(l zerolog.Level, p []byte) (int, error) {
	if l < m.min {
		return len(p), nil
	}
	return m.w.Write(p)
}

// consoleLevel is the lowest level the console gets: LOG_CONSOLE_LEVEL when set (debug, info, warn,
// error), else everything in a dev run and warnings and errors in production, where the console is
// a second copy of daemon.log on disk (decisions/225).
func consoleLevel(development bool) zerolog.Level {
	if v := strings.TrimSpace(os.Getenv("LOG_CONSOLE_LEVEL")); v != "" {
		if l, err := ParseLevel(v); err == nil {
			return l
		}
	}
	if development {
		return zerolog.TraceLevel
	}
	return zerolog.WarnLevel
}
