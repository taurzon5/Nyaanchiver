package updates

// The built-in updater's daemon side (decisions/280). The daemon never replaces its own binary: it
// writes the release tag it wants into <data folder>/update-request, and the updater the zip's
// Makefile installed (nyaanchiver-update.path, nyaanchiver-update.service, the nyaanchiver-update
// runner) installs that release with its own install.sh. Here: whether this install has that
// updater, the request, and what the runner reported.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// RequestFileName is the request in the data folder: one line, the tag.
	RequestFileName = "update-request"
	// UserResultFileName is the runner's result in the data folder, for a user install.
	UserResultFileName = "update-result"
	// SystemResultPath is the system runner's result, in a folder root owns (decisions/281).
	SystemResultPath = "/var/lib/nyaanchiver-update/update-result"
	// PathUnitName is the unit the zip's Makefile installs: its PathExists= must be this daemon's
	// request for "Update now" to be offered.
	PathUnitName = "nyaanchiver-update.path"
	// staleRunning is how long a result may say "running" before it reads as failed: the runner's
	// unit has TimeoutStartSec=30min, after which nothing will ever finish it.
	staleRunning = 35 * time.Minute
)

// The modes an install can be updated in.
const (
	ModeSystem = "system"
	ModeUser   = "user"
)

// The states of GET /update.
const (
	StateIdle      = "idle"
	StateRequested = "requested"
	StateRunning   = "running"
	StateDone      = "done"
	StateFailed    = "failed"
)

// Why "Update now" is not offered: the code of Support.WhyNot.
const (
	WhyDevBuild  = "dev_build"
	WhyDocker    = "docker"
	WhyWindows   = "windows"
	WhyOtherOS   = "unsupported_os"
	WhyNoUpdater = "no_updater"
)

// installCommandURL is master's install.sh: the command that adds the updater to an install made
// without it.
const installCommandURL = "https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh"

var tagRE = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`)

// ValidTag reports whether tag is a release tag the updater takes: vX.Y.Z or vX.Y.Z-rc.N, at most
// 40 characters. The runner checks the same, as root (decisions/281).
func ValidTag(tag string) bool {
	return len(tag) <= 40 && tagRE.MatchString(tag)
}

// TagOf is a version as a tag: "0.2.2" and "v0.2.2" are both "v0.2.2".
func TagOf(version string) string {
	version = strings.TrimSpace(version)
	if version == "" || strings.HasPrefix(version, "v") {
		return version
	}
	return "v" + version
}

// Support says whether this install can update itself, in which mode, and if not why, with what to
// do instead.
type Support struct {
	Mode       string // ModeSystem, ModeUser, or "" when it can't
	WhyNot     string // a Why* code, "" when it can
	WhyNotText string // what to do instead
}

// CanUpdate is whether "Update now" is offered.
func (s Support) CanUpdate() bool { return s.Mode != "" }

// Result is what the runner wrote: a few key=value lines, a blank line, the tail of the output
// (infra/linux/nyaanchiver-update.sh, write_result).
type Result struct {
	Tag        string     `json:"tag"`
	Status     string     `json:"status"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	Message    string     `json:"message"`
	Output     string     `json:"output"`
}

// Installer is the daemon's side of the updater for one data folder. The paths are fields so the
// tests can point them at a scratch folder.
type Installer struct {
	DataDir string
	Version string
	// GOOS, DockerMarker and the unit folders are what Support reads.
	GOOS          string
	DockerMarkers []string
	SystemUnitDir string
	UserUnitDir   string
	// ServiceUnits are the app's own units Support looks at to say which install command fits.
	SystemServicePath string
	UserServicePath   string
	SystemResult      string
	// Latest is the newer release the last check found (the package's Latest); a field so the API
	// tests can say what the check found.
	Latest func() (version, url string)

	autoMu      sync.Mutex
	autoPending string
}

// NewInstaller is the Installer of the running daemon.
func NewInstaller(dataDir, version string) *Installer {
	// Where the zip's Makefile puts user units ($(HOME)/.config/systemd/user), whatever
	// XDG_CONFIG_HOME says.
	userUnits := ""
	if home, err := os.UserHomeDir(); err == nil {
		userUnits = filepath.Join(home, ".config", "systemd", "user")
	}
	return &Installer{
		DataDir:           dataDir,
		Version:           version,
		GOOS:              runtime.GOOS,
		DockerMarkers:     []string{"/.dockerenv", "/run/.containerenv"},
		SystemUnitDir:     "/etc/systemd/system",
		UserUnitDir:       userUnits,
		SystemServicePath: "/etc/systemd/system/nyaanchiver.service",
		UserServicePath:   filepath.Join(userUnits, "nyaanchiver.service"),
		SystemResult:      SystemResultPath,
		Latest:            Latest,
	}
}

