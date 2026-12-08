package torrents

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
)

// RootMarkerName identifies the library a backend is bound to. It lives INSIDE the
// library, so it travels with the folder when the user moves it and disappears from the
// configured path when the folder is moved away or trashed.
const RootMarkerName = ".aad_root"

// rootIDFileName holds the same id OUTSIDE the library (in the data dir, next to
// state.db). The pair is what makes a swap detectable: the expected
// id survives where the user cannot move it, the actual id vanishes with the folder.
const rootIDFileName = "download_root.id"

// newRootID returns a random identifier for a download root.
func newRootID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// readRootID reads an id file, returning "" when it is missing or empty. Any other read
// error is returned: treating an unreadable marker as "missing" would report a swap that
// did not happen and wipe the library records for a permissions glitch.
func readRootID(path string) (string, error) {
	id, _, err := readRootMarker(path)
	return id, err
}

// readRootMarker is readRootID plus whether the file is there at all: an empty marker that is
// there is a write cut short, not a folder that lost its marker (checkRootMarkers).
func readRootMarker(path string) (id string, present bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	return strings.TrimSpace(string(data)), true, nil
}

// writeRootID writes id to path only when the file doesn't hold it already, and through a temp file
// and a rename: rewritten in place on every connect, a crash between the truncate and the write
// left an empty marker (decisions/034, decisions/225). It never creates path's folder: a library
// that isn't there may be a drive that isn't mounted, and creating it would put a library on the
// system disk under the empty mount point.
func writeRootID(path, id string) error {
	if cur, err := readRootID(path); err == nil && cur == id {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(id), 0644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
