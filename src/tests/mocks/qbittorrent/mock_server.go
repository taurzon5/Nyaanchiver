// Mock qBittorrent: the part of qBittorrent's Web API the app's backend calls
// (src/internal/torrents/qbit_client.go), for the sandbox. It answers like qBittorrent 5.3 (Web API
// 2.16) by default, or like 5.0 (2.11) with MOCK_WEBAPI=2.11.3, since the backend reads both
// formats and a fake that only spoke one hid real bugs (decisions/142). It fakes the swarm: a
// magnet gets a made-up file list a second after the add, downloads in MOCK_DOWNLOAD_SECONDS, and
// each file is written where qBittorrent would put it, as a sparse file, so organize, the library
// and the anime page all have something real to work on.
//
// The backend's unit tests use their own fake (torrents/qbittorrent_fake_test.go), which records
// every call and lets a test drive each step; this one runs on its own clock (decisions/167).
//
// Environment:
//
//	PORT                   listen port (default 8080)
//	QBIT_USERNAME          WebUI user (default admin)
//	QBIT_PASSWORD          WebUI password (default adminadmin)
//	QBIT_API_KEY           also accepted as "Authorization: Bearer <key>" when set
//	MOCK_DOWNLOAD_SECONDS  how long a torrent takes to download (default 30)
//	MOCK_FILE_MB           size of each made-up file, in MiB (default 350)
//	MOCK_WEBAPI            the Web API version it reports (default 2.16.2): from 2.11.8 a call
//	                       with nothing to say answers 204, from 2.14 a refused login is 401 and
//	                       torrents/add answers JSON, and setShareLimits needs shareLimitAction
//	                       and shareLimitsMode as qBittorrent 5.3 does
package main

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "SID"
	tick          = 500 * time.Millisecond
	metadataDelay = time.Second
	moveDuration  = time.Second
	// qBittorrent's "no limit" for share limits and its "unknown" ETA.
	noLimit     = -1
	etaInfinity = 8640000
)

// torrentJSON is a row of torrents/info and sync/maindata, with the fields the backend reads.
type torrentJSON struct {
	Hash                     string  `json:"hash"`
	Name                     string  `json:"name"`
	State                    string  `json:"state"`
	Progress                 float64 `json:"progress"`
	Size                     int64   `json:"size"`
	TotalSize                int64   `json:"total_size"`
	Completed                int64   `json:"completed"`
	Uploaded                 int64   `json:"uploaded"`
	DlSpeed                  int     `json:"dlspeed"`
	UpSpeed                  int     `json:"upspeed"`
	NumSeeds                 int     `json:"num_seeds"`
	NumLeechs                int     `json:"num_leechs"`
	ETA                      int64   `json:"eta"`
	AddedOn                  int64   `json:"added_on"`
	SavePath                 string  `json:"save_path"`
	DownloadPath             string  `json:"download_path"`
	Category                 string  `json:"category"`
	Priority                 int     `json:"priority"`
	SeedingTime              int64   `json:"seeding_time"`
	HasMetadata              bool    `json:"has_metadata"`
	Error                    string  `json:"error"`
	RatioLimit               float64 `json:"ratio_limit"`
	SeedingTimeLimit         int64   `json:"seeding_time_limit"`
	InactiveSeedingTimeLimit int64   `json:"inactive_seeding_time_limit"`
	UpLimit                  int64   `json:"up_limit"`
}

type fileJSON struct {
	Index    int     `json:"index"`
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	Progress float64 `json:"progress"`
	Priority int     `json:"priority"`
}

type torrent struct {
	torrentJSON
	files      []*file
	stopAtMeta bool
	added      time.Time
	checkUntil time.Time
	// wasStopped is the state a recheck returns to: a stopped torrent stays stopped after it.
	wasStopped bool
	moveUntil  time.Time
}

type file struct {
	name     string
	size     int64
	done     int64
	priority int
	written  bool
}

type server struct {
	mu sync.Mutex
	// webAPI is the version reported; noContent, modern and strictLimits are what it implies.
	webAPI, version string
	noContent       bool
	modern          bool
	strictLimits    bool

	user, pass string
	apiKey     string
	download   time.Duration
	fileSize   int64
	sessions   map[string]bool
	categories map[string]map[string]string
	prefs      map[string]any
	torrents   map[string]*torrent
	// order is the download queue: incomplete torrents, front first (torrents/topPrio).
	order []string
	rid   int64
}