// RequestPath is where the daemon writes its request.
func (i *Installer) RequestPath() string { return filepath.Join(i.DataDir, RequestFileName) }

// Support finds the updater the zip's Makefile installed: a path unit, system or user, whose
// PathExists= is this daemon's request. That is the test that it will run: a unit watching another
// data folder (another user's, a dev daemon's) would never see this daemon's request.
func (i *Installer) Support() Support {
	switch {
	case i.Version == "" || i.Version == "dev":
		return Support{WhyNot: WhyDevBuild, WhyNotText: "This is a development build (version dev): update it from its source checkout."}
	case i.GOOS == "windows":
		return Support{WhyNot: WhyWindows, WhyNotText: "On Windows, download the new Nyaanchiver_Windows_v….exe from the release page, stop this one, and run the new one in its place."}
	case i.GOOS != "linux":
		return Support{WhyNot: WhyOtherOS, WhyNotText: "Updating from the app works on Linux installs made by install.sh. Download the new release from its page."}
	}
	for _, marker := range i.DockerMarkers {
		if _, err := os.Stat(marker); err == nil {
			return Support{WhyNot: WhyDocker, WhyNotText: "This runs in a container: update its image instead. In the folder of your docker-compose.yml: docker compose pull, then docker compose up -d."}
		}
	}
	if i.watchesRequest(filepath.Join(i.SystemUnitDir, PathUnitName)) {
		return Support{Mode: ModeSystem}
	}
	if i.UserUnitDir != "" && i.watchesRequest(filepath.Join(i.UserUnitDir, PathUnitName)) {
		return Support{Mode: ModeUser}
	}
	return Support{WhyNot: WhyNoUpdater, WhyNotText: i.noUpdaterText()}
}

// noUpdaterText is the install command that adds the updater, for the kind of install this is.
func (i *Installer) noUpdaterText() string {
	system := "curl -fsSL " + installCommandURL + " | sudo bash -s -- --system"
	user := "curl -fsSL " + installCommandURL + " | bash"
	prefix := "This install has no updater (" + PathUnitName + "): install.sh adds it. Run the install command once"
	userUnit := ""
	if i.UserServicePath != "" {
		if data, err := os.ReadFile(i.UserServicePath); err == nil {
			userUnit = string(data)
		}
	}
	switch {
	case fileExists(i.SystemServicePath):
		return prefix + ", as root: " + system
	case strings.Contains(userUnit, "ExecStart=/usr/local/bin/"):
		// make install-global: binaries in /usr/local/bin, a user service, and no updater on purpose
		// (decisions/280). install.sh would install for the user into ~/.local/bin, so the old
		// binaries go first.
		return "This install was made with sudo make install-global, which has no updater. To get one, " +
			"remove it (sudo make uninstall-global, in the release's folder; the data folder stays) and " +
			"install with install.sh: " + user
	case userUnit != "":
		return prefix + ": " + user
	default:
		return prefix + ": " + system + " (a system service), or " + user + " (a user install)."
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// watchesRequest reports whether the path unit at unitPath exists and its PathExists= is this
// daemon's request.
func (i *Installer) watchesRequest(unitPath string) bool {
	data, err := os.ReadFile(unitPath)
	if err != nil {
		return false
	}
	want := filepath.Clean(i.RequestPath())
	for _, line := range strings.Split(string(data), "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "PathExists="); ok {
			if filepath.Clean(strings.Trim(strings.TrimSpace(value), `"`)) == want {
				return true
			}
		}
	}
	return false
}

// resultPath is where this install's runner writes its result.
func (i *Installer) resultPath(mode string) string {
	if mode == ModeSystem {
		return i.SystemResult
	}
	return filepath.Join(i.DataDir, UserResultFileName)
}

// ErrUpdateRunning refuses a request while the runner is installing one.
var ErrUpdateRunning = errors.New("an update is being installed")

// Request writes the request for tag, through a temporary file renamed into place, so the path unit
// never sees half a file. The tag must be valid; whether it is newer is the caller's check, and the
// runner's again.
func (i *Installer) Request(tag string) error {
	if !ValidTag(tag) {
		return fmt.Errorf("%q is not a release tag (vX.Y.Z or vX.Y.Z-rc.N)", tag)
	}
	if i.Status().State == StateRunning {
		return ErrUpdateRunning
	}
	tmp, err := os.CreateTemp(i.DataDir, ".update-request-*")
	if err != nil {
		return fmt.Errorf("failed to write the update request: %w", err)
	}
	_, werr := tmp.WriteString(tag + "\n")
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("failed to write the update request: %w", err)
	}
	if err := os.Rename(tmp.Name(), i.RequestPath()); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("failed to write the update request: %w", err)
	}
	logger.Logger.Info().Str("tag", tag).Msg("Update requested: the updater installs it and restarts the app")
	return nil
}

