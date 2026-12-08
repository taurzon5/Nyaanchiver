// Package backup keeps copies of what makes an install: config.json (the settings), auth.json (the
// login) and state.db (every record, placement and queue), one zip per backup (decisions/261). A
// backup is made on a schedule when something changed, before a new version first runs, before a
// restore, and by hand. Restoring the settings works while the daemon runs;
// restoring the login or the records needs it stopped (the CLI's `backup restore`).
package backup

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The parts of a backup, by their file name in the data folder and in the zip.
const (
	PartConfig = "config.json"
	PartAuth   = "auth.json"
	PartState  = "state.db"
)

// Parts is every part, in the order a restore writes them.
var Parts = []string{PartConfig, PartAuth, PartState}

// Why a backup was made.
const (
	ReasonScheduled     = "scheduled"
	ReasonManual        = "manual"
	ReasonUpgrade       = "upgrade"
	ReasonBeforeRestore = "before-restore"
)

// DefaultFolderName is the backups' folder inside the data folder when backup_folder is empty.
const DefaultFolderName = "backups"

// locationFile, in the data folder, names a custom backup folder: with config.json unreadable, the
// recovery page still finds the backups there.
const locationFile = "backup-location"

const manifestName = "manifest.json"

// manifestFormat is the layout of a backup zip.
const manifestFormat = 1

var (
	ErrNotFound = errors.New("no such backup")
	ErrBadName  = errors.New("not a backup's name")
	// ErrNoState is what a Snapshotter answers when there is no database yet: the backup goes
	// without it.
	ErrNoState = errors.New("no state database yet")
)

// Settings are the backup_* fields of config.json.
type Settings struct {
	Enabled       bool
	IntervalHours int
	Keep          int
	Folder        string
}

// Manifest is a backup's manifest.json.
type Manifest struct {
	Format    int       `json:"format"`
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	Reason    string    `json:"reason"`
	Files     []string  `json:"files"`
	// Fingerprint is what the data folder looked like when it was made: a scheduled backup is
	// skipped while nothing changed since.
	Fingerprint string `json:"fingerprint"`
}

// Info is one backup on disk.
type Info struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Size   int64  `json:"size"`
	Manifest
}

// Path is the backup's file.
func (i Info) Path() string { return filepath.Join(i.Folder, i.Name) }

// Has says whether the backup holds part.
func (i Info) Has(part string) bool {
	for _, f := range i.Files {
		if f == part {
			return true
		}
	}
	return false
}

// Snapshotter copies state.db to dest consistently (state.DB.SnapshotTo); nil leaves the records
// out of the backup.
type Snapshotter func(dest string) error

// Manager makes, lists, prunes and restores the backups of one data folder.
type Manager struct {
	dataDir  string
	version  string
	snapshot Snapshotter
	// stateHash sums state.db's records without its caches (state.DB.ContentHash); nil falls back
	// to the file's size and modification time.
	stateHash func() (string, error)
	now       func() time.Time

	// mu keeps two backups (the schedule and a click) from writing at once.
	mu sync.Mutex
}

// New returns the backup manager of dataDir. version is the app's, written in each manifest.
func New(dataDir, version string, snapshot Snapshotter) *Manager {
	return &Manager{dataDir: dataDir, version: version, snapshot: snapshot, now: time.Now}
}

// SetStateHasher gives the fingerprint the records' own sum: the AniList cache, rewritten once a
// day, then no longer counts as a change (decisions/225).
func (m *Manager) SetStateHasher(h func() (string, error)) { m.stateHash = h }

// Folder is where backups go: backup_folder, or <data>/backups.
func (m *Manager) Folder(s Settings) string {
	if f := strings.TrimSpace(s.Folder); f != "" {
		return f
	}
	return filepath.Join(m.dataDir, DefaultFolderName)
}

