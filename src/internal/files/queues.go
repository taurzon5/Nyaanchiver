package files

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode"

	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// QueuesFileName is the file the queues table imports once (decisions/218). Not in config.json: PUT /config writes
// the whole config the Settings page loaded, so a queue made in another tab would be lost
// (decisions/164).
const QueuesFileName = "queues.json"

// DefaultQueueID is the queue every anime is in until it is moved: the app starts with it and it
// can't be deleted. Its ranking is config.json's priorities (the Priorities page's Default).
const DefaultQueueID = "default"

// DefaultQueueName is the default queue's name until the user renames it.
const DefaultQueueName = "Default"

// DownloadQueue is a queue the user made (decisions/164): its place in the list is its order, and
// it ranks releases with its own priorities.
type DownloadQueue struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Priorities is the queue's ranking; nil on the default queue, which uses config.priorities.
	// The ignore list in it is not used: the ignore list is shared by every queue.
	Priorities *nyaa.Priorities `json:"priorities,omitempty"`
	// NyaaSections is the queue's own Nyaa categories; nil follows config.json's nyaa_sections. Always nil on the default queue, which is the global setting, as
	// its ranking is config.json's priorities (decisions/180).
	NyaaSections *nyaa.Sections `json:"nyaa_sections,omitempty"`
	// RightAway is the queue's own right-away download for airing anime (decisions/193); nil
	// follows config.json's right_away_airing. Always nil on the default queue.
	RightAway *bool `json:"right_away,omitempty"`
	// Limits are the queue's own size ceilings and seeders floor; nil, or a nil field, follows
	// config.json's. Always nil on the default queue (decisions/197).
	Limits *QueueLimits `json:"limits,omitempty"`
	// OPED is the queue's own creditless opening/ending download (decisions/211); nil follows
	// config.json's download_op_ed. Always nil on the default queue.
	OPED *bool `json:"op_ed,omitempty"`
	// Animes are the media ids in the queue. Always empty on the default queue: it holds every anime
	// no other queue lists, the ones from AniList and MyAnimeList lists included.
	Animes []int `json:"animes,omitempty"`
}

// QueueLimits is a queue's own hard limits over config.json's: the episode and pack size ceilings
// (GiB, 0 = off) and the seeders floor (0 = off). A nil field follows the global value.
type QueueLimits struct {
	MaxEpisodeTorrentSizeGB *float64 `json:"max_episode_torrent_size_gb,omitempty"`
	MaxBatchTorrentSizeGB   *float64 `json:"max_batch_torrent_size_gb,omitempty"`
	MinSeeders              *int     `json:"min_seeders,omitempty"`
}

// IsZero reports limits that follow every global value.
func (l *QueueLimits) IsZero() bool {
	return l == nil || (l.MaxEpisodeTorrentSizeGB == nil && l.MaxBatchTorrentSizeGB == nil && l.MinSeeders == nil)
}

// Validate refuses a negative limit.
func (l QueueLimits) Validate() error {
	if (l.MaxEpisodeTorrentSizeGB != nil && *l.MaxEpisodeTorrentSizeGB < 0) || (l.MaxBatchTorrentSizeGB != nil && *l.MaxBatchTorrentSizeGB < 0) {
		return fmt.Errorf("torrent size limits must be non-negative")
	}
	if l.MinSeeders != nil && *l.MinSeeders < 0 {
		return fmt.Errorf("min seeders must be non-negative")
	}
	return nil
}

// Limited is cfg with the queue's own limits in place of the global ones: a copy when the queue has
// some, cfg itself when it has none (decisions/197). A nil cfg stays nil.
func (q DownloadQueue) Limited(cfg *Config) *Config {
	if cfg == nil || q.Limits.IsZero() {
		return cfg
	}
	c := *cfg
	if v := q.Limits.MaxEpisodeTorrentSizeGB; v != nil {
		c.MaxEpisodeTorrentSizeGB = *v
	}
	if v := q.Limits.MaxBatchTorrentSizeGB; v != nil {
		c.MaxBatchTorrentSizeGB = *v
	}
	if v := q.Limits.MinSeeders; v != nil {
		c.MinSeeders = *v
	}
	return &c
}

// IsDefault reports the default queue.
func (q DownloadQueue) IsDefault() bool { return q.ID == DefaultQueueID }

