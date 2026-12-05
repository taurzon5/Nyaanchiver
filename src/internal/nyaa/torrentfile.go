package nyaa

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// maxTorrentFileBytes bounds a .torrent download. A 1,500-file megapack with small pieces stays
// well under it; anything bigger is no metainfo Nyaa serves.
const maxTorrentFileBytes = 16 << 20

// DownloadURL is the /download/<id>.torrent address of a Nyaa id, including the NYAA_URL override.
func DownloadURL(nyaaID int) string {
	return getNyaaBaseURL() + "/download/" + strconv.Itoa(nyaaID) + ".torrent"
}

func torrentFilePath(nyaaID int) string {
	dir := fileListDir.Load()
	if dir == nil || *dir == "" || nyaaID <= 0 {
		return ""
	}
	return filepath.Join(*dir, strconv.Itoa(nyaaID)+".torrent")
}

// FetchTorrentMetafile returns the .torrent file of a Nyaa upload: the kept copy, else Nyaa's (one request,
// paced like every other). An upload's torrent never changes, so it is kept next to the file lists
// for good: matching files on disk reads it again for every scan of the same folder
// (decisions/215). The URL is built here, never taken from a caller (decisions/105).
func FetchTorrentMetafile(nyaaID int) ([]byte, error) {
	if nyaaID <= 0 {
		return nil, fmt.Errorf("invalid nyaa id %d", nyaaID)
	}
	cached := torrentFilePath(nyaaID)
	if cached != "" {
		data, err := os.ReadFile(cached)
		if err == nil && len(data) > 0 && data[0] == 'd' {
			return data, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			logger.Logger.Debug().Err(err).Int("nyaa_id", nyaaID).Msg("Failed to read the kept torrent file")
		}
	}

	waitForRequestSlot()
	u := DownloadURL(nyaaID)
	logger.Logger.Debug().Str("url", u).Msg("Fetching Nyaa torrent file")
	resp, err := httpGet(u)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch the torrent file of %d: %w", nyaaID, ErrNyaaUnavailable)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("torrent %d not found: %w", nyaaID, ErrTorrentNotFound)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("failed to fetch the torrent file of %d (status %d): %w", nyaaID, resp.StatusCode, ErrNyaaUnavailable)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxTorrentFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the torrent file of %d: %w", nyaaID, ErrNyaaUnavailable)
	}
	if len(data) > maxTorrentFileBytes {
		return nil, fmt.Errorf("the torrent file of %d is over %d bytes", nyaaID, maxTorrentFileBytes)
	}
	// A page in its place (an outage answered with 200) is never kept: a metainfo is a dictionary.
	if len(data) == 0 || data[0] != 'd' {
		return nil, fmt.Errorf("Nyaa answered the torrent file of %d with something else: %w", nyaaID, ErrNyaaUnavailable)
	}
	if cached != "" {
		fileListMu.Lock()
		if err := os.MkdirAll(filepath.Dir(cached), 0o755); err == nil {
			tmp := cached + ".tmp"
			if err := os.WriteFile(tmp, data, 0o644); err == nil {
				_ = os.Rename(tmp, cached)
			}
		}
		fileListMu.Unlock()
	}
	return data, nil
}
