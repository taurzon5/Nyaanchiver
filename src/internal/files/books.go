package files

import (
	"fmt"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// BookTitlesFileName names the book_titles table (a table of state.db; no JSON file ever held it):
// the book titles the app follows that need a record of their own (decisions/229). A title on a
// reading list has one only when it was added by hand too or has its own settings; the lists say
// the rest each check.
const BookTitlesFileName = "book_titles.json"

// Ids of the titles followed without AniList, above any id of its own (they are under a million): a
// Kitsu title's is KitsuBookIDBase plus its Kitsu id, one known only by its name NamedBookIDBase plus a
// number made from the name (decisions/296).
const (
	KitsuBookIDBase = 1_000_000_000
	NamedBookIDBase = 2_000_000_000
)

// IsOwnBookID says a title is followed without AniList: AniList is never asked about it, and its
// record is all there is of it.
func IsOwnBookID(id int) bool { return id >= KitsuBookIDBase }

// BookTitle is one book title's record: an AniList MANGA media id, or an id of the app's own
// (IsOwnBookID), kept apart from the anime tables (decisions/229).
type BookTitle struct {
	MediaID int `json:"media_id"`
	// Name is the title's name when it was added, for when AniList can't be read.
	Name string `json:"name"`
	// Kind is anilist.BookKindManga or anilist.BookKindLightNovel, from its AniList format.
	Kind string `json:"kind"`
	// ByHand is set for a title added from the books search: followed whatever the lists say,
	// until removed by hand.
	ByHand  bool      `json:"by_hand,omitempty"`
	AddedAt time.Time `json:"added_at"`
	// AutoDownload is the title's own switch; nil follows the default (on: the spec, section 3).
	AutoDownload *bool `json:"auto_download,omitempty"`
	// Root is the books download folder the title goes to, by name; nil takes the fill order.
	Root *string `json:"root,omitempty"`
	// Names are the title's other names when it was followed, which its releases may go by: Kitsu's, or
	// AniList's for a title of its own added by hand, known by them while AniList can't be read. Volumes
	// is its volume count once finished, OneShot that it is a single book, Cover its cover's address: only
	// for a title followed without AniList (IsOwnBookID), as Kitsu gave them.
	Names   []string `json:"names,omitempty"`
	Volumes int      `json:"volumes,omitempty"`
	OneShot bool     `json:"one_shot,omitempty"`
	Cover   string   `json:"cover,omitempty"`
}

// AutoDownloads says whether the title's volumes are downloaded on their own.
func (t BookTitle) AutoDownloads() bool { return t.AutoDownload == nil || *t.AutoDownload }

// HasSettings says whether the record holds anything but the title: a title only on a list keeps
// its record while it does.
func (t BookTitle) HasSettings() bool { return t.ByHand || t.AutoDownload != nil || t.Root != nil }

// BookStore is the book_titles table: one BookTitle per media id. A change writes that row only.
type BookStore struct {
	table *state.Table
	mu    sync.Mutex
}

// NewBookStore opens the store in the database of path's folder.
func NewBookStore(path string) *BookStore {
	return &BookStore{table: state.ForFile(path, state.Map, state.ParseMap[int, BookTitle](state.IntKey))}
}

// All returns every title, by media id.
func (s *BookStore) All() (map[int]BookTitle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Update runs change over the saved titles and saves the rows it changed. change returning an error
// saves nothing.
func (s *BookStore) Update(change func(map[int]BookTitle) error) (map[int]BookTitle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	if err := change(all); err != nil {
		return all, err
	}
	rows, err := state.EncodeMap(all, state.IntKey)
	if err != nil {
		return all, err
	}
	if err := s.table.Save(rows); err != nil {
		return all, fmt.Errorf("write book titles: %w", err)
	}
	return all, nil
}

func (s *BookStore) loadLocked() (map[int]BookTitle, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read book titles: %w", err)
	}
	all, err := state.DecodeMap[int, BookTitle](rows, state.ParseIntKey)
	if err != nil {
		return nil, fmt.Errorf("parse book titles: %w", err)
	}
	return all, nil
}

// BookDownloadsFileName names the book_downloads table (a table of state.db): one record per book
// torrent the app added. It is the OP/ED pattern (decisions/211): written before the add, and read
// by organize, the orphan sweep, the failure path and the removal, since a book torrent has no
// episode record (decisions/231).
const BookDownloadsFileName = "book_downloads.json"

// The values of book_left_list.
const (
	BookLeftKeep   = "keep"
	BookLeftDelete = "delete"
	BookLeftFollow = "follow"
)

// BookMaxPackGB is the ceiling for a kind, in GiB: book_max_pack_gb's, else the spec's default
// (manga 60, light novel 2).
func (c *Config) BookPackCeilingGB(kind string) float64 {
	if v := c.BookMaxPackGB[kind]; v > 0 {
		return v
	}
	if kind == nyaa.BookFileLightNovel {
		return 2
	}
	return 60
}

// The ways a book torrent was taken.
const (
	BookOriginHand = "hand"
	BookOriginAuto = "auto"
	// BookOriginScan is a release the daily scan took (book_daily_scan). One that matched no
	// AniList title has MediaID 0 and its name's title as Name.
	BookOriginScan = "scan"
	// BookOriginPastScan is a release the past scan took (decisions/292).
	BookOriginPastScan = "past-scan"
)

// BookDownload is one book torrent the app added.
type BookDownload struct {
	// Hash is the torrent's info hash, lower case: the row's key.
	Hash    string `json:"hash"`
	MediaID int    `json:"media_id"`
	// Name is the title's name when added.
	Name string `json:"name"`
	// Kind is the files' kind (nyaa.BookFileManga, nyaa.BookFileLightNovel): the Komga folder.
	Kind    string `json:"kind"`
	Release string `json:"release"`
	NyaaID  int    `json:"nyaa_id,omitempty"`
	// Files are the torrent paths taken; every other file is skipped (decisions/165).
	Files []string `json:"files"`
	// Volumes and Chapters are what the taken files hold, read from their names.
	Volumes  []nyaa.NumberRange `json:"volumes,omitempty"`
	Chapters []nyaa.NumberRange `json:"chapters,omitempty"`
	Format   string             `json:"format,omitempty"`
	// SizeBytes is the taken files' size.
	SizeBytes int64     `json:"size_bytes"`
	Origin    string    `json:"origin"`
	AddedAt   time.Time `json:"added_at"`
	// Released is set when disable_seeding took the finished torrent out of qBittorrent: its files
	// stay in the books folder, its placement with them.
	Released bool `json:"released,omitempty"`
}

// BookDownloadStore is the book_downloads table: one BookDownload per info hash.
type BookDownloadStore struct {
	table *state.Table
	mu    sync.Mutex
}

// NewBookDownloadStore opens the store in the database of path's folder.
func NewBookDownloadStore(path string) *BookDownloadStore {
	return &BookDownloadStore{table: state.ForFile(path, state.Map, state.ParseMap[string, BookDownload](state.StringKey))}
}

// All returns every book torrent, by lower-case info hash.
func (s *BookDownloadStore) All() (map[string]BookDownload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Update runs change over the records and saves the rows it changed; an error saves nothing.
func (s *BookDownloadStore) Update(change func(map[string]BookDownload) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return err
	}
	if err := change(all); err != nil {
		return err
	}
	rows, err := state.EncodeMap(all, state.StringKey)
	if err != nil {
		return err
	}
	if err := s.table.Save(rows); err != nil {
		return fmt.Errorf("write book downloads: %w", err)
	}
	return nil
}

func (s *BookDownloadStore) loadLocked() (map[string]BookDownload, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read book downloads: %w", err)
	}
	all, err := state.DecodeMap[string, BookDownload](rows, state.ParseStringKey)
	if err != nil {
		return nil, fmt.Errorf("parse book downloads: %w", err)
	}
	return all, nil
}

