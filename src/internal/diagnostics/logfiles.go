package diagnostics

import (
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// The log viewer's files: daemon.log, the one the daemon writes to now, and lumberjack's rotated
// ones, compressed. The viewer reads any of them by name, raw like the live log, never redacted:
// it is the user's own screen, behind the login. The export is what gets handed over, redacted.

// LogFile is one of the daemon's log files.
type LogFile struct {
	Name string `json:"name" example:"daemon-2026-12-08T14-03-11.512.log.gz"`
	// Size is the file's size on disk: compressed for a rotated one.
	Size int64 `json:"size" example:"1048576"`
	// Current is daemon.log, the file the daemon writes to now.
	Current bool `json:"current"`
	// Ended is when the file's last line was written: a rotated file's name says it (lumberjack
	// names it when it rotates it out), the current one's is its modification time.
	Ended time.Time `json:"ended"`
}

// ErrUnknownLogFile is a name that is not one of the daemon's log files in the folder.
var ErrUnknownLogFile = errors.New("no such log file")

// DaemonLogFiles lists the daemon's log files in dir: the current one first, then the rotated ones,
// newest first.
func DaemonLogFiles(dir string) []LogFile {
	var out []LogFile
	files := daemonLogFiles(dir, time.Time{})
	for i := len(files) - 1; i >= 0; i-- {
		st, err := os.Stat(files[i])
		if err != nil {
			continue
		}
		name := filepath.Base(files[i])
		f := LogFile{Name: name, Size: st.Size(), Current: name == logFileName, Ended: st.ModTime()}
		if ended, ok := backupTime(name); ok {
			f.Ended = ended
		}
		out = append(out, f)
	}
	return out
}

// TailDaemonLogFile returns the last n lines of one of dir's log files, oldest first, a rotated one
// decompressed. The name must be one DaemonLogFiles lists: nothing else in the folder is read, so a
// name with a path in it reads nothing.
func TailDaemonLogFile(dir, name string, n int) ([]string, error) {
	known := false
	for _, f := range DaemonLogFiles(dir) {
		if f.Name == name {
			known = true
			break
		}
	}
	if !known {
		return nil, ErrUnknownLogFile
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var src io.Reader = f
	if strings.HasSuffix(name, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		src = gz
	}
	lines, _, err := logger.TailLines(src, n)
	return lines, err
}
