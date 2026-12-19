package main

import (
	"crypto/sha1"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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

	// English Literature (3_1) for the books' daily sweep and daily scan (decisions/291): its listing
	// holds literatureUploads, uploaded an hour ago, and each one's view page lists its files.
	if id, ok := strings.CutPrefix(r.URL.Path, "/view/"); ok {
		if up, found := literatureUpload(id); found {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(literatureViewHTML(up)))
			return
		}
	}
	if q := r.URL.Query(); q.Get("c") == "3_1" && q.Get("q") == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if p := q.Get("p"); p != "" && p != "1" {
			w.Write([]byte(getEmptyHTML()))
			return
		}
		w.Write([]byte(literatureListingHTML()))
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

// literatureUploads are the English Literature listing's rows: a volume, a two-volume pack and a
// bundle the scan skips. Files are name and MiB.
type litUpload struct {
	id    int
	name  string
	files [][2]string
}

var literatureUploads = []litUpload{
	{900001, "Harem Camp v01 (2026) (Digital) (Ushi)", [][2]string{{"Harem Camp v01 (2026) (Digital) (Ushi).cbz", "138.0"}}},
	{900002, "Unknown Sandbox Title v01-02 (2026) (Digital) (Oak)", [][2]string{
		{"Unknown Sandbox Title v01 (2026) (Digital) (Oak).cbz", "150.0"},
		{"Unknown Sandbox Title v02 (2026) (Digital) (Oak).cbz", "150.0"},
		{"cover.jpg", "1.0"},
	}},
	{900003, "(Partial) Weekly K Manga Chapter Updates - Week 51 2026 (Digital) (The K-Team)", [][2]string{{"Week 51/Some Manga 101.cbz", "20.0"}}},
}

func literatureUpload(id string) (litUpload, bool) {
	n, err := strconv.Atoi(strings.TrimSuffix(id, "/"))
	if err != nil {
		return litUpload{}, false
	}
	for _, up := range literatureUploads {
		if up.id == n {
			return up, true
		}
	}
	return litUpload{}, false
}

func uploadMiB(up litUpload) float64 {
	total := 0.0
	for _, f := range up.files {
		v, _ := strconv.ParseFloat(f[1], 64)
		total += v
	}
	return total
}

func literatureListingHTML() string {
	at := time.Now().Add(-time.Hour).Unix()
	var rows strings.Builder
	// Newest first, as Nyaa lists them.
	for i := len(literatureUploads) - 1; i >= 0; i-- {
		up := literatureUploads[i]
		magnet := fmt.Sprintf("magnet:?xt=urn:btih:%x&amp;dn=%s", sha1.Sum([]byte(up.name)), url.QueryEscape(up.name))
		fmt.Fprintf(&rows, `
			<tr class="default">
				<td><a href="/?c=3_1">Literature</a></td>
				<td><a href="/view/%d">%s</a></td>
				<td><a href="/download/%d.torrent">DL</a> <a href="%s">Magnet</a></td>
				<td>%.1f MiB</td>
				<td data-timestamp="%d">now</td>
				<td>25</td>
				<td>2</td>
				<td>40</td>
			</tr>`, up.id, up.name, up.id, magnet, uploadMiB(up), at)
	}
	return `<!DOCTYPE html><html><head><title>Nyaa - Mock</title></head><body>
	<table class="torrent-list"><tbody>` + rows.String() + `
	</tbody></table></body></html>`
}

func literatureViewHTML(up litUpload) string {
	var files strings.Builder
	for _, f := range up.files {
		fmt.Fprintf(&files, `<li><i class="fa fa-file"></i>%s <span class="file-size">(%s MiB)</span></li>`, f[0], f[1])
	}
	return `<!DOCTYPE html><html><head><title>Nyaa - Mock</title></head><body>
	<div id="torrent-description">A mock Literature upload.</div>
	<div class="torrent-file-list"><ul>` + files.String() + `</ul></div></body></html>`
}