// QueueOf is the position and queue of mediaID in list: the queue that lists it, else the default.
func QueueOf(list []DownloadQueue, mediaID int) (int, DownloadQueue) {
	def := -1
	for i, q := range list {
		if q.IsDefault() {
			def = i
			continue
		}
		for _, id := range q.Animes {
			if id == mediaID {
				return i, q
			}
		}
	}
	if def < 0 {
		return 0, DownloadQueue{ID: DefaultQueueID, Name: DefaultQueueName}
	}
	return def, list[def]
}

// MoveAnime puts mediaID in queue id (the default queue: in none), and takes it out of any other.
func MoveAnime(list []DownloadQueue, mediaID int, id string) []DownloadQueue {
	out := make([]DownloadQueue, len(list))
	for i, q := range list {
		var kept []int
		for _, a := range q.Animes {
			if a != mediaID {
				kept = append(kept, a)
			}
		}
		if q.ID == id && !q.IsDefault() {
			kept = append(kept, mediaID)
		}
		q.Animes = kept
		out[i] = q
	}
	return out
}

// FindQueue is the queue with id, or false.
func FindQueue(list []DownloadQueue, id string) (DownloadQueue, bool) {
	for _, q := range list {
		if q.ID == id {
			return q, true
		}
	}
	return DownloadQueue{}, false
}

// QueueStore is the queues table, one row per queue by id, in the queues' order (queues.json until
// decisions/218). Every change goes through it under one lock.
type QueueStore struct {
	table *state.Table
	mu    sync.Mutex
}

func queueKey(_ int, q DownloadQueue) string { return q.ID }

// NewQueueStore opens the store in the database of path's folder; path is the queues.json it
// imports once.
func NewQueueStore(path string) *QueueStore {
	return &QueueStore{table: state.ForFile(path, state.List, state.ParseList(queueKey))}
}

// All is the queues in their order, the default queue always among them (first when the file
// doesn't place it).
func (s *QueueStore) All() ([]DownloadQueue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *QueueStore) loadLocked() ([]DownloadQueue, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read queues: %w", err)
	}
	var list []DownloadQueue
	if len(rows) > 0 {
		if list, err = state.Decode[DownloadQueue](rows); err != nil {
			return nil, fmt.Errorf("parse queues: %w", err)
		}
		// A queue's ranking saved before the audio-language criterion gets it in memory; the next
		// Update writes "languages" for every queue, and from then on it is never touched again
		// (decisions/233).
		for i, r := range rows {
			var stored struct {
				Priorities json.RawMessage `json:"priorities"`
			}
			if json.Unmarshal(r.Body, &stored) == nil {
				nyaa.UpgradeLanguage(list[i].Priorities, stored.Priorities)
			}
		}
	}
	return withDefaultQueue(list), nil
}

func withDefaultQueue(list []DownloadQueue) []DownloadQueue {
	for i := range list {
		if list[i].IsDefault() {
			list[i].Priorities = nil
			list[i].NyaaSections = nil
			list[i].RightAway = nil
			list[i].Limits = nil
			list[i].OPED = nil
			list[i].Animes = nil
			return list
		}
	}
	return append([]DownloadQueue{{ID: DefaultQueueID, Name: DefaultQueueName}}, list...)
}

// Update runs change over the saved queues and saves what it returns, unless it returns an error.
func (s *QueueStore) Update(change func([]DownloadQueue) ([]DownloadQueue, error)) ([]DownloadQueue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	next, err := change(list)
	if err != nil {
		return nil, err
	}
	next = withDefaultQueue(next)
	rows, err := state.Encode(next, queueKey)
	if err != nil {
		return nil, err
	}
	if err := s.table.Save(rows); err != nil {
		return nil, fmt.Errorf("write queues: %w", err)
	}
	return next, nil
}

// QueueID makes a stable id from a name: lowercase letters, digits and dashes, made unique
// against taken. Renaming keeps the id, so the anime in the queue keep pointing at it.
func QueueID(name string, taken func(string) bool) string {
	return slugID(name, "queue", DefaultQueueID, taken)
}

// slugID is name as lowercase letters, digits and dashes (fallback when nothing is left, or when it
// is reserved), made unique against taken with a -2, -3… suffix.
func slugID(name, fallback, reserved string, taken func(string) bool) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" || base == reserved {
		base = fallback
	}
	id := base
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
