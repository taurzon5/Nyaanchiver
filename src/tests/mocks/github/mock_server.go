// Mock of the GitHub endpoints the daemon calls for the update check: the latest release (the
// stable channel) and the release list (the pre-release channel). LATEST_TAG sets the tag both
// answer (default v99.0.0, newer than any build).
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8082"
	}
	tag := os.Getenv("LATEST_TAG")
	if tag == "" {
		tag = "v99.0.0"
	}
	release := fmt.Sprintf(`{"tag_name":%q,"html_url":"https://github.com/taurzon5/Nyaanchiver/releases/tag/%s","draft":false,"prerelease":%t}`,
		tag, tag, strings.Contains(tag, "-"))

	http.HandleFunc("/repos/taurzon5/Nyaanchiver/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, release)
	})
	http.HandleFunc("/repos/taurzon5/Nyaanchiver/releases", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, "["+release+"]")
	})
	log.Printf("Mock GitHub server starting on port %s (latest %s)", port, tag)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
