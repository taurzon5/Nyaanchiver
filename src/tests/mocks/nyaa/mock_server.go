package main

import (
	"crypto/sha1"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}

	http.HandleFunc("/", handleNyaa)
	log.Printf("Mock Nyaa server starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

func handleNyaa(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// /download/<id>.torrent: a .torrent file from MOCK_NYAA_TORRENTS, for matching found files
	// (decisions/215). The sandbox points it at .sandbox/nyaa-torrents; drop <id>.torrent there.
	if id, ok := strings.CutPrefix(r.URL.Path, "/download/"); ok && strings.HasSuffix(id, ".torrent") {
		dir := os.Getenv("MOCK_NYAA_TORRENTS")
		name := filepath.Base(id)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if dir == "" || err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/x-bittorrent")
		w.Write(data)
		return
	}

	query := r.URL.Query().Get("q")
	scenario := os.Getenv("SCENARIO")

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	if scenario == "empty" || !strings.Contains(query, "6") {
		// Return empty results
		w.Write([]byte(getEmptyHTML()))
		return
	}

	// Return mock HTML with torrent results
	w.Write([]byte(getMockHTML(query)))
}

func getEmptyHTML() string {
	return `<!DOCTYPE html>
<html>
<head><title>Nyaa - Mock</title></head>
<body>
	<table class="torrent-list">
		<tbody>
		</tbody>
	</table>
</body>
</html>`
}

func getMockHTML(query string) string {
	// Extract episode number from query if possible
	episode := "6"
	if strings.Contains(query, " ") {
		parts := strings.Fields(query)
		if len(parts) > 1 {
			episode = parts[len(parts)-1]
		}
	}

	// A real magnet: a v1 info hash (made from the title, so each episode is its own torrent) and the
	// title as its name, which the mock qBittorrent turns into the file it "downloads".
	title := fmt.Sprintf("Test Anime - %s [1080p][SubsPlease]", episode)
	magnet := fmt.Sprintf("magnet:?xt=urn:btih:%x&amp;dn=%s", sha1.Sum([]byte(title)), url.QueryEscape(title))

	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head><title>Nyaa - Mock</title></head>
<body>
	<table class="torrent-list">
		<tbody>
			<tr>
				<td></td>
				<td>
					<a href="#" class="comments">Comments</a>
					<a href="/view/12345">%s</a>
				</td>
				<td>
					<a href="/download/12345.torrent">DL</a>
					<a href="%s">Magnet</a>
				</td>
				<td></td>
				<td></td>
				<td>100</td>
			</tr>
		</tbody>
	</table>
</body>
</html>`, title, magnet)
}
