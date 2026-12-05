package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// The folder picker's view of the daemon's machine (Config's library and download folders): the
// folders inside one, so a path is picked instead of typed. It is the daemon's file system, not the
// browser's: in Docker the container's, in an LXC the container's. The whole file system, not only
// the configured folders: whoever reaches the app can already point the library anywhere, so
// listing folder names gives nothing more away (decisions/224). Listing writes nothing.

// maxFolders bounds one listing.
const maxFolders = 2000

// FolderEntry is one folder of a listing.
type FolderEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// FolderListing is GET /folders: path's folders, its parent ("" at a root), whether the daemon can
// write there, and whether the list was cut at maxFolders. With no path it lists the roots: "/" on
// Linux, the drives on Windows (path "").
type FolderListing struct {
	Path      string        `json:"path"`
	Parent    string        `json:"parent"`
	Writable  bool          `json:"writable"`
	Folders   []FolderEntry `json:"folders"`
	Truncated bool          `json:"truncated,omitempty"`
}

// handleFolders lists a folder's folders (GET ?path=) or creates one (POST {"path"}) in an existing
// parent, for the picker's New folder.
func handleFolders(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			listing, code, err := listFolders(r.URL.Query().Get("path"))
			if err != nil {
				folderError(w, code, err)
				return
			}
			JSONSuccess(w, http.StatusOK, listing)
		case http.MethodPost:
			var req struct {
				Path string `json:"path"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format")
				return
			}
			p := strings.TrimSpace(req.Path)
			if !filepath.IsAbs(p) {
				JSONError(w, http.StatusBadRequest, "INVALID_PATH", "The folder must be an absolute path")
				return
			}
			p = filepath.Clean(p)
			if info, err := os.Stat(filepath.Dir(p)); err != nil || !info.IsDir() {
				JSONError(w, http.StatusNotFound, "PATH_NOT_FOUND", "The folder to create it in does not exist: "+filepath.Dir(p))
				return
			}
			if err := os.Mkdir(p, 0o755); err != nil {
				if errors.Is(err, fs.ErrExist) {
					JSONError(w, http.StatusConflict, "FOLDER_EXISTS", "A file or folder with that name already exists")
					return
				}
				folderError(w, http.StatusInternalServerError, err)
				return
			}
			JSONSuccess(w, http.StatusOK, FolderEntry{Name: filepath.Base(p), Path: p})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST are allowed")
		}
	}
}

func folderError(w http.ResponseWriter, code int, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		JSONError(w, http.StatusNotFound, "PATH_NOT_FOUND", err.Error())
	case errors.Is(err, fs.ErrPermission):
		JSONError(w, http.StatusForbidden, "PERMISSION_DENIED", err.Error())
	case code == http.StatusBadRequest:
		JSONError(w, http.StatusBadRequest, "INVALID_PATH", err.Error())
	default:
		JSONInternalError(w, err)
	}
}

// listFolders reads path's folders, hidden ones (a leading dot) left out. A symlink to a folder is a
// folder. code is the HTTP status of an error that isn't a missing or forbidden path.
func listFolders(path string) (FolderListing, int, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		if runtime.GOOS == "windows" {
			return windowsDrives(), 0, nil
		}
		path = "/"
	}
	if !filepath.IsAbs(path) {
		return FolderListing{}, http.StatusBadRequest, errors.New("the folder must be an absolute path")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil {
		return FolderListing{}, 0, err
	}
	if !info.IsDir() {
		return FolderListing{}, http.StatusBadRequest, errors.New(path + " is not a folder")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return FolderListing{}, 0, err
	}
	out := FolderListing{Path: path, Writable: files.CanWriteDir(path), Folders: []FolderEntry{}}
	if parent := filepath.Dir(path); parent != path {
		out.Parent = parent
	} else if runtime.GOOS == "windows" {
		out.Parent = "" // a drive's parent is the drive list
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(path, name)
		if !e.IsDir() {
			if e.Type()&fs.ModeSymlink == 0 {
				continue
			}
			if target, err := os.Stat(full); err != nil || !target.IsDir() {
				continue
			}
		}
		if len(out.Folders) == maxFolders {
			out.Truncated = true
			break
		}
		out.Folders = append(out.Folders, FolderEntry{Name: name, Path: full})
	}
	slices.SortFunc(out.Folders, func(a, b FolderEntry) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, 0, nil
}

// windowsDrives lists the drives that answer, as the folders of the root.
func windowsDrives() FolderListing {
	out := FolderListing{Folders: []FolderEntry{}}
	for c := 'A'; c <= 'Z'; c++ {
		drive := string(c) + `:\`
		if _, err := os.Stat(drive); err == nil {
			out.Folders = append(out.Folders, FolderEntry{Name: string(c) + ":", Path: drive})
		}
	}
	return out
}
