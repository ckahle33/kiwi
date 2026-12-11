package pim

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// Doctor reads Calendar and Notes once, printing what happened and how long each took, so a person can
// see exactly what macOS says. Run it from the terminal app you use kiwi in: that app is the one macOS
// asks for permission.
func Doctor(ctx context.Context, run func(context.Context, string) (string, error), w io.Writer) {
	p := NewOSAScript(run)
	denied := false
	report := func(name string, count int, noun string, d time.Duration, err error) {
		switch {
		case err == nil:
			fmt.Fprintf(w, "%s: ok, %s in %.1fs\n", name, plural(count, noun), d.Seconds())
		case errors.Is(err, ErrPermissionDenied):
			denied = true
			fmt.Fprintf(w, "%s: not authorized (macOS refused after %.1fs)\n", name, d.Seconds())
		default:
			fmt.Fprintf(w, "%s: failed after %.1fs: %v\n", name, d.Seconds(), err)
		}
	}
	start := time.Now()
	ev, err := p.Today(ctx)
	report("Calendar", len(ev), "event", time.Since(start), err)
	start = time.Now()
	notes, err := p.Notes(ctx)
	report("Notes", len(notes), "note", time.Since(start), err)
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