func main() {
	port := envOr("PORT", "8080")
	seconds, err := strconv.ParseFloat(envOr("MOCK_DOWNLOAD_SECONDS", "30"), 64)
	if err != nil || seconds <= 0 {
		log.Fatalf("MOCK_DOWNLOAD_SECONDS must be a positive number")
	}
	mb, err := strconv.ParseInt(envOr("MOCK_FILE_MB", "350"), 10, 64)
	if err != nil || mb <= 0 {
		log.Fatalf("MOCK_FILE_MB must be a positive integer")
	}
	webAPI := envOr("MOCK_WEBAPI", "2.16.2")
	s := &server{
		webAPI:       webAPI,
		version:      map[bool]string{true: "v5.3.0", false: "v5.0.0"}[atLeast(webAPI, "2.14")],
		noContent:    atLeast(webAPI, "2.11.8"),
		modern:       atLeast(webAPI, "2.14"),
		strictLimits: atLeast(webAPI, "2.16"),
		user:         envOr("QBIT_USERNAME", "admin"),
		pass:         envOr("QBIT_PASSWORD", "adminadmin"),
		apiKey:       os.Getenv("QBIT_API_KEY"),
		download:     time.Duration(seconds * float64(time.Second)),
		fileSize:     mb << 20,
		sessions:     map[string]bool{},
		categories:   map[string]map[string]string{},
		torrents:     map[string]*torrent{},
		// qBittorrent's defaults for the preferences the app reads and may manage (decisions/144).
		prefs: map[string]any{
			"queueing_enabled":     true,
			"max_active_downloads": 3,
			"max_active_uploads":   3,
			"max_active_torrents":  5,
			"incomplete_files_ext": false,
			"disk_io_type":         0,
			"save_path":            "/downloads",
			"temp_path_enabled":    false,
		},
	}
	go s.run()
	log.Printf("Mock qBittorrent %s (Web API %s) on port %s: downloads take %s, files are %d MiB", s.version, s.webAPI, port, s.download, mb)
	log.Fatal(http.ListenAndServe(":"+port, http.HandlerFunc(s.handle)))
}

// atLeast compares dotted versions ("2.11.3" >= "2.11").
func atLeast(version, minimum string) bool {
	v, m := strings.Split(version, "."), strings.Split(minimum, ".")
	for i := 0; i < len(m); i++ {
		a, b := 0, 0
		if i < len(v) {
			a, _ = strconv.Atoi(v[i])
		}
		b, _ = strconv.Atoi(m[i])
		if a != b {
			return a > b
		}
	}
	return true
}

