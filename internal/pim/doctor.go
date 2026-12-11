package pim

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// Doctor reads Notes and then Calendar once, printing progress as it goes and giving each step its own
// time limit, so it can never sit silent. Run it from the terminal app you use kiwi in: that app is the
// one macOS asks for permission.
func Doctor(ctx context.Context, p Provider, w io.Writer, stepTimeout time.Duration) {
	var calendarDenied, notesDenied, remindersDenied bool
	step := func(label string, f func(ctx context.Context) (string, error), denied *bool) {
		fmt.Fprintf(w, "%s ... ", label)
		sctx, cancel := context.WithTimeout(ctx, stepTimeout)
		defer cancel()
		start := time.Now()
		detail, err := f(sctx)
		took := time.Since(start).Seconds()
		switch {
		case err == nil:
			fmt.Fprintf(w, "ok, %s (%.1fs)\n", detail, took)
		case errors.Is(err, ErrNotesFolderMissing):
			fmt.Fprintf(w, "ok, but Notes has no folder named \"kiwi\" yet (%.1fs); press c on kiwi's home screen to create it\n", took)
		case errors.Is(err, ErrPermissionDenied), errors.Is(err, ErrCalendarDenied), errors.Is(err, ErrRemindersDenied):
			*denied = true
			fmt.Fprintf(w, "not authorized (macOS refused after %.1fs)\n", took)
		case sctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
			fmt.Fprintf(w, "timed out after %.0fs. macOS may be waiting for you to answer a permission dialog (check the screen), or this is just slow\n", took)
		default:
			fmt.Fprintf(w, "failed after %.1fs: %v\n", took, err)
		}
	}
	step("Notes", func(c context.Context) (string, error) {
		n, err := p.Notes(c)
		return plural(len(n), "note"), err
	}, &notesDenied)
	step("Calendar", func(c context.Context) (string, error) {
		ev, err := p.Today(c)
		return plural(len(ev), "event") + " today", err
	}, &calendarDenied)
	if rp, ok := p.(RemindersProvider); ok {
		step("Reminders", func(c context.Context) (string, error) {
			rs, err := rp.Reminders(c)
			return plural(len(rs), "reminder") + " due today or overdue", err
		}, &remindersDenied)
	}
	if calendarDenied {
		fmt.Fprintln(w, "\nCalendar: open System Settings > Privacy & Security > Calendars and turn on your terminal app (Full Access).")
	}
	if remindersDenied {
		fmt.Fprintln(w, "\nReminders: open System Settings > Privacy & Security > Reminders and turn on your terminal app (Full Access).")
	}
	if notesDenied {
		fmt.Fprintln(w, "\nNotes: open System Settings > Privacy & Security > Automation, find your terminal app, and switch on Notes.")
	}
	if calendarDenied || notesDenied || remindersDenied {
		fmt.Fprintln(w, `If your terminal is not listed (you may have clicked "Don't Allow" earlier), run: tccutil reset Calendar (or Reminders, or AppleEvents for Notes), then run kiwi doctor again to get the prompt. A reset applies to every app.`)
	}
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