// KnownFolders are every folder backups may be in: the default one and the custom one last used,
// which backup-location remembers.
func (m *Manager) KnownFolders() []string {
	folders := []string{filepath.Join(m.dataDir, DefaultFolderName)}
	if data, err := os.ReadFile(filepath.Join(m.dataDir, locationFile)); err == nil {
		if f := strings.TrimSpace(string(data)); f != "" && f != folders[0] {
			folders = append(folders, f)
		}
	}
	return folders
}

// rememberFolder writes backup-location when the folder in use isn't the default one, only when it
// changes (decisions/225).
func (m *Manager) rememberFolder(folder string) {
	path := filepath.Join(m.dataDir, locationFile)
	if folder == filepath.Join(m.dataDir, DefaultFolderName) {
		if _, err := os.Stat(path); err == nil {
			_ = os.Remove(path)
		}
		return
	}
	if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) == folder {
		return
	}
	_ = os.WriteFile(path, []byte(folder+"\n"), 0o600)
}

// Fingerprint sums what a backup would hold: the two small files' bytes and the records' sum,
// caches left out. Due asks it only once the interval has passed, so reading the database is at
// most once per interval.
func (m *Manager) Fingerprint() string {
	h := sha256.New()
	for _, name := range []string{PartConfig, PartAuth} {
		data, _ := os.ReadFile(filepath.Join(m.dataDir, name))
		fmt.Fprintf(h, "%s:%d:", name, len(data))
		h.Write(data)
	}
	if m.stateHash != nil {
		if sum, err := m.stateHash(); err == nil {
			fmt.Fprintf(h, "state:%s:", sum)
			return hex.EncodeToString(h.Sum(nil))
		}
	}
	for _, name := range []string{PartState, PartState + "-wal"} {
		if info, err := os.Stat(filepath.Join(m.dataDir, name)); err == nil {
			fmt.Fprintf(h, "%s:%d:%d:", name, info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

var nameRe = regexp.MustCompile(`^nyaanchiver-\d{8}-\d{6}(-\d+)?-[a-z-]+\.zip$`)

// ValidName says whether name is a backup's file name (and nothing that walks out of its folder).
func ValidName(name string) bool { return nameRe.MatchString(name) }

// Create makes a backup now, in the folder settings name, then prunes the oldest beyond Keep.
func (m *Manager) Create(s Settings, reason string) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.createLocked(s, reason)
}

func (m *Manager) createLocked(s Settings, reason string) (Info, error) {
	folder := m.Folder(s)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return Info{}, fmt.Errorf("can't create the backup folder %s: %w", folder, err)
	}
	m.rememberFolder(folder)

	now := m.now().UTC().Truncate(time.Second)
	base := "nyaanchiver-" + now.Format("20060102-150405")
	name := base + "-" + reason + ".zip"
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(folder, name)); errors.Is(err, os.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s-%d-%s.zip", base, i, reason)
	}

	manifest := Manifest{Format: manifestFormat, Version: m.version, CreatedAt: now, Reason: reason, Fingerprint: m.Fingerprint()}
	tmp, err := os.CreateTemp(folder, ".backup-*.tmp")
	if err != nil {
		return Info{}, fmt.Errorf("can't write in the backup folder %s: %w", folder, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_ = tmp.Chmod(0o600)

	zw := zip.NewWriter(tmp)
	add := func(part string, path string) error {
		f, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer f.Close()
		w, err := zw.CreateHeader(&zip.FileHeader{Name: part, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		if _, err := io.Copy(w, f); err != nil {
			return err
		}
		manifest.Files = append(manifest.Files, part)
		return nil
	}
	fail := func(err error) (Info, error) {
		_ = zw.Close()
		_ = tmp.Close()
		return Info{}, fmt.Errorf("backup failed: %w", err)
	}
	for _, part := range []string{PartConfig, PartAuth} {
		if err := add(part, filepath.Join(m.dataDir, part)); err != nil {
			return fail(err)
		}
	}
	if m.snapshot != nil {
		snap := filepath.Join(folder, ".state-snapshot-"+now.Format("20060102150405")+".db")
		_ = os.Remove(snap)
		switch err := m.snapshot(snap); {
		case errors.Is(err, ErrNoState):
		case err != nil:
			_ = os.Remove(snap)
			return fail(err)
		default:
			err := add(PartState, snap)
			_ = os.Remove(snap)
			if err != nil {
				return fail(err)
			}
		}
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: manifestName, Method: zip.Deflate, Modified: now})
	if err != nil {
		return fail(err)
	}
	if err := json.NewEncoder(w).Encode(manifest); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		_ = tmp.Close()
		return Info{}, fmt.Errorf("backup failed: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return Info{}, fmt.Errorf("backup failed: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return Info{}, fmt.Errorf("backup failed: %w", err)
	}
	final := filepath.Join(folder, name)
	if err := os.Rename(tmpName, final); err != nil {
		return Info{}, fmt.Errorf("backup failed: %w", err)
	}
	info := Info{Name: name, Folder: folder, Manifest: manifest}
	if st, err := os.Stat(final); err == nil {
		info.Size = st.Size()
	}
	if s.Keep > 0 {
		m.prune(folder, s.Keep)
	}
	return info, nil
}

// prune deletes the oldest backups of folder beyond keep.
func (m *Manager) prune(folder string, keep int) {
	list, err := listFolder(folder)
	if err != nil || len(list) <= keep {
		return
	}
	for _, old := range list[keep:] {
		_ = os.Remove(old.Path())
	}
}

// List is every backup in the known folders and the one settings name, newest first.
func (m *Manager) List(s Settings) ([]Info, error) {
	folders := m.KnownFolders()
	if f := m.Folder(s); !contains(folders, f) {
		folders = append(folders, f)
	}
	var all []Info
	for _, f := range folders {
		list, err := listFolder(f)
		if err != nil {
			continue
		}
		all = append(all, list...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].CreatedAt.After(all[j].CreatedAt) })
	return all, nil
}

// Find is the backup called name in the known folders or the one settings name.
func (m *Manager) Find(s Settings, name string) (Info, error) {
	if !ValidName(name) {
		return Info{}, ErrBadName
	}
	list, err := m.List(s)
	if err != nil {
		return Info{}, err
	}
	for _, b := range list {
		if b.Name == name {
			return b, nil
		}
	}
	return Info{}, ErrNotFound
}

func listFolder(folder string) ([]Info, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	var list []Info
	for _, e := range entries {
		if e.IsDir() || !ValidName(e.Name()) {
			continue
		}
		info, err := ReadInfo(filepath.Join(folder, e.Name()))
		if err != nil {
			continue
		}
		list = append(list, info)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	return list, nil
}

// ReadInfo reads a backup's manifest, from a zip anywhere (a file brought from another machine).
func ReadInfo(path string) (Info, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return Info{}, fmt.Errorf("%s is not a backup: %w", path, err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != manifestName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return Info{}, err
		}
		var man Manifest
		err = json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&man)
		rc.Close()
		if err != nil {
			return Info{}, fmt.Errorf("%s has an unreadable manifest: %w", path, err)
		}
		info := Info{Name: filepath.Base(path), Folder: filepath.Dir(path), Manifest: man}
		if st, err := os.Stat(path); err == nil {
			info.Size = st.Size()
		}
		return info, nil
	}
	return Info{}, fmt.Errorf("%s is not a backup: no %s in it", path, manifestName)
}

// ReadPart is one part's bytes from a backup zip.
func ReadPart(path, part string) ([]byte, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != part {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}
	return nil, fmt.Errorf("the backup holds no %s", part)
}

// Due says whether a scheduled backup should be made now: backups on, the newest backup older
// than the interval (or none), and the data folder changed since it.
func (m *Manager) Due(s Settings) bool {
	if !s.Enabled {
		return false
	}
	list, _ := m.List(s)
	if len(list) == 0 {
		return true
	}
	interval := time.Duration(max(s.IntervalHours, 1)) * time.Hour
	newest := list[0]
	if m.now().Sub(newest.CreatedAt) < interval {
		return false
	}
	return newest.Fingerprint != m.Fingerprint()
}

// RunScheduled makes the scheduled backup when it is due.
func (m *Manager) RunScheduled(s Settings) (*Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.Due(s) {
		return nil, nil
	}
	info, err := m.createLocked(s, ReasonScheduled)
	if err != nil {
		return nil, err
	}
	return &info, nil
}

// BeforeUpgrade makes a backup when this version hasn't made or seen one yet: the first start of a
// new version runs its migrations right after. Also with scheduled backups off: one per version,
// and the migrations are what a backup is most often needed for. "dev" builds never do.
func (m *Manager) BeforeUpgrade(s Settings) (*Info, error) {
	if m.version == "" || m.version == "dev" {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list, _ := m.List(s)
	for _, b := range list {
		if b.Version == m.version {
			return nil, nil
		}
	}
	info, err := m.createLocked(s, ReasonUpgrade)
	if err != nil {
		return nil, err
	}
	return &info, nil
}

// WriteFileAtomic writes data to path through a temp file in the same folder, readable by the
// owner only, flushed before the rename.
func WriteFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// SetAside renames the data folder's file to <name>.<label>-<time>, so a restore or a fresh start
// never deletes what was there. It returns the new name, "" when there was no file.
func (m *Manager) SetAside(name, label string) (string, error) {
	path := filepath.Join(m.dataDir, name)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	aside := fmt.Sprintf("%s.%s-%s", path, label, m.now().UTC().Format("20060102-150405"))
	if err := os.Rename(path, aside); err != nil {
		return "", err
	}
	return aside, nil
}

// RestoreConfig puts the backup's config.json in place, keeping a copy of the current one as
// config.json.<label>-<time>. The new file replaces the old in one rename, so config.json is never
// missing: a reader in between would write back the settings it last read (decisions/262),
// undoing a restore that came first. Safe while the daemon runs: every reader of the settings reads
// the file anew.
func (m *Manager) RestoreConfig(b Info, label string) error {
	data, err := ReadPart(b.Path(), PartConfig)
	if err != nil {
		return err
	}
	var probe map[string]any
	if err := json.Unmarshal(data, &probe); err != nil {
		return fmt.Errorf("the backup's config.json can't be read either: %w", err)
	}
	if _, err := m.CopyAside(PartConfig, label); err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(m.dataDir, PartConfig), data)
}

// CopyAside copies the data folder's file to <name>.<label>-<time>, leaving it in place. It returns
// the copy's name, "" when there was no file.
func (m *Manager) CopyAside(name, label string) (string, error) {
	data, err := os.ReadFile(filepath.Join(m.dataDir, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	aside := fmt.Sprintf("%s.%s-%s", filepath.Join(m.dataDir, name), label, m.now().UTC().Format("20060102-150405"))
	return aside, WriteFileAtomic(aside, data)
}

// RestoreOffline puts the backup's parts in place with the daemon stopped: each current file is set
// aside first, and the database's WAL and shared-memory files go with it.
func (m *Manager) RestoreOffline(b Info, parts []string) ([]string, error) {
	var done []string
	for _, part := range Parts {
		if !contains(parts, part) {
			continue
		}
		if !b.Has(part) {
			return done, fmt.Errorf("the backup holds no %s", part)
		}
		data, err := ReadPart(b.Path(), part)
		if err != nil {
			return done, err
		}
		if _, err := m.SetAside(part, "replaced"); err != nil {
			return done, err
		}
		if part == PartState {
			// The WAL holds the set-aside database's last writes: it goes aside with it, or the
			// restored database would read pages that aren't its own.
			for _, extra := range []string{"-wal", "-shm"} {
				if _, err := m.SetAside(part+extra, "replaced"); err != nil {
					return done, err
				}
			}
		}
		if err := WriteFileAtomic(filepath.Join(m.dataDir, part), data); err != nil {
			return done, err
		}
		done = append(done, part)
	}
	return done, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
