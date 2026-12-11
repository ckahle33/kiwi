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

// ErrNotesFolderMissing means there is no Notes folder named "kiwi" yet.
var ErrNotesFolderMissing = errors.New(`no Notes folder named "kiwi"`)

// NotesFolderName is the Notes folder kiwi lists and keeps its docs in.
const NotesFolderName = "kiwi"

// NoteActions is implemented by providers that can open a note in the Notes app and create the kiwi folder.
type NoteActions interface {
	OpenNote(ctx context.Context, id string) error
	CreateNotesFolder(ctx context.Context) error
	CreateNote(ctx context.Context, title string) (id string, err error)
}

// Reminder is an incomplete reminder due today or earlier.
type Reminder struct {
	Title, List string
	Due         time.Time
	HasTime     bool // false when only a date was set
}

// Overdue reports whether the reminder's due moment has passed: by time when it has one, otherwise by day.
func (r Reminder) Overdue(now time.Time) bool {
	if r.HasTime {
		return r.Due.Before(now)
	}
	y, m, d := now.Date()
	return r.Due.Before(time.Date(y, m, d, 0, 0, 0, 0, now.Location()))
}

// RemindersProvider is implemented by providers that can also read Reminders.
type RemindersProvider interface {
	Reminders(ctx context.Context) ([]Reminder, error)
}

// ErrRemindersDenied means macOS has not granted this program Reminders access (Privacy & Security > Reminders).
var ErrRemindersDenied = errors.New("macOS has not granted Reminders access")

// ErrCalendarDenied means macOS has not granted this program Calendar access (Privacy & Security > Calendars).
var ErrCalendarDenied = errors.New("macOS has not granted Calendar access")

// Provider reads Calendar and Notes.
type Provider interface {
	Today(ctx context.Context) ([]Event, error)
	Notes(ctx context.Context) ([]Note, error)
}

// Cache holds the last good data so the UI never waits on AppleScript.
type Cache struct {
	p         Provider
	ttl       time.Duration
	mu        sync.Mutex
	events    []Event
	notes     []Note
	evErr     error
	noteErr   error
	reminders []Reminder
	remErr    error
	fetched   time.Time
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

// OpenNote shows the note in the Notes app.
func (c *Cache) OpenNote(ctx context.Context, id string) error {
	na, ok := c.p.(NoteActions)
	if !ok {
		return errors.New("this provider cannot open notes")
	}
	return na.OpenNote(ctx, id)
}

// CreateNote makes a note with the given title in the kiwi folder and returns its id.
func (c *Cache) CreateNote(ctx context.Context, title string) (string, error) {
	na, ok := c.p.(NoteActions)
	if !ok {
		return "", errors.New("this provider cannot create notes")
	}
	return na.CreateNote(ctx, title)
}

// CreateNotesFolder makes the kiwi folder in Notes.
func (c *Cache) CreateNotesFolder(ctx context.Context) error {
	na, ok := c.p.(NoteActions)
	if !ok {
		return errors.New("this provider cannot create folders")
	}
	return na.CreateNotesFolder(ctx)
}

// RemindersEnabled reports whether the provider can read Reminders at all.
func (c *Cache) RemindersEnabled() bool {
	_, ok := c.p.(RemindersProvider)
	return ok
}

// Reminders returns the cached reminders and the latest error reading them.
func (c *Cache) Reminders() ([]Reminder, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reminders, c.remErr
}

// Refresh fetches Calendar and Notes independently and in parallel, so one slow source does not hold the
// other back; stale data is kept when a fetch fails. Call it from a goroutine.
func (c *Cache) Refresh(ctx context.Context) {
	c.mu.Lock()
	fresh := c.evErr == nil && c.noteErr == nil && c.remErr == nil && !c.fetched.IsZero() && time.Since(c.fetched) < c.ttl
	c.mu.Unlock()
	if fresh {
		return
	}
	var wg sync.WaitGroup
	if rp, ok := c.p.(RemindersProvider); ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rs, err := rp.Reminders(ctx)
			c.mu.Lock()
			defer c.mu.Unlock()
			c.remErr = err
			if err == nil {
				c.reminders = rs
			}
		}()
	}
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
	if c.evErr == nil && c.noteErr == nil && c.remErr == nil {
		c.fetched = time.Now()
	}
	c.mu.Unlock()
}