// ok answers a call that changed something and has nothing to say: 204 from Web API 2.11.8, else
// 200 with an empty body.
func (s *server) ok(w http.ResponseWriter) {
	if s.noContent {
		w.WriteHeader(http.StatusNoContent)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func (s *server) authorized(r *http.Request) bool {
	if s.apiKey != "" && r.Header.Get("Authorization") == "Bearer "+s.apiKey {
		return true
	}
	c, err := r.Cookie(sessionCookie)
	return err == nil && s.sessions[c.Value]
}

func (s *server) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = r.ParseMultipartForm(1 << 20)
	path := strings.TrimPrefix(r.URL.Path, "/api/v2/")
	if path == "auth/login" {
		if r.Form.Get("username") != s.user || r.Form.Get("password") != s.pass {
			log.Printf("login refused for %q", r.Form.Get("username"))
			if s.modern {
				w.WriteHeader(http.StatusUnauthorized)
			}
			fmt.Fprint(w, "Fails.")
			return
		}
		sid := randomHex(16)
		s.sessions[sid] = true
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: sid, Path: "/", HttpOnly: true})
		if s.noContent {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		fmt.Fprint(w, "Ok.")
		return
	}
	if !s.authorized(r) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "Forbidden")
		return
	}
	hash := strings.ToLower(r.Form.Get("hash"))
	hashes := splitHashes(r.Form.Get("hashes"))
	switch path {
	case "auth/logout":
		if c, err := r.Cookie(sessionCookie); err == nil {
			delete(s.sessions, c.Value)
		}
		s.ok(w)
	case "app/version":
		fmt.Fprint(w, s.version)
	case "app/webapiVersion":
		fmt.Fprint(w, s.webAPI)
	case "app/preferences":
		writeJSON(w, s.prefs)
	case "app/setPreferences":
		var sent map[string]any
		if err := json.Unmarshal([]byte(r.Form.Get("json")), &sent); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for k, v := range sent {
			s.prefs[k] = v
		}
		log.Printf("setPreferences %s", r.Form.Get("json"))
		s.ok(w)
	case "app/getDirectoryContent":
		dir := r.Form.Get("dirPath")
		entries, err := os.ReadDir(dir)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		out := []string{}
		for _, e := range entries {
			// Like qBittorrent: its listing hides dotfiles.
			if !strings.HasPrefix(e.Name(), ".") {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
		writeJSON(w, out)
	case "torrents/createCategory":
		name := r.Form.Get("category")
		if _, ok := s.categories[name]; ok {
			w.WriteHeader(http.StatusConflict)
			return
		}
		s.categories[name] = map[string]string{"name": name, "savePath": r.Form.Get("savePath")}
		log.Printf("createCategory %s", name)
		s.ok(w)
	case "torrents/categories":
		writeJSON(w, s.categories)
	case "torrents/setCategory":
		for _, h := range hashes {
			if t := s.torrents[h]; t != nil {
				t.Category = r.Form.Get("category")
			}
		}
		s.ok(w)
	case "torrents/add":
		s.add(w, r)
	case "torrents/info":
		out := []torrentJSON{}
		for _, t := range s.sorted() {
			if len(hashes) > 0 && !slices.Contains(hashes, t.Hash) {
				continue
			}
			if c := r.Form.Get("category"); c != "" && t.Category != c {
				continue
			}
			out = append(out, t.torrentJSON)
		}
		writeJSON(w, out)
	case "sync/maindata":
		// Always a full update: the backend handles one like any other answer.
		s.rid++
		table := map[string]torrentJSON{}
		for h, t := range s.torrents {
			table[h] = t.torrentJSON
		}
		writeJSON(w, map[string]any{"rid": s.rid, "full_update": true, "torrents": table})
	case "torrents/files":
		t := s.torrents[hash]
		if t == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		out := []fileJSON{}
		for i, f := range t.files {
			p := 1.0
			if f.size > 0 {
				p = float64(f.done) / float64(f.size)
			}
			out = append(out, fileJSON{Index: i, Name: f.name, Size: f.size, Progress: p, Priority: f.priority})
		}
		writeJSON(w, out)
	case "torrents/renameFile":
		s.rename(w, r, hash)
	case "torrents/filePrio":
		s.filePriority(w, r, hash)
	case "torrents/start":
		for _, h := range hashes {
			t := s.torrents[h]
			switch {
			case t == nil:
			case strings.HasPrefix(t.State, "checking"):
				// Like qBittorrent 5.3.0: a start sent while a stopped torrent checks is lost, and the
				// torrent is stopped again once the check ends (measured, decisions/289).
			case t.Progress >= 1:
				t.State = "stalledUP"
			default:
				t.State = "downloading"
			}
		}
		log.Printf("start %s", strings.Join(hashes, ","))
		s.ok(w)
	case "torrents/stop":
		for _, h := range hashes {
			if t := s.torrents[h]; t != nil {
				t.State = "stoppedDL"
				if t.Progress >= 1 {
					t.State = "stoppedUP"
				}
				t.DlSpeed, t.UpSpeed, t.ETA = 0, 0, etaInfinity
			}
		}
		log.Printf("stop %s", strings.Join(hashes, ","))
		s.ok(w)
	case "torrents/recheck":
		for _, h := range hashes {
			if t := s.torrents[h]; t != nil && t.HasMetadata {
				t.wasStopped = isStopped(t.State)
				t.State = "checkingUP"
				t.checkUntil = time.Now().Add(tick)
			}
		}
		log.Printf("recheck %s", strings.Join(hashes, ","))
		s.ok(w)
	case "torrents/reannounce":
		s.ok(w)
	case "torrents/topPrio":
		if q, _ := s.prefs["queueing_enabled"].(bool); !q {
			w.WriteHeader(http.StatusConflict)
			return
		}
		front := []string{}
		for _, h := range hashes {
			if slices.Contains(s.order, h) {
				front = append(front, h)
			}
		}
		rest := slices.DeleteFunc(slices.Clone(s.order), func(h string) bool { return slices.Contains(front, h) })
		s.order = append(front, rest...)
		log.Printf("topPrio %s", strings.Join(hashes, ","))
		s.ok(w)
	case "torrents/setDownloadPath":
		t := s.torrents[strings.ToLower(r.Form.Get("id"))]
		if t == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		from := t.location()
		t.DownloadPath = r.Form.Get("path")
		t.moveFiles(from, t.location())
		log.Printf("setDownloadPath %s %s", t.Hash, t.DownloadPath)
		s.ok(w)
	case "torrents/setShareLimits":
		required := []string{"ratioLimit", "seedingTimeLimit", "inactiveSeedingTimeLimit"}
		if s.strictLimits {
			// qBittorrent 5.3.0 (Web API 2.16.2) refuses the call without these two.
			required = append(required, "shareLimitAction", "shareLimitsMode")
		}
		for _, key := range required {
			if _, ok := r.Form[key]; !ok {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprintf(w, "Missing required parameters: %s", key)
				return
			}
		}
		for _, h := range hashes {
			if t := s.torrents[h]; t != nil {
				t.RatioLimit = parseFloat(r.Form.Get("ratioLimit"), noLimit)
				t.SeedingTimeLimit = parseInt(r.Form.Get("seedingTimeLimit"), noLimit)
				t.InactiveSeedingTimeLimit = parseInt(r.Form.Get("inactiveSeedingTimeLimit"), noLimit)
			}
		}
		s.ok(w)
	case "torrents/setUploadLimit":
		for _, h := range hashes {
			if t := s.torrents[h]; t != nil {
				t.UpLimit = parseInt(r.Form.Get("limit"), 0)
			}
		}
		s.ok(w)
	case "torrents/delete":
		withFiles := r.Form.Get("deleteFiles") == "true"
		for _, h := range hashes {
			t := s.torrents[h]
			if t == nil {
				continue
			}
			if withFiles {
				t.removeFiles()
			}
			delete(s.torrents, h)
			s.order = slices.DeleteFunc(s.order, func(o string) bool { return o == h })
		}
		log.Printf("delete %s deleteFiles=%v", strings.Join(hashes, ","), withFiles)
		s.ok(w)
	default:
		log.Printf("not implemented: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *server) add(w http.ResponseWriter, r *http.Request) {
	magnet := r.Form.Get("urls")
	// A .torrent file instead of a magnet: its file list is known at once (decisions/215).
	var meta *metafile
	if r.MultipartForm != nil && len(r.MultipartForm.File["torrents"]) > 0 {
		m, err := readMetafile(r.MultipartForm.File["torrents"][0])
		if err != nil {
			log.Printf("add refused: %v", err)
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"success_count":0,"pending_count":0,"failure_count":1,"added_torrent_ids":[]}`)
			return
		}
		meta = &m
		magnet = "magnet:?xt=urn:btih:" + m.hash + "&dn=" + url.QueryEscape(m.name)
	}
	h, name, err := parseMagnet(magnet)
	if err != nil {
		log.Printf("add refused (%v): %s", err, magnet)
		if s.modern {
			// Web API 2.14+: 409 when every torrent of the call failed.
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"success_count":0,"pending_count":0,"failure_count":1,"added_torrent_ids":[]}`)
			return
		}
		fmt.Fprint(w, "Fails.")
		return
	}
	if _, ok := s.torrents[h]; ok {
		s.added(w, h)
		return
	}
	t := &torrent{
		torrentJSON: torrentJSON{
			Hash: h, Name: name, State: "metaDL", Category: r.Form.Get("category"),
			SavePath: r.Form.Get("savepath"), AddedOn: time.Now().Unix(), ETA: etaInfinity,
			RatioLimit:               parseFloat(r.Form.Get("ratioLimit"), -2),
			SeedingTimeLimit:         parseInt(r.Form.Get("seedingTimeLimit"), -2),
			InactiveSeedingTimeLimit: parseInt(r.Form.Get("inactiveSeedingTimeLimit"), -2),
			UpLimit:                  parseInt(r.Form.Get("upLimit"), 0),
		},
		stopAtMeta: r.Form.Get("stopCondition") == "MetadataReceived",
		added:      time.Now(),
	}
	if r.Form.Get("useDownloadPath") == "true" {
		t.DownloadPath = r.Form.Get("downloadPath")
	}
	if meta != nil {
		t.HasMetadata = true
		for _, f := range meta.files {
			t.files = append(t.files, &file{name: f.name, size: f.size, priority: 1})
			t.TotalSize += f.size
		}
		if t.stopAtMeta {
			t.State = "stoppedDL"
		}
	}
	s.torrents[h] = t
	s.order = append(s.order, h)
	log.Printf("add %s %q savepath=%s downloadPath=%s stopAtMeta=%v", h, name, t.SavePath, t.DownloadPath, t.stopAtMeta)
	s.added(w, h)
}

// added answers a successful torrents/add: "Ok." before Web API 2.14, then a JSON object, 202 while
// a magnet's metadata is pending as here.
// metafile is what the mock reads from an uploaded .torrent file: the info hash, the name and the
// files (padding included: the mock never hides them).
type metafile struct {
	hash, name string
	files      []struct {
		name string
		size int64
	}
}

// readMetafile parses an uploaded .torrent file with a bencode reader of its own: the mock is a
// module of its own and can't import the app's.
func readMetafile(fh *multipart.FileHeader) (metafile, error) {
	f, err := fh.Open()
	if err != nil {
		return metafile{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return metafile{}, err
	}
	d := &bdec{data: data}
	top, ok := d.value().(map[string]any)
	if !ok || d.err != nil {
		return metafile{}, fmt.Errorf("not a torrent file")
	}
	info, ok := top["info"].(map[string]any)
	if !ok {
		return metafile{}, fmt.Errorf("no info dictionary")
	}
	sum := sha1.Sum(data[d.infoStart:d.infoEnd])
	m := metafile{hash: hex.EncodeToString(sum[:])}
	m.name, _ = info["name"].(string)
	if n, ok := info["length"].(int64); ok {
		m.files = append(m.files, struct {
			name string
			size int64
		}{m.name, n})
		return m, nil
	}
	list, _ := info["files"].([]any)
	for _, item := range list {
		e, _ := item.(map[string]any)
		n, _ := e["length"].(int64)
		parts := []string{m.name}
		pl, _ := e["path"].([]any)
		for _, p := range pl {
			ps, _ := p.(string)
			parts = append(parts, ps)
		}
		m.files = append(m.files, struct {
			name string
			size int64
		}{strings.Join(parts, "/"), n})
	}
	return m, nil
}

// bdec is a bencode reader that remembers where the top-level "info" value starts and ends.
type bdec struct {
	data               []byte
	pos                int
	depth              int
	infoStart, infoEnd int
	err                error
}

func (d *bdec) value() any {
	if d.err != nil || d.pos >= len(d.data) {
		d.err = fmt.Errorf("truncated")
		return nil
	}
	switch c := d.data[d.pos]; {
	case c == 'i':
		end := strings.IndexByte(string(d.data[d.pos:]), 'e')
		if end < 0 {
			d.err = fmt.Errorf("bad integer")
			return nil
		}
		n, _ := strconv.ParseInt(string(d.data[d.pos+1:d.pos+end]), 10, 64)
		d.pos += end + 1
		return n
	case c == 'l':
		d.pos++
		var out []any
		for d.err == nil && d.pos < len(d.data) && d.data[d.pos] != 'e' {
			out = append(out, d.value())
		}
		d.pos++
		return out
	case c == 'd':
		d.pos++
		d.depth++
		out := map[string]any{}
		for d.err == nil && d.pos < len(d.data) && d.data[d.pos] != 'e' {
			k, _ := d.value().(string)
			start := d.pos
			out[k] = d.value()
			if d.depth == 1 && k == "info" {
				d.infoStart, d.infoEnd = start, d.pos
			}
		}
		d.depth--
		d.pos++
		return out
	default:
		colon := strings.IndexByte(string(d.data[d.pos:]), ':')
		if colon < 0 {
			d.err = fmt.Errorf("bad string")
			return nil
		}
		n, _ := strconv.Atoi(string(d.data[d.pos : d.pos+colon]))
		start := d.pos + colon + 1
		if n < 0 || start+n > len(d.data) {
			d.err = fmt.Errorf("truncated string")
			return nil
		}
		d.pos = start + n
		return string(d.data[start:d.pos])
	}
}

func (s *server) added(w http.ResponseWriter, hash string) {
	if !s.modern {
		fmt.Fprint(w, "Ok.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	fmt.Fprintf(w, `{"success_count":0,"pending_count":1,"failure_count":0,"added_torrent_ids":[%q]}`, hash)
}

func (s *server) rename(w http.ResponseWriter, r *http.Request, hash string) {
	t := s.torrents[hash]
	if t == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	oldPath, newPath := r.Form.Get("oldPath"), r.Form.Get("newPath")
	for _, f := range t.files {
		if f.name != oldPath {
			continue
		}
		// Like qBittorrent: the file on disk moves with its name.
		from := filepath.Join(t.location(), filepath.FromSlash(oldPath))
		to := filepath.Join(t.location(), filepath.FromSlash(newPath))
		if _, err := os.Stat(from); err == nil {
			_ = os.MkdirAll(filepath.Dir(to), 0o755)
			if err := os.Rename(from, to); err != nil {
				log.Printf("rename %s on disk: %v", from, err)
			}
		}
		f.name = newPath
		log.Printf("rename %s %s -> %s", hash, oldPath, newPath)
		s.ok(w)
		return
	}
	w.WriteHeader(http.StatusConflict)
	fmt.Fprint(w, "No such file")
}

func (s *server) filePriority(w http.ResponseWriter, r *http.Request, hash string) {
	t := s.torrents[hash]
	if t == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	priority, err := strconv.Atoi(r.Form.Get("priority"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, id := range strings.Split(r.Form.Get("id"), "|") {
		i, err := strconv.Atoi(id)
		if err != nil || i < 0 || i >= len(t.files) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		t.files[i].priority = priority
	}
	t.recount()
	// A file wanted again on a finished torrent reopens it, as in qBittorrent.
	if t.Progress < 1 && (t.State == "stalledUP" || t.State == "uploading") {
		t.State = "downloading"
	}
	s.enqueue(t)
	log.Printf("filePrio %s ids=%s priority=%d", hash, r.Form.Get("id"), priority)
	s.ok(w)
}

// enqueue puts an unfinished torrent back in the download queue, at the back: one reopened by a
// recheck or a file wanted again.
func (s *server) enqueue(t *torrent) {
	if t.HasMetadata && t.Progress < 1 && !slices.Contains(s.order, t.Hash) {
		s.order = append(s.order, t.Hash)
	}
}

// run is the swarm: every tick it delivers metadata, runs the queue, downloads and seeds.
func (s *server) run() {
	last := time.Now()
	for now := range time.Tick(tick) {
		s.mu.Lock()
		s.step(now, now.Sub(last))
		s.mu.Unlock()
		last = now
	}
}

func (s *server) step(now time.Time, dt time.Duration) {
	queueing, _ := s.prefs["queueing_enabled"].(bool)
	maxActive := prefInt(s.prefs["max_active_downloads"])
	active := 0
	for _, h := range s.order {
		t := s.torrents[h]
		if t == nil {
			continue
		}
		if !t.HasMetadata && t.State == "metaDL" && now.Sub(t.added) >= metadataDelay {
			t.deliverMetadata(s.fileSize)
			if t.stopAtMeta {
				t.State = "stoppedDL"
			}
		}
	}
	for _, t := range s.torrents {
		switch {
		case strings.HasPrefix(t.State, "checking"):
			if now.After(t.checkUntil) {
				t.recheck()
				t.State = map[bool]string{true: "stalledUP", false: "downloading"}[t.Progress >= 1]
				if t.wasStopped {
					t.State = map[bool]string{true: "stoppedUP", false: "stoppedDL"}[t.Progress >= 1]
				}
				s.enqueue(t)
			}
		case t.State == "moving":
			if now.After(t.moveUntil) {
				t.moveFiles(t.DownloadPath, t.SavePath)
				t.State = "stalledUP"
			}
		case t.Progress >= 1 && (t.State == "stalledUP" || t.State == "uploading"):
			t.seed(dt)
			if t.missingFile() {
				t.State = "missingFiles"
				t.UpSpeed = 0
			}
		}
	}
	s.order = slices.DeleteFunc(s.order, func(h string) bool {
		t := s.torrents[h]
		return t == nil || (t.HasMetadata && t.Progress >= 1)
	})
	for i, h := range s.order {
		t := s.torrents[h]
		t.Priority = i + 1
		if !t.HasMetadata || isStopped(t.State) || strings.HasPrefix(t.State, "checking") || t.State == "error" {
			continue
		}
		if queueing && maxActive >= 0 && active >= maxActive {
			t.State, t.DlSpeed, t.ETA = "queuedDL", 0, etaInfinity
			continue
		}
		active++
		t.State = "downloading"
		t.downloadFor(dt, s.download)
		if t.Progress >= 1 {
			t.Priority = 0
			t.State = "stalledUP"
			if t.DownloadPath != "" {
				t.State = "moving"
				t.moveUntil = now.Add(moveDuration)
			}
			log.Printf("finished %s %q", t.Hash, t.Name)
		}
	}
}

func isStopped(state string) bool {
	switch state {
	case "stoppedDL", "stoppedUP", "pausedDL", "pausedUP", "missingFiles":
		return true
	}
	return false
}

// deliverMetadata gives the torrent a file list made up from its name: a range in the name
// ("01-12", "01 ~ 12") is a pack with one file per episode inside a folder, anything else is a
// single episode.
func (t *torrent) deliverMetadata(size int64) {
	t.HasMetadata = true
	first, last, prefix, suffix, ok := episodeRange(t.Name)
	if !ok {
		name := t.Name
		if !hasVideoExt(name) {
			name += ".mkv"
		}
		t.files = []*file{{name: name, size: size, priority: 1}}
	} else {
		for ep := first; ep <= last; ep++ {
			name := fmt.Sprintf("%s/%s - %02d%s.mkv", t.Name, prefix, ep, suffix)
			t.files = append(t.files, &file{name: name, size: size, priority: 1})
		}
	}
	t.TotalSize = int64(len(t.files)) * size
	t.recount()
	t.State = "downloading"
}

// recount derives size, completed and progress from the wanted files, as qBittorrent does: a
// file at priority 0 counts for nothing.
func (t *torrent) recount() {
	t.Size, t.Completed = 0, 0
	for _, f := range t.files {
		if f.priority > 0 {
			t.Size += f.size
			t.Completed += f.done
		}
	}
	t.Progress = 1
	if t.Size > 0 {
		t.Progress = float64(t.Completed) / float64(t.Size)
	}
}

func (t *torrent) downloadFor(dt, total time.Duration) {
	rate := float64(t.TotalSize) / total.Seconds()
	budget := int64(rate * dt.Seconds())
	for _, f := range t.files {
		if f.priority == 0 || f.done >= f.size || budget <= 0 {
			continue
		}
		n := min(budget, f.size-f.done)
		f.done += n
		budget -= n
		if f.done >= f.size {
			t.write(f)
		}
	}
	t.recount()
	t.DlSpeed = int(rate)
	t.NumSeeds, t.NumLeechs = 12, 3
	if rate > 0 {
		t.ETA = int64(float64(t.Size-t.Completed) / rate)
	}
	if t.Progress >= 1 {
		t.DlSpeed, t.ETA = 0, 0
	}
}

func (t *torrent) seed(dt time.Duration) {
	speed := int64(256 << 10)
	if t.UpLimit > 0 && t.UpLimit < speed {
		speed = t.UpLimit
	}
	t.UpSpeed = int(speed)
	t.Uploaded += int64(float64(speed) * dt.Seconds())
	t.SeedingTime += int64(dt.Seconds() + 0.5)
	t.NumSeeds, t.NumLeechs = 12, 1
}

// location is where the files are: the download path while incomplete, else the save path.
func (t *torrent) location() string {
	if t.DownloadPath != "" && t.Progress < 1 {
		return t.DownloadPath
	}
	return t.SavePath
}

// write puts a finished file on disk as a sparse file of its size.
func (t *torrent) write(f *file) {
	path := filepath.Join(t.location(), filepath.FromSlash(f.name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Printf("write %s: %v", path, err)
		return
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		err = errors.Join(out.Truncate(f.size), out.Close())
	}
	if err != nil {
		log.Printf("write %s: %v", path, err)
		return
	}
	f.written = true
}

func (t *torrent) missingFile() bool {
	for _, f := range t.files {
		if f.priority == 0 || !f.written {
			continue
		}
		if _, err := os.Stat(filepath.Join(t.location(), filepath.FromSlash(f.name))); err != nil {
			return true
		}
	}
	return false
}

// recheck reads which wanted files are on disk at their full size.
func (t *torrent) recheck() {
	for _, f := range t.files {
		info, err := os.Stat(filepath.Join(t.location(), filepath.FromSlash(f.name)))
		if err == nil && info.Size() == f.size {
			f.done, f.written = f.size, true
		} else {
			f.done, f.written = 0, false
		}
	}
	t.recount()
}

func (t *torrent) moveFiles(from, to string) {
	if from == "" || from == to {
		return
	}
	for _, f := range t.files {
		src := filepath.Join(from, filepath.FromSlash(f.name))
		dst := filepath.Join(to, filepath.FromSlash(f.name))
		if _, err := os.Stat(src); err == nil {
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			if err := os.Rename(src, dst); err != nil {
				log.Printf("move %s: %v", src, err)
			}
		}
	}
}

func (t *torrent) removeFiles() {
	dirs := map[string]bool{}
	for _, f := range t.files {
		path := filepath.Join(t.location(), filepath.FromSlash(f.name))
		_ = os.Remove(path)
		for d := filepath.Dir(path); d != t.location() && strings.HasPrefix(d, t.location()); d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	// Deepest first; a folder that still holds something stays.
	paths := make([]string, 0, len(dirs))
	for d := range dirs {
		paths = append(paths, d)
	}
	slices.SortFunc(paths, func(a, b string) int { return len(b) - len(a) })
	for _, d := range paths {
		_ = os.Remove(d)
	}
}

func (s *server) sorted() []*torrent {
	out := make([]*torrent, 0, len(s.torrents))
	for _, t := range s.torrents {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *torrent) int { return strings.Compare(a.Hash, b.Hash) })
	return out
}

var rangeRe = regexp.MustCompile(`(\d{1,3})\s*(?:-|~)\s*(\d{1,3})`)

// episodeRange finds an episode range in a release name, with what comes before and after it.
func episodeRange(name string) (first, last int, prefix, suffix string, ok bool) {
	m := rangeRe.FindStringSubmatchIndex(name)
	if m == nil {
		return 0, 0, "", "", false
	}
	first, _ = strconv.Atoi(name[m[2]:m[3]])
	last, _ = strconv.Atoi(name[m[4]:m[5]])
	if first < 0 || last < first || last-first > 500 {
		return 0, 0, "", "", false
	}
	prefix = strings.TrimRight(name[:m[0]], " -([")
	suffix = strings.TrimLeft(name[m[1]:], ")]")
	return first, last, prefix, suffix, true
}

func hasVideoExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mkv", ".mp4", ".avi", ".webm":
		return true
	}
	return false
}

// parseMagnet reads a magnet's v1 info hash (hex or base32) and its display name.
func parseMagnet(magnet string) (hash, name string, err error) {
	u, err := url.Parse(magnet)
	if err != nil || u.Scheme != "magnet" {
		return "", "", errors.New("not a magnet link")
	}
	q := u.Query()
	for _, xt := range q["xt"] {
		v, ok := strings.CutPrefix(xt, "urn:btih:")
		if !ok {
			continue
		}
		switch len(v) {
		case 40:
			if _, err := hex.DecodeString(v); err == nil {
				hash = strings.ToLower(v)
			}
		case 32:
			if b, err := base32.StdEncoding.DecodeString(strings.ToUpper(v)); err == nil {
				hash = hex.EncodeToString(b)
			}
		}
	}
	if hash == "" {
		return "", "", errors.New("no v1 info hash")
	}
	name = q.Get("dn")
	if name == "" {
		name = hash
	}
	return hash, name, nil
}

func splitHashes(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(strings.ToLower(v), "|")
}

func parseFloat(v string, missing float64) float64 {
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return missing
	}
	return n
}

func parseInt(v string, missing int64) int64 {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return missing
	}
	return n
}

func prefInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return -1
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
