// Mock of Kitsu's manga API for the sandbox: the search the book scans and Add book make, and one
// title by its id. It knows the titles below only, so a search for anything else finds nothing.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
)

type attributes struct {
	Canonical   string            `json:"canonicalTitle"`
	Titles      map[string]string `json:"titles"`
	Abbreviated []string          `json:"abbreviatedTitles"`
	Subtype     string            `json:"subtype"`
	VolumeCount *int              `json:"volumeCount"`
	Status      string            `json:"status"`
}

type manga struct {
	ID         string     `json:"id"`
	Attributes attributes `json:"attributes"`
}

func count(n int) *int { return &n }

// The first is the mock Nyaa's Harem Camp under its other title, so following it by either name takes
// that upload.
var titles = []manga{
	{"101", attributes{"Haremu Kyanpu", map[string]string{"en": "Harem Camp", "en_jp": "Haremu Kyanpu"}, []string{"HC"}, "manga", count(3), "finished"}},
	{"102", attributes{"Mokku Noberu", map[string]string{"en": "Mock Novel"}, nil, "novel", nil, "current"}},
	{"103", attributes{"Mokku Yomikiri", map[string]string{"en": "Mock One-Shot"}, nil, "oneshot", count(1), "finished"}},
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8084"
	}
	answer := func(w http.ResponseWriter, r *http.Request, data any) {
		log.Printf("%s %s", r.Method, r.URL)
		// As Kitsu: 406 to anything but its JSON:API type.
		if r.Header.Get("Accept") != "application/vnd.api+json" {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}
	http.HandleFunc("GET /manga", func(w http.ResponseWriter, r *http.Request) {
		term := strings.ToLower(r.URL.Query().Get("filter[text]"))
		found := []manga{}
		for _, t := range titles {
			names := t.Attributes.Canonical
			for _, n := range t.Attributes.Titles {
				names += "\n" + n
			}
			if term != "" && strings.Contains(strings.ToLower(names), term) {
				found = append(found, t)
			}
		}
		answer(w, r, found)
	})
	http.HandleFunc("GET /manga/{id}", func(w http.ResponseWriter, r *http.Request) {
		for _, t := range titles {
			if t.ID == r.PathValue("id") {
				answer(w, r, t)
				return
			}
		}
		http.NotFound(w, r)
	})
	log.Printf("Mock Kitsu server starting on port %s", port)
	log.Fatal(http.ListenAndServe("127.0.0.1:"+port, nil))
}
