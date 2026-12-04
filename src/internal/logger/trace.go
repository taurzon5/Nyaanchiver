package logger

import (
	"crypto/rand"
	"encoding/hex"
	"sync/atomic"

	"github.com/rs/zerolog"
)

// Trace ids tie a bug's lines together across the log (decisions/222): check_id on every line
// logged while a check runs, search_id on a search's lines, request_id on an API request's line.
// Go has no goroutine-local storage, so check_id is a process-wide "a check is running": the daily
// sweep, the search queue and API requests run beside a check, and their lines carry the check's id
// too. Their own ids (search_id, request_id) are what tell them apart.

var currentCheck atomic.Pointer[string]

// NewID is a short random id for a trace field: 8 hex characters.
func NewID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// BeginCheck marks a check as running until end is called, and returns its id.
func BeginCheck() (id string, end func()) {
	id = NewID()
	currentCheck.Store(&id)
	return id, func() { currentCheck.CompareAndSwap(&id, nil) }
}

// CurrentCheck is the running check's id, "" between checks.
func CurrentCheck() string {
	if id := currentCheck.Load(); id != nil {
		return *id
	}
	return ""
}

// traceHook adds check_id to every line logged while a check runs.
type traceHook struct{}

func (traceHook) Run(e *zerolog.Event, _ zerolog.Level, _ string) {
	if id := currentCheck.Load(); id != nil {
		e.Str("check_id", *id)
	}
}
