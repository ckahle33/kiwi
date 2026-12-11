package pim

import (
	"context"
	"errors"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Output format (tab separated, one record per line):
//
//	events: year month day hour minute title
//	notes:  id title
//
// NOTE: the AppleScript below has been written against Apple's documented dictionaries but not run
// against real data on this machine (access was not granted when it was written).
const eventsScript = `
set d1 to current date
set time of d1 to 0
set d2 to d1 + (1 * days)
set out to ""
tell application "Calendar"
	repeat with c in calendars
		set evs to (every event of c whose start date ≥ d1 and start date < d2)
		repeat with e in evs
			set s to start date of e
			set out to out & (year of s) & tab & ((month of s) as integer) & tab & (day of s) & tab & (hours of s) & tab & (minutes of s) & tab & (summary of e) & linefeed
		end repeat
	end repeat
end tell
return out`

// Notes are read with bulk property fetches (one Apple event per property, not one per note), which is far
// faster than looping over note objects. Lines are: id, name, year, month, day, hour, minute (modified).
const notesScript = `
tell application "Notes"
	set theIDs to id of every note
	set theNames to name of every note
	set theDates to modification date of every note
end tell
set out to ""
repeat with i from 1 to count of theIDs
	set d to item i of theDates
	set out to out & (item i of theIDs) & tab & (item i of theNames) & tab & (year of d) & tab & ((month of d) as integer) & tab & (day of d) & tab & (hours of d) & tab & (minutes of d) & linefeed
end repeat
return out`

const maxNotes = 8

type osa struct {
	run func(ctx context.Context, script string) (string, error)
}

// NewOSAScript returns a Provider that reads through AppleScript run by run.
func NewOSAScript(run func(ctx context.Context, script string) (string, error)) Provider {
	return osa{run: run}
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

func (o osa) Today(ctx context.Context) ([]Event, error) {
	out, err := o.run(ctx, eventsScript)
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

func (o osa) Notes(ctx context.Context) ([]Note, error) {
	out, err := o.run(ctx, notesScript)
	if err != nil {
		return nil, mapErr(err)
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
