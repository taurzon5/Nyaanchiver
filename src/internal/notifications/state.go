package notifications

import (
	"encoding/json"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
	"sync"
	"time"
)

// StateFileName names the notification_state table of the data dir's database (the data-dir file
// of that name until decisions/218, which the table imports once). It remembers what the alert
// events already said, so a state that holds on every pass ("checks are failing") is announced
// once — and a restart neither repeats the push nor forgets to send the recovery. Disposable:
// emptying it costs at most one round of repeated notifications.
const StateFileName = "notification_state"

// AlertState is the content of notification_state, its one row. Each alert event owns its fields;
// the daemon reads and changes them through UpdateState.
type AlertState struct {
	// Seeded is set by the first finished pass that sees the store. That pass records the current
	// state of the alerts that would otherwise announce months of history at once (an anime at the
	// episode limit since forever) WITHOUT firing them.
	Seeded       bool              `json:"seeded"`
	CheckFailing CheckFailingState `json:"check_failing"`
	// LibraryGone is set while checks stop on a library on record that is missing, once
	// library_missing went out for it (decisions/276).
	LibraryGone bool `json:"library_gone,omitempty"`
	// UpdateAnnounced is the last version update_available announced: once per version.
	UpdateAnnounced string `json:"update_announced,omitempty"`
	// DiskLowFired holds disk_low's two levels, each edge-triggered on its own.
	DiskLowFired DiskLowState `json:"disk_low_fired"`
	// LimitReached is the animes (media ids) at max_episodes_per_anime at the last evaluation.
	LimitReached []int `json:"limit_reached,omitempty"`
	// Stuck is episode_stuck's clock per episode, keyed by StuckKey.
	Stuck map[string]StuckClock `json:"stuck,omitempty"`
	// FailedTorrents is the (episode, torrent) pairs download_failed already reported, as
	// "<anime id>:<episode>:<infohash>"; pruned when the episode is organized.
	FailedTorrents []string `json:"failed_torrents,omitempty"`
	// SeasonComplete is the animes season_complete already announced — once per anime, ever.
	SeasonComplete []int `json:"season_complete,omitempty"`
	// BacklogFired is, per anime (media id as a string, JSON keys), the progress unwatched_backlog
	// last fired at: a different progress re-arms it.
	BacklogFired map[string]int `json:"backlog_fired,omitempty"`
	// LeftoverLastDigest is when the last leftover_files digest went out.
	LeftoverLastDigest time.Time `json:"leftover_last_digest,omitzero"`
}

// StuckClock is one episode's run without success: since its first problem, the latest problem
// and when it was last seen, and the codes already announced (each at most once).
type StuckClock struct {
	AnimeName  string    `json:"anime_name"`
	Since      time.Time `json:"since"`
	LastAt     time.Time `json:"last_at"`
	Code       string    `json:"code"`
	FiredCodes []string  `json:"fired_codes,omitempty"`
}

// StuckKey is "<anime id>:<episode>".
func StuckKey(animeID, episode int) string {
	return fmt.Sprintf("%d:%d", animeID, episode)
}

type DiskLowState struct {
	Warning bool `json:"warning"`
	Blocked bool `json:"blocked"`
}

// CheckFailingState tracks a run of aborted passes: since when, how many in a row, and whether
// check_failing already went out for this run (which is what makes the next finished pass send
// the recovery).
type CheckFailingState struct {
	Since  time.Time `json:"since,omitzero"`
	Code   string    `json:"code,omitempty"`
	Streak int       `json:"streak,omitempty"`
	Fired  bool      `json:"fired,omitempty"`
}

var (
	stateMu    sync.Mutex
	stateTable *state.Table // nil = memory only (tests, or before OpenState)
	alerts     AlertState
)

// OpenState points the store at the notification_state table of path's folder and loads it; path
// is the old file it imports once. Nothing saved is a fresh start; an unreadable state is a fresh
// start with a warning — never fatal.
func OpenState(path string) {
	stateMu.Lock()
	defer stateMu.Unlock()
	stateTable = state.ForFile(path, state.Doc, state.ParseDoc[AlertState]())
	loaded, err := state.LoadDoc[AlertState](stateTable)
	alerts = loaded
	if err != nil {
		alerts = AlertState{}
		logger.Logger.Warn().Err(err).Str("path", path).Msg("Failed to read the notification state; starting empty (some alerts may repeat once)")
	}
}

// ResetState empties the store and detaches it from the database. For tests.
func ResetState() {
	stateMu.Lock()
	defer stateMu.Unlock()
	stateTable = nil
	alerts = AlertState{}
}

// UpdateState runs fn on the state under the store's mutex and saves it when fn reports a
// change. Notify never touches the store, so calling it from fn is safe; the daemon still sends
// after UpdateState returns, to keep the lock short.
func UpdateState(fn func(s *AlertState) (changed bool)) {
	stateMu.Lock()
	defer stateMu.Unlock()
	if !fn(&alerts) || stateTable == nil {
		return
	}
	if err := state.SaveDocValue(stateTable, alerts); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the notification state")
	}
}

// UpdateStateIfChanged is UpdateState for an fn that touches many fields: the state is saved only
// when its JSON actually changed, so a pass where nothing moved costs no write.
func UpdateStateIfChanged(fn func(s *AlertState)) {
	UpdateState(func(s *AlertState) bool {
		before, _ := json.Marshal(s)
		fn(s)
		after, _ := json.Marshal(s)
		return string(before) != string(after)
	})
}