// InstallStatus is the updater's state for GET /update.
type InstallStatus struct {
	State string
	// Requested is the tag waiting for the runner, while State is requested.
	Requested   string
	RequestedAt *time.Time
	LastResult  *Result
}

// Status reads the request and the last result: requested while the request waits, else the last
// result's running, done or failed, else idle. A result still "running" long after the runner's
// timeout reads as failed: nothing will finish it.
func (i *Installer) Status() InstallStatus {
	var st InstallStatus
	mode := i.Support().Mode
	if mode == "" {
		mode = ModeUser
	}
	if r, err := readResult(i.resultPath(mode)); err == nil {
		st.LastResult = r
	}
	if fi, err := os.Lstat(i.RequestPath()); err == nil {
		st.State = StateRequested
		at := fi.ModTime().UTC()
		st.RequestedAt = &at
		if tag, err := readSmall(i.RequestPath(), 64); err == nil {
			st.Requested = strings.TrimSpace(tag)
		}
		return st
	}
	switch r := st.LastResult; {
	case r == nil:
		st.State = StateIdle
	case r.Status == StateRunning && r.StartedAt != nil && time.Since(*r.StartedAt) > staleRunning:
		r.Status = StateFailed
		r.Message = "the updater stopped without a result (it timed out or was killed): journalctl -u nyaanchiver-update"
		st.State = StateFailed
	case r.Status == StateRunning || r.Status == StateDone || r.Status == StateFailed:
		st.State = r.Status
	default:
		st.State = StateIdle
	}
	return st
}

// readSmall reads at most limit bytes of a regular file, not following a symlink at the end of
// the path.
func readSmall(path string, limit int64) (string, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit))
	return string(data), err
}

// readResult parses the runner's result file.
func readResult(path string) (*Result, error) {
	data, err := readSmall(path, 64<<10)
	if err != nil {
		return nil, err
	}
	head, output, _ := strings.Cut(data, "\n\n")
	r := &Result{Output: output}
	sc := bufio.NewScanner(bytes.NewReader([]byte(head)))
	for sc.Scan() {
		key, value, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		switch key {
		case "tag":
			r.Tag = value
		case "status":
			r.Status = value
		case "message":
			r.Message = value
		case "started_at":
			r.StartedAt = parseTime(value)
		case "finished_at":
			r.FinishedAt = parseTime(value)
		case "exit_code":
			if n, err := strconv.Atoi(value); err == nil {
				r.ExitCode = &n
			}
		}
	}
	if r.Status == "" {
		return nil, fmt.Errorf("%s holds no status", path)
	}
	return r, nil
}

func parseTime(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}

// AutoRequest is auto_update's request for tag, the newest on the channel the check just found:
// once, never while busy() (a verification check running), and not again for a tag whose last
// install failed (the user retries by hand). It waits in the background and returns at once.
func (i *Installer) AutoRequest(tag string, busy func() bool) {
	i.autoMu.Lock()
	if i.autoPending == tag {
		i.autoMu.Unlock()
		return
	}
	i.autoPending = tag
	i.autoMu.Unlock()
	go func() {
		defer func() {
			i.autoMu.Lock()
			i.autoPending = ""
			i.autoMu.Unlock()
		}()
		for busy() {
			time.Sleep(autoWait)
		}
		if !i.Support().CanUpdate() || !Newer(tag, i.Version) {
			return
		}
		st := i.Status()
		if st.State == StateRequested || st.State == StateRunning {
			return
		}
		if r := st.LastResult; r != nil && r.Tag == tag && r.Status == StateFailed {
			logger.Logger.Warn().Str("tag", tag).Msg("Auto-update skips a release whose install failed: update by hand to retry")
			return
		}
		if err := i.Request(tag); err != nil {
			logger.Logger.Warn().Err(err).Str("tag", tag).Msg("Auto-update could not request the update")
		}
	}()
}

// autoWait is how often AutoRequest looks again while a check runs. A var for the tests.
var autoWait = 30 * time.Second
