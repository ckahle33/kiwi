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
	Title  string
	Start  time.Time
	AllDay bool
}

// Note is one Apple Note.
type Note struct {
	ID, Title string
	Modified  time.Time
}

// ErrPermissionDenied means macOS has not granted this program access to Calendar or Notes.
var ErrPermissionDenied = errors.New("macOS has not granted access to Calendar/Notes")

// ErrCalendarDenied means macOS has not granted this program Calendar access (Privacy & Security > Calendars).
var ErrCalendarDenied = errors.New("macOS has not granted Calendar access")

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
	evErr   error
	noteErr error
	fetched time.Time
}

// NewCache wraps p; Refresh is a no-op while data is younger than ttl.
func NewCache(p Provider, ttl time.Duration) *Cache { return &Cache{p: p, ttl: ttl} }

// Snapshot returns the cached data and the combined error from the latest refresh (nil if both succeeded).
// It never calls the provider.
func (c *Cache) Snapshot() ([]Event, []Note, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.events, c.notes, errors.Join(c.evErr, c.noteErr)
}

// Errors returns the latest error for Calendar and for Notes separately.
func (c *Cache) Errors() (calendar, notes error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.evErr, c.noteErr
}

// Refresh fetches Calendar and Notes independently and in parallel, so one slow source does not hold the
// other back; stale data is kept when a fetch fails. Call it from a goroutine.
func (c *Cache) Refresh(ctx context.Context) {
	c.mu.Lock()
	fresh := c.evErr == nil && c.noteErr == nil && !c.fetched.IsZero() && time.Since(c.fetched) < c.ttl
	c.mu.Unlock()
	if fresh {
		return
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // not holding the lock: providers are slow
		defer wg.Done()
		ev, err := c.p.Today(ctx)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.evErr = err
		var skipped *SkippedError
		if err == nil || errors.As(err, &skipped) { // partial results are still worth showing
			c.events = ev
		}
	}()
	go func() {
		defer wg.Done()
		notes, err := c.p.Notes(ctx)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.noteErr = err
		if err == nil {
			c.notes = notes
		}
	}()
	wg.Wait()
	c.mu.Lock()
	if c.evErr == nil && c.noteErr == nil {
		c.fetched = time.Now()
	}
	c.mu.Unlock()
}
