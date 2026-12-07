package auth

import (
	"sync"
	"time"
)

// The sign-in throttle: a client that gets the password (or the setup code) wrong freeAttempts
// times waits firstWait, then twice as long after each further miss, up to maxWait. A right answer
// clears its count; an hour without a miss forgets it.
const (
	freeAttempts = 5
	firstWait    = 30 * time.Second
	maxWait      = 15 * time.Minute
	forgetAfter  = time.Hour
	maxClients   = 4096
)

type limitEntry struct {
	failures int
	last     time.Time
	until    time.Time
}

// Limiter throttles sign-in attempts per client address. In memory only: a restart forgives
// everyone, which costs an attacker a restart they can't cause.
type Limiter struct {
	now     func() time.Time
	mu      sync.Mutex
	clients map[string]*limitEntry
}

// NewLimiter returns an empty throttle.
func NewLimiter() *Limiter {
	return &Limiter{now: time.Now, clients: map[string]*limitEntry{}}
}

// Wait is how long client must wait before its next attempt, 0 when it may try now.
func (l *Limiter) Wait(client string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.clients[client]
	if e == nil {
		return 0
	}
	now := l.now()
	if now.Sub(e.last) > forgetAfter {
		delete(l.clients, client)
		return 0
	}
	if now.Before(e.until) {
		return e.until.Sub(now)
	}
	return 0
}

// Failed counts a wrong answer from client.
func (l *Limiter) Failed(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.clients) >= maxClients {
		l.pruneLocked(now)
	}
	e := l.clients[client]
	if e == nil || now.Sub(e.last) > forgetAfter {
		e = &limitEntry{}
		l.clients[client] = e
	}
	e.failures++
	e.last = now
	if e.failures >= freeAttempts {
		wait := firstWait << min(e.failures-freeAttempts, 10)
		if wait > maxWait || wait <= 0 {
			wait = maxWait
		}
		e.until = now.Add(wait)
	}
}

// Succeeded clears client's count.
func (l *Limiter) Succeeded(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.clients, client)
}

// pruneLocked forgets the clients with no recent miss; if every one is recent, the oldest half
// goes, so the map can't grow without bound under a flood of addresses.
func (l *Limiter) pruneLocked(now time.Time) {
	for k, e := range l.clients {
		if now.Sub(e.last) > forgetAfter {
			delete(l.clients, k)
		}
	}
	if len(l.clients) < maxClients {
		return
	}
	cutoff := now.Add(-forgetAfter / 2)
	for k, e := range l.clients {
		if e.last.Before(cutoff) || len(l.clients) >= maxClients {
			delete(l.clients, k)
		}
	}
}
