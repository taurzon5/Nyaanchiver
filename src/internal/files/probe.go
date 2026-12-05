package files

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// ProbeWritable checks a library or download folder: qBittorrent writes straight into it and
// nothing is linked, so any filesystem the app can create a file on works (exFAT, FAT32, SMB/NFS
// shares without hardlinks included). It creates the folder if missing, writes a small file
// and removes it.
func ProbeWritable(dir string) error {
	if err := ensureLibrary(dir); err != nil {
		return err
	}
	return libraryWrite(dir, writeProbe)
}

// CheckWritable is ProbeWritable for every check (decisions/225): it writes its probe file only the
// first time it checks dir and then once every reprobeEvery, and asks the system in between
// (CanWriteDir), so a check doesn't write to the library's disk, and doesn't wake it, each time.
// When the system says no, it probes for real, for the precise error.
func CheckWritable(dir string) error {
	if err := ensureLibrary(dir); err != nil {
		return err
	}
	return libraryWrite(dir, probeNowAndThen)
}

func ensureLibrary(dir string) error {
	if dir == "" {
		return fmt.Errorf("completed anime path is not configured")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("cannot create the library folder %s: %w", dir, err)
	}
	return nil
}

func libraryWrite(dir string, probe func(string) error) error {
	if err := probe(dir); err != nil {
		return fmt.Errorf("the library folder %s is not writable: %w", dir, err)
	}
	return nil
}

// ProbeIncompleteFolder checks incomplete_path (decisions/141). Unlike ProbeWritable it never
// creates the folder: when the drive holding it is not mounted, its mount point is an empty
// directory on the system disk, and creating the folder there would quietly fill that disk. It must
// be absolute, an existing directory, writable, and apart from the library: inside the library
// the media server would scan half-downloaded files, and a library inside it would be moved into
// itself. library is completed_anime_path; "" skips that last check.
func ProbeIncompleteFolder(dir, library string) error {
	return incompleteFolder(dir, library, writeProbe)
}

// CheckIncompleteFolder is ProbeIncompleteFolder for every check: its probe file only now and then,
// as CheckWritable (decisions/225).
func CheckIncompleteFolder(dir, library string) error {
	return incompleteFolder(dir, library, probeNowAndThen)
}

func incompleteFolder(dir, library string, probe func(string) error) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("the incomplete downloads folder must be an absolute path: %q", dir)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("the incomplete downloads folder %s does not exist or is not reachable (is its drive mounted?): %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("the incomplete downloads folder %s is not a folder", dir)
	}
	if library != "" {
		if inside(dir, library) || inside(library, dir) {
			return fmt.Errorf("the incomplete downloads folder %s must be outside the library %s, and the library outside it", dir, library)
		}
	}
	if err := probe(dir); err != nil {
		return fmt.Errorf("the incomplete downloads folder %s is not writable: %w", dir, err)
	}
	return nil
}

// writeProbe writes a small file into dir and removes it. A full disk is a reachable folder: the disk
// guard refuses the downloads, and the pass has to run to free space (pruning, deletions). Aborting
// it would leave the app stuck full (decisions/048).
func writeProbe(dir string) error {
	probe := filepath.Join(dir, ".aad_write_probe")
	if err := os.WriteFile(probe, []byte("aad"), 0644); err != nil {
		if isDiskFull(err) {
			_ = os.Remove(probe)
			return nil
		}
		return err
	}
	_ = os.Remove(probe)
	return nil
}

// reprobeEvery is how often a check writes its probe file into a folder the system says it may
// write to: often enough to catch a share whose permissions say yes while the server says no. Such
// a share (an SMB mount, whose permissions the client works out) can pass the checks in between for
// up to this long (decisions/225).
const reprobeEvery = 24 * time.Hour

var (
	probedMu sync.Mutex
	probedAt = map[string]time.Time{}
)

// probeNowAndThen writes the probe file the first time dir is checked and once every reprobeEvery;
// in between it asks the system, writing nothing (decisions/225).
func probeNowAndThen(dir string) error {
	probedMu.Lock()
	at, ok := probedAt[dir]
	probedMu.Unlock()
	// On Windows the system's answer is only "it exists" (CanWriteDir), so every check probes.
	if ok && runtime.GOOS != "windows" && time.Since(at) < reprobeEvery && CanWriteDir(dir) {
		return nil
	}
	if err := writeProbe(dir); err != nil {
		probedMu.Lock()
		delete(probedAt, dir)
		probedMu.Unlock()
		return err
	}
	probedMu.Lock()
	probedAt[dir] = time.Now()
	probedMu.Unlock()
	return nil
}

// inside reports whether path is base or below it.
func inside(path, base string) bool {
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(path))
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}
