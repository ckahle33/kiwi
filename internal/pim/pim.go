// Package pim reads today's Calendar events and recent Notes titles from macOS, read-only.
package pim

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Event is one calendar event today.
type Event struct {
	Title string
	Start time.Time
}

// Note is one Apple Note.
type Note struct {
	ID, Title string
}

// ErrPermissionDenied means macOS has not granted this program access to Calendar or Notes.
var ErrPermissionDenied = errors.New("macOS has not granted access to Calendar/Notes")

// Provider reads Calendar and Notes.
type Provider interface {
	Today(ctx context.Context) ([]Event, error)
	Notes(ctx context.Context) ([]Note, error)
}

// Cache holds the last good data so the UI never waits on AppleScript.
type Cache struct {
	p       Provider
	ttl     time.Duration
	mu      sync.Mutex
	events  []Event
	notes   []Note
	err     error
	fetched time.Time
}

// NewCache wraps p; Refresh is a no-op while data is younger than ttl.
func NewCache(p Provider, ttl time.Duration) *Cache { return &Cache{p: p, ttl: ttl} }

// Snapshot returns the cached data and the error from the latest refresh (nil if it succeeded).
// It never calls the provider.
func (c *Cache) Snapshot() ([]Event, []Note, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.events, c.notes, c.err
}

// Refresh fetches fresh data, keeping stale data if the fetch fails. Call it from a goroutine.
func (c *Cache) Refresh(ctx context.Context) {
	c.mu.Lock()
	fresh := c.err == nil && !c.fetched.IsZero() && time.Since(c.fetched) < c.ttl
	c.mu.Unlock()
	if fresh {
		return
	}
	ev, err1 := c.p.Today(ctx) // not holding the lock: providers are slow
	notes, err2 := c.p.Notes(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err1 == nil {
		c.events = ev
	}
	if err2 == nil {
		c.notes = notes
	}
	c.err = errors.Join(err1, err2)
	if c.err == nil {
		c.fetched = time.Now()
	}
}
