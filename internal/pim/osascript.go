package pim

import (
	"context"
	"errors"
	"html"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Output format (tab separated, one record per line):
//
//	events: year month day hour minute title
//
// Each script starts with a "-- kiwi:<name>" comment, which is how tests tell them apart.
// NOTE: these scripts compile (osacompile) but have not been run against real data on the development
// machine, where macOS had not granted access.
const calendarsScript = `-- kiwi:calendars
set out to ""
tell application "Calendar"
	repeat with c in calendars
		set out to out & (name of c) & linefeed
	end repeat
end tell
return out`

// eventsScript lists today's events of one calendar. Querying calendars one at a time lets a single huge
// calendar be skipped instead of freezing everything: Calendar's "whose" filter can take minutes.
func eventsScript(calendar string) string {
	name := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(calendar)
	return `-- kiwi:events
set d1 to current date
set time of d1 to 0
set d2 to d1 + (1 * days)
set out to ""
tell application "Calendar"
	set c to calendar "` + name + `"
	set evs to (every event of c whose start date ≥ d1 and start date < d2)
	repeat with e in evs
		set s to start date of e
		set out to out & (year of s) & tab & ((month of s) as integer) & tab & (day of s) & tab & (hours of s) & tab & (minutes of s) & tab & (summary of e) & linefeed
	end repeat
end tell
return out`
}

// Notes are read only from the folder named "kiwi" (not Recently Deleted, other accounts or every folder),
// with bulk property fetches (one Apple event per property, not one per note). Lines are: id, name, year,
// month, day, hour, minute (modified). "NOFOLDER" means no folder has that name.
const notesScript = `-- kiwi:notes
set out to ""
set found to false
tell application "Notes"
	repeat with a in accounts
		repeat with f in folders of a
			if (name of f) is "` + NotesFolderName + `" then
				set found to true
				set theIDs to id of notes of f
				set theNames to name of notes of f
				set theDates to modification date of notes of f
				repeat with i from 1 to count of theIDs
					set d to item i of theDates
					set out to out & (item i of theIDs) & tab & (item i of theNames) & tab & (year of d) & tab & ((month of d) as integer) & tab & (day of d) & tab & (hours of d) & tab & (minutes of d) & linefeed
				end repeat
			end if
		end repeat
	end repeat
end tell
if not found then return "NOFOLDER"
return out`

const createFolderScript = `-- kiwi:create-folder
tell application "Notes" to make new folder with properties {name:"` + NotesFolderName + `"}`

func appleScriptString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// createNoteScript makes a note whose first line is the title, in the folder named "kiwi".
func createNoteScript(title string) string {
	body := "<div><h1>" + html.EscapeString(title) + "</h1></div>"
	return `-- kiwi:create-note
tell application "Notes"
	repeat with a in accounts
		repeat with f in folders of a
			if (name of f) is "` + NotesFolderName + `" then
				set n to make new note at f with properties {name:` + appleScriptString(title) + `, body:` + appleScriptString(body) + `}
				return id of n
			end if
		end repeat
	end repeat
end tell
return "NOFOLDER"`
}

// CreateNote makes a note in the kiwi folder and returns its id.
func (o osa) CreateNote(ctx context.Context, title string) (string, error) {
	out, err := o.run(ctx, createNoteScript(title))
	if err != nil {
		return "", mapErr(err)
	}
	if id := strings.TrimSpace(out); id != "NOFOLDER" {
		return id, nil
	}
	return "", ErrNotesFolderMissing
}

func openNoteScript(id string) string {
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(id)
	return "-- kiwi:open-note\ntell application \"Notes\"\n\tactivate\n\tshow note id \"" + esc + "\"\nend tell"
}

// OpenNote shows a note in the Notes app.
func (o osa) OpenNote(ctx context.Context, id string) error {
	_, err := o.run(ctx, openNoteScript(id))
	return mapErr(err)
}

// CreateNotesFolder makes the kiwi folder in the default Notes account.
func (o osa) CreateNotesFolder(ctx context.Context) error {
	_, err := o.run(ctx, createFolderScript)
	return mapErr(err)
}

const (
	maxNotes       = 8
	calendarBudget = 12 * time.Second // per calendar, so one slow calendar is skipped rather than waited for
)

// SkippedError reports calendars that were too slow or unreadable; the events that were read are still returned.
type SkippedError struct{ Calendars []string }

func (e *SkippedError) Error() string {
	return "skipped slow or unreadable calendars: " + strings.Join(e.Calendars, ", ")
}

type osa struct {
	run        func(ctx context.Context, script string) (string, error)
	calTimeout time.Duration
}

// NewOSAScript returns a Provider that reads through AppleScript run by run.
func NewOSAScript(run func(ctx context.Context, script string) (string, error)) Provider {
	return newOSA(run, calendarBudget)
}

func newOSA(run func(ctx context.Context, script string) (string, error), calTimeout time.Duration) osa {
	return osa{run: run, calTimeout: calTimeout}
}

// RunOSAScript is the real runner, using /usr/bin/osascript.
func RunOSAScript(ctx context.Context, script string) (string, error) {
	out, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	if err != nil {
		return "", describeRunError(string(out), err, ctx.Err())
	}
	return string(out), nil
}

// describeRunError turns a failed osascript run into a message that is never empty.
func describeRunError(out string, err, ctxErr error) error {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return errors.New("timed out. macOS may be waiting for you to answer a permission dialog, or the app is slow to start")
	}
	if msg := strings.TrimSpace(out); msg != "" {
		return errors.New(msg)
	}
	return err
}

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "-1743") || strings.Contains(err.Error(), "Not authorized to send Apple events") {
		return ErrPermissionDenied
	}
	return err
}

