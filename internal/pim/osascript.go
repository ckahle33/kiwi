package pim

import (
	"context"
	"fmt"
	"os/exec"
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

const notesScript = `
set out to ""
set i to 0
tell application "Notes"
	repeat with n in notes
		set i to i + 1
		if i > 8 then exit repeat
		set out to out & (id of n) & tab & (name of n) & linefeed
	end repeat
end tell
return out`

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
		return "", fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return string(out), nil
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
		f := strings.SplitN(l, "\t", 2)
		if len(f) == 2 {
			notes = append(notes, Note{ID: f[0], Title: f[1]})
		}
	}
	return notes, nil
}
