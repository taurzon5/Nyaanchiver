package files

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"

	"encoding/xml"
	"path/filepath"
	"strconv"
	"strings"
)

// Librarian keeps the Jellyfin library around the files qBittorrent writes straight into it: the
// series tvshow.nfo, and removing an episode's file with its sidecar or a folder left with no video.
// There is no hardlink anywhere any more: hardlink mode went with the built-in client
// (decisions/021), and a file it linked into the library is an ordinary file to the app.
type Librarian interface {
	// RemoveFromLibrary deletes a single library file and, once that file is gone, its sibling with
	// the same basename and a `.nfo` extension (Jellyfin's episode sidecar). A missing file is not
	// an error. A path that is itself `.nfo` is not given a further sidecar. A sidecar Remove
	// failure is logged and does not fail the call once the video is gone.
	RemoveFromLibrary(path string) error
	// RemoveFolderIfNoVideo deletes dir and everything in it when it contains no video files
	// (recursive). A remaining video leaves the folder untouched. A missing directory is not an
	// error.
	RemoveFolderIfNoVideo(dir string) error
	// WriteShowNFO writes dir/tvshow.nfo with the AniList id, never overwriting one that is there
	// (decisions/044). Organize calls it for the series folder.
	WriteShowNFO(dir, animeName string, animeID int)
}

type organizer struct {
	fs FileSystem
}

// NewLibrarian returns a Librarian backed by the given FileSystem.
func NewLibrarian(fs FileSystem) *organizer {
	return &organizer{fs: fs}
}

// The extension list lives in the nyaa package: PackFileRange reads the SAME list of pack
// files before downloading, and two extension lists would diverge.
func isVideoFile(name string) bool {
	return nyaa.IsVideoFile(name)
}

// sanitizeName strips filesystem-invalid characters. The season marker is KEPT: one
// folder per AniList entry (decisions/045).
func sanitizeName(name string) string {
	sanitized := stripInvalidChars(name)
	sanitized = strings.TrimSpace(sanitized)
	sanitized = strings.ReplaceAll(sanitized, "  ", " ")
	return sanitized
}

// SanitizeName is sanitizeName for the placement, which names the series folder and the episode
// files itself (daemon/placement.go). Same rules as hardlink mode's entry folders had, so a series
// folder and such a folder of the same title come out identical.
func SanitizeName(name string) string {
	return sanitizeName(name)
}

func stripInvalidChars(name string) string {
	invalidChars := []string{":", "<", ">", "|", "?", "*", "\"", "\\", "/"}
	sanitized := name
	for _, char := range invalidChars {
		sanitized = strings.ReplaceAll(sanitized, char, "")
	}
	return sanitized
}

type nfoUniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr"`
	Value   string `xml:",chardata"`
}

type nfoTVShow struct {
	XMLName  xml.Name    `xml:"tvshow"`
	Title    string      `xml:"title"`
	UniqueID nfoUniqueID `xml:"uniqueid"`
}

// writeShowNFO writes tvshow.nfo with the AniList id so Jellyfin (AniList plugin)
// matches by id. Does not overwrite an existing nfo — the user may have adjusted the match
// by hand. Failure here does not invalidate the episode files, so it only logs. Returns true if it
// wrote.
func (o *organizer) writeShowNFO(destDir, animeName string, animeID int) bool {
	if animeID <= 0 {
		return false
	}
	path := filepath.Join(destDir, "tvshow.nfo")
	if _, err := o.fs.Stat(path); err == nil {
		return false
	}

	data, err := xml.MarshalIndent(nfoTVShow{
		Title: animeName,
		// "AniList" with this capitalization is the value of ProviderNames.AniList in
		// jellyfin-plugin-anilist. Jellyfin's ProviderIds is OrdinalIgnoreCase, so
		// lowercase would also match — we write it equal to the provider so we don't depend on that.
		UniqueID: nfoUniqueID{Type: "AniList", Default: true, Value: strconv.Itoa(animeID)},
	}, "", "  ")
	if err != nil {
		logger.Logger.Warn().Err(err).Str("path", path).Msg("Failed to build tvshow.nfo")
		return false
	}
	data = append([]byte(xml.Header), append(data, '\n')...)

	if err := o.fs.WriteFile(path, data, 0644); err != nil {
		logger.Logger.Warn().Err(err).Str("path", path).Msg("Failed to write tvshow.nfo")
		return false
	}
	return true
}