func (o osa) calendarNames(ctx context.Context) ([]string, error) {
	out, err := o.run(ctx, calendarsScript)
	if err != nil {
		return nil, mapErr(err)
	}
	var names []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			names = append(names, l)
		}
	}
	return names, nil
}

func (o osa) eventsFor(ctx context.Context, calendar string) ([]Event, error) {
	out, err := o.run(ctx, eventsScript(calendar))
	if err != nil {
		return nil, mapErr(err)
	}
	var evs []Event
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.SplitN(l, "\t", 6)
		if len(f) != 6 {
			continue
		}
		n := make([]int, 5)
		for i := range n {
			n[i], _ = strconv.Atoi(strings.TrimSpace(f[i]))
		}
		evs = append(evs, Event{Title: f[5], Start: time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], 0, 0, time.Local)})
	}
	return evs, nil
}

// Today reads every calendar in parallel, each with its own time budget, and merges the results by start time.
func (o osa) Today(ctx context.Context) ([]Event, error) {
	names, err := o.calendarNames(ctx)
	if err != nil {
		return nil, err
	}
	type result struct {
		evs []Event
		err error
	}
	results := make([]result, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, o.calTimeout)
			defer cancel()
			results[i].evs, results[i].err = o.eventsFor(cctx, n)
		}()
	}
	wg.Wait()
	var all []Event
	var skipped []string
	for i, r := range results {
		switch {
		case errors.Is(r.err, ErrPermissionDenied):
			return nil, ErrPermissionDenied
		case r.err != nil:
			skipped = append(skipped, names[i])
		default:
			all = append(all, r.evs...)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
	if len(skipped) > 0 {
		return all, &SkippedError{Calendars: skipped}
	}
	return all, nil
}

func (o osa) Notes(ctx context.Context) ([]Note, error) {
	out, err := o.run(ctx, notesScript)
	if err != nil {
		return nil, mapErr(err)
	}
	if strings.TrimSpace(out) == "NOFOLDER" {
		return nil, ErrNotesFolderMissing
	}
	var notes []Note
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 7 {
			continue
		}
		n := make([]int, 5)
		for i := range n {
			n[i], _ = strconv.Atoi(strings.TrimSpace(f[2+i]))
		}
		notes = append(notes, Note{ID: f[0], Title: f[1], Modified: time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], 0, 0, time.Local)})
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].Modified.After(notes[j].Modified) })
	return notes[:min(len(notes), maxNotes)], nil
}
