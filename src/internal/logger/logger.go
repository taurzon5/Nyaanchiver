package logger

import (
	"bufio"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/datadir"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gopkg.in/natefinch/lumberjack.v2"
)

var (
	Logger      zerolog.Logger
	logFile     *lumberjack.Logger
	logFilePath string
	// fileOut is what the logger writes daemon.log through, so a new rotation can replace the
	// lumberjack logger while others log (Configure).
	fileOut swapWriter
	// devDefault is Init's development flag: an empty log_level means debug in dev, info otherwise.
	devDefault bool
	// pinned is set by InitDebug: a debug run stays at debug whatever the config says.
	pinned atomic.Bool
)

func Init(development bool) {
	zerolog.CallerMarshalFunc = func(pc uintptr, file string, line int) string {
		return filepath.Base(file) + ":" + strconv.Itoa(line)
	}

	zerolog.TimeFieldFormat = time.RFC3339
	devDefault = development

	logDir, err := datadir.Path()
	if err != nil {
		logFilePath = ""
	} else {
		logFilePath = filepath.Join(logDir, "daemon.log")
		logFile = newRotator(logFilePath, DefaultRotation)
		fileOut.set(logFile)
	}

	// Setup console writer (for development) or stderr (for production)
	var consoleWriter io.Writer
	if development {
		consoleWriter = zerolog.ConsoleWriter{
			Out:        os.Stderr,
			TimeFormat: time.RFC3339,
			NoColor:    false,
		}
	} else {
		consoleWriter = os.Stderr
	}

	// The console is a second copy of daemon.log: under systemd it goes to the journal and in Docker
	// to Docker's log file, both on disk. In production it gets warnings and errors only, unless
	// LOG_CONSOLE_LEVEL says otherwise; with no daemon.log it gets everything (decisions/225).
	if logFile != nil {
		consoleWriter = minLevelWriter{w: consoleWriter, min: consoleLevel(development)}
	}
	writers := []io.Writer{consoleWriter}
	if logFile != nil {
		writers = append(writers, &fileOut)
	}

	// The logger itself lets every level through; the global level, an atomic, is what the
	// log_level setting moves while the daemon runs (decisions/222).
	// zerolog.MultiLevelWriter, not io.MultiWriter: the console's filter works in WriteLevel, which
	// io.MultiWriter never calls, so every line would reach the journal again (decisions/225).
	Logger = zerolog.New(zerolog.MultiLevelWriter(writers...)).
		With().
		Timestamp().
		Caller().
		Logger().
		Level(zerolog.TraceLevel).
		Hook(traceHook{})
	zerolog.SetGlobalLevel(defaultLevel(development))

	log.Logger = Logger
}

// InitDebug configures the logger for a one-shot debug run: console output
// stays pretty (same as Init(true)), but the structured JSONL trace goes to
// filePath instead of the production daemon.log. Returns a close func for
// the opened file — callers should defer it. Does not touch
// ~/.nyaanchiver in any way.
func InitDebug(filePath string) (close func() error, err error) {
	zerolog.CallerMarshalFunc = func(pc uintptr, file string, line int) string {
		return filepath.Base(file) + ":" + strconv.Itoa(line)
	}
	zerolog.TimeFieldFormat = time.RFC3339

	f, err := os.Create(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to create debug log file: %w", err)
	}

	consoleWriter := zerolog.ConsoleWriter{
		Out:        os.Stderr,
		TimeFormat: time.RFC3339,
		NoColor:    false,
	}

	multiWriter := io.MultiWriter(consoleWriter, f)

	Logger = zerolog.New(multiWriter).
		With().
		Timestamp().
		Caller().
		Logger().
		Level(zerolog.DebugLevel)
	zerolog.SetGlobalLevel(zerolog.DebugLevel)
	pinned.Store(true)

	log.Logger = Logger

	return f.Close, nil
}

// SetLevel sets the level every line is checked against. It moves only the global level, an
// atomic, so it is safe while other goroutines log.
func SetLevel(level zerolog.Level) {
	zerolog.SetGlobalLevel(level)
}

func WithError(err error) *zerolog.Event {
	return Logger.Error().Err(err).Stack()
}

func Debug(msg string) {
	Logger.Debug().Msg(msg)
}

func Info(msg string) {
	Logger.Info().Msg(msg)
}

func Warn(msg string) {
	Logger.Warn().Msg(msg)
}

func Error(msg string) {
	Logger.Error().Msg(msg)
}

func ErrorWithStack(err error, msg string) {
	Logger.Error().Err(err).Stack().Msg(msg)
}

func GetLogFilePath() string {
	return logFilePath
}

// GetExpectedLogFilePath returns the expected log file path without initializing the logger
// This is useful for CLI tools that need to read logs without initializing the logger
func GetExpectedLogFilePath() (string, error) {
	logDir, err := datadir.Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(logDir, "daemon.log"), nil
}

// TailLines reads r to the end and returns its last n lines (none when n < 1), without their line
// endings, and how many lines it has. A line can be of any length: one over bufio.Scanner's 64 KiB
// (a stack trace, a response body) used to fail the Logs page and `logs` until the log rotated.
func TailLines(r io.Reader, n int) (lines []string, total int, err error) {
	err = EachLine(r, func(line string) error {
		total++
		if n > 0 {
			lines = append(lines, line)
			// Trimmed now and then, not per line: a long log keeps at most 2n lines in memory.
			if len(lines) >= 2*n {
				lines = append(lines[:0:0], lines[len(lines)-n:]...)
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, total, nil
}

// EachLine calls fn with every line of r, of any length, without its line ending, and stops at the
// first error fn or the read returns. Every reader of a log goes through it or TailLines, never a
// bufio.Scanner: a scanner stops at the first line over its buffer, silently when Err goes unread.
func EachLine(r io.Reader, fn func(line string) error) error {
	reader := bufio.NewReader(r)
	for {
		line, readErr := reader.ReadString('\n')
		if line != "" {
			if err := fn(strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func Close() error {
	if logFile != nil {
		// lumberjack doesn't have a Close method, but we can set it to nil
		// The file will be closed when the program exits
		logFile = nil
	}
	return nil
}