// BackfillShowNFOs writes tvshow.nfo for the hardlink era's entry folders that were in the library
// before the nfo existed: organize only runs for a new episode, so without this an anime that
// already finished would never get the file. (A placed torrent's series folder gets its nfo at
// organize.)
// The folder comes from LibraryPaths, not from the anime name, so it matches what was actually
// created on disk (sanitization, manual rename). One folder per anime; a folder gone from
// disk is skipped.
//
// MUST ONLY RUN WITH AnimeIDs ALREADY MIGRATED to media ids (decisions/043): because the
// nfo is never overwritten, writing an entry id here would be permanent.
func (o *organizer) BackfillShowNFOs(episodes []EpisodeStruct) {
	seen := make(map[string]bool)
	written := 0
	for _, ep := range episodes {
		// A direct-mode record's first path is inside Season NN/: the nfo belongs one level up,
		// with the series id, and organize already wrote it there.
		if ep.AnimeID <= 0 || len(ep.LibraryPaths) == 0 || ep.DirectLibrary {
			continue
		}
		dir := filepath.Dir(ep.LibraryPaths[0])
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if _, err := o.fs.Stat(dir); err != nil {
			continue // folder removed from the library by something else
		}
		if o.writeShowNFO(dir, ep.AnimeName, ep.AnimeID) {
			written++
		}
	}
	if written > 0 {
		logger.Logger.Info().Int("count", written).Msg("Backfilled tvshow.nfo for existing library folders")
	}
}

func (o *organizer) RemoveFromLibrary(path string) error {
	if path == "" {
		return nil
	}
	if err := o.fs.Remove(path); err != nil {
		if _, statErr := o.fs.Stat(path); statErr == nil {
			// Still on disk — leave the sidecar; Jellyfin still has an episode.
			return err
		}
		// Already gone — not an error; still try the sidecar.
	}
	if strings.EqualFold(filepath.Ext(path), ".nfo") {
		return nil
	}
	sidecar := strings.TrimSuffix(path, filepath.Ext(path)) + ".nfo"
	if err := o.fs.Remove(sidecar); err != nil {
		if _, statErr := o.fs.Stat(sidecar); statErr == nil {
			logger.Logger.Warn().Err(err).Str("path", sidecar).Msg("Failed to remove episode nfo sidecar")
		}
	}
	return nil
}

func (o *organizer) RemoveFolderIfNoVideo(dir string) error {
	if dir == "" {
		return nil
	}
	if _, err := o.fs.Stat(dir); err != nil {
		return nil
	}
	videos, err := o.collectVideoFiles(dir)
	if err != nil {
		return err
	}
	if len(videos) > 0 {
		return nil
	}
	// A download in progress is "<name>.mkv.part" (torrents/placement.go): not a video by
	// extension, but a video all the same, and qBittorrent is writing it. A hardlink-era entry
	// folder and a series folder of the same title are the same folder.
	partial, err := o.hasPartialVideo(dir)
	if err != nil || partial {
		return err
	}
	return o.removeTree(dir)
}

// hasPartialVideo reports whether dir (recursively) holds a video still downloading in direct
// library mode, "<name>.<video ext>.part".
func (o *organizer) hasPartialVideo(dir string) (bool, error) {
	entries, err := o.fs.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.IsDir() {
			found, err := o.hasPartialVideo(filepath.Join(dir, e.Name()))
			if err != nil || found {
				return found, err
			}
			continue
		}
		if name, ok := strings.CutSuffix(e.Name(), ".part"); ok && isVideoFile(name) {
			return true, nil
		}
	}
	return false, nil
}

// removeTree deletes path and everything under it using ReadDir + Remove. FileSystem
// has no RemoveAll.
func (o *organizer) removeTree(path string) error {
	entries, err := o.fs.ReadDir(path)
	if err != nil {
		return o.fs.Remove(path)
	}
	for _, e := range entries {
		child := filepath.Join(path, e.Name())
		if e.IsDir() {
			if err := o.removeTree(child); err != nil {
				return err
			}
			continue
		}
		if err := o.fs.Remove(child); err != nil {
			return err
		}
	}
	return o.fs.Remove(path)
}

// collectVideoFiles returns the video-file paths under root, relative to root.
func (o *organizer) collectVideoFiles(root string) ([]string, error) {
	var out []string
	var walk func(dir, rel string) error
	walk = func(dir, rel string) error {
		entries, err := o.fs.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			childRel := filepath.Join(rel, e.Name())
			childAbs := filepath.Join(dir, e.Name())
			if e.IsDir() {
				if err := walk(childAbs, childRel); err != nil {
					return err
				}
				continue
			}
			if isVideoFile(e.Name()) {
				out = append(out, childRel)
			}
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return nil, err
	}
	return out, nil
}

func (o *organizer) WriteShowNFO(dir, animeName string, animeID int) {
	o.writeShowNFO(dir, animeName, animeID)
}
