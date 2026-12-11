package pim

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// Doctor reads Notes and then each calendar once, printing progress as it goes and giving every step its
// own time limit, so it can never sit silent. Run it from the terminal app you use kiwi in: that app is
// the one macOS asks for permission.
func Doctor(ctx context.Context, run func(context.Context, string) (string, error), w io.Writer, stepTimeout time.Duration) {
	p := newOSA(run, stepTimeout)
	denied := false
	step := func(label string, f func(ctx context.Context) (string, error)) {
		fmt.Fprintf(w, "%s ... ", label)
		sctx, cancel := context.WithTimeout(ctx, stepTimeout)
		defer cancel()
		start := time.Now()
		detail, err := f(sctx)
		took := time.Since(start).Seconds()
		switch {
		case err == nil:
			fmt.Fprintf(w, "ok, %s (%.1fs)\n", detail, took)
		case errors.Is(err, ErrPermissionDenied):
			denied = true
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
	})
	var names []string
	step("Calendar list", func(c context.Context) (string, error) {
		var err error
		names, err = p.calendarNames(c)
		return plural(len(names), "calendar"), err
	})
	for _, n := range names {
		step("  "+n, func(c context.Context) (string, error) {
			ev, err := p.eventsFor(c, n)
			return plural(len(ev), "event") + " today", err
		})
	}
	if denied {
		fmt.Fprintln(w, `
macOS has not allowed this terminal to control Calendar/Notes. Open System Settings > Privacy & Security >
Automation, find your terminal app, and switch on Calendar and Notes. If your terminal is not listed
there (you may have clicked "Don't Allow" earlier), run: tccutil reset AppleEvents
and start kiwi again to get the prompt. That reset applies to every app, so each will ask again.`)
	}
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