// BookScanFileName names the book_scan table (a table of state.db; no JSON file ever held it): the
// last daily scan, one row, written once per sweep it judges (decisions/225).
const BookScanFileName = "book_scan.json"

// The verdicts of a release the daily scan judged.
const (
	BookScanTaken   = "taken"
	BookScanSkipped = "skipped"
	BookScanFailed  = "failed"
)

// BookScan is the last daily scan: which sweep it judged and what it made of each release.
type BookScan struct {
	// SweepReadAt is the newest sweep it judged: a sweep read at or before it is never judged again,
	// so a release is taken once even across restarts.
	SweepReadAt time.Time         `json:"sweep_read_at"`
	At          time.Time         `json:"at"`
	Releases    []BookScanRelease `json:"releases"`
}

// BookScanRelease is one Literature upload the daily scan judged.
type BookScanRelease struct {
	NyaaID    int    `json:"nyaa_id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	// Verdict is BookScanTaken, BookScanSkipped or BookScanFailed; Reason says why it was skipped or
	// failed.
	Verdict string `json:"verdict"`
	Reason  string `json:"reason,omitempty"`
	// Kind is what its files are, once read.
	Kind string `json:"kind,omitempty"`
	// MediaID is the title it matched, a followed one or AniList's, 0 for none; Title is that title's name, or the name's
	// own title when it matched none.
	MediaID int    `json:"media_id,omitempty"`
	Title   string `json:"title,omitempty"`
	// FollowedID is the followed title it belongs to, 0 for none: set when the scan is read, never
	// saved, so it says what is followed now.
	FollowedID int `json:"followed_id,omitempty"`
}

// BookScanStore is the book_scan table: the last BookScan in one row.
type BookScanStore struct {
	table *state.Table
	mu    sync.Mutex
}

// NewBookScanStore opens the store in the database of path's folder.
func NewBookScanStore(path string) *BookScanStore {
	return &BookScanStore{table: state.ForFile(path, state.Doc, state.ParseDoc[BookScan]())}
}

// Load is the last scan; the zero BookScan before the first one.
func (s *BookScanStore) Load() (BookScan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	scan, err := state.LoadDoc[BookScan](s.table)
	if err != nil {
		return BookScan{}, fmt.Errorf("read the book scan: %w", err)
	}
	return scan, nil
}

// Save replaces the last scan.
func (s *BookScanStore) Save(scan BookScan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := state.SaveDocValue(s.table, scan); err != nil {
		return fmt.Errorf("write the book scan: %w", err)
	}
	return nil
}
