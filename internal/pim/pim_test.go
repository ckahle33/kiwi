package pim

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Observed on this machine before access was granted.
const deniedText = "31:49: execution error: Not authorized to send Apple events to Calendar. (-1743)"

func fakeRunner(out string, err error) func(context.Context, string) (string, error) {
	return func(context.Context, string) (string, error) { return out, err }
}

// route answers by which script was asked for (each script starts with a "-- kiwi:<name>" marker).
func route(answers map[string]func(ctx context.Context) (string, error)) func(context.Context, string) (string, error) {
	return func(ctx context.Context, script string) (string, error) {
		for marker, f := range answers {
			if strings.Contains(script, "-- kiwi:"+marker) {
				return f(ctx)
			}
		}
		return "", fmt.Errorf("unexpected script: %.40s", script)
	}
}

func text(s string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return s, nil }
}

func blockUntilDone(ctx context.Context) (string, error) { <-ctx.Done(); return "", ctx.Err() }

func TestParseEventsFromScriptOutput(t *testing.T) {
	p := NewOSAScript(route(map[string]func(context.Context) (string, error){
		"calendars": text("Work\n"),
		"events":    text("2026\t12\t11\t14\t30\tCreator call\n2026\t12\t11\t10\t0\tStandup\n"),
	}))
	ev, err := p.Today(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) != 2 || ev[0].Title != "Standup" || ev[1].Title != "Creator call" || ev[1].Start.Hour() != 14 || ev[1].Start.Minute() != 30 || ev[1].Start.Day() != 11 {
		t.Fatalf("events should be sorted by start: %+v", ev)
	}
}

func TestEachCalendarIsQueriedByName(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	p := NewOSAScript(func(ctx context.Context, script string) (string, error) {
		switch {
		case strings.Contains(script, "-- kiwi:calendars"):
			return "Work\nPer \"Quoted\"\n", nil
		case strings.Contains(script, "-- kiwi:events"):
			mu.Lock()
			asked = append(asked, script)
			mu.Unlock()
		}
		return "", nil
	})
	if _, err := p.Today(context.Background()); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(asked, "\n")
	if len(asked) != 2 || !strings.Contains(joined, `calendar "Work"`) || !strings.Contains(joined, `calendar "Per \"Quoted\""`) {
		t.Fatalf("asked = %v", asked)
	}
}

func TestSlowCalendarIsSkippedAndOthersStillShow(t *testing.T) {
	run := func(ctx context.Context, script string) (string, error) {
		switch {
		case strings.Contains(script, "-- kiwi:calendars"):
			return "Work\nHolidays\n", nil
		case strings.Contains(script, `calendar "Holidays"`):
			return blockUntilDone(ctx)
		}
		return "2026\t12\t11\t10\t0\tStandup\n", nil
	}
	p := newOSA(run, 100*time.Millisecond)
	start := time.Now()
	ev, err := p.Today(context.Background())
	if time.Since(start) > 2*time.Second {
		t.Fatalf("one slow calendar held everything up for %v", time.Since(start))
	}
	var skipped *SkippedError
	if !errors.As(err, &skipped) || len(skipped.Calendars) != 1 || skipped.Calendars[0] != "Holidays" {
		t.Fatalf("err = %v", err)
	}
	if len(ev) != 1 || ev[0].Title != "Standup" {
		t.Fatalf("events from the healthy calendar are missing: %+v", ev)
	}
}

func TestCacheKeepsEventsWhenSomeCalendarsWereSkipped(t *testing.T) {
	p := partial{}
	c := NewCache(p, 0)
	c.Refresh(context.Background())
	ev, _, _ := c.Snapshot()
	evErr, _ := c.Errors()
	if len(ev) != 1 || evErr == nil {
		t.Fatalf("events=%v err=%v", ev, evErr)
	}
}

type partial struct{}

func (partial) Today(context.Context) ([]Event, error) {
	return []Event{{Title: "Standup"}}, &SkippedError{Calendars: []string{"Holidays"}}
}
func (partial) Notes(context.Context) ([]Note, error) { return nil, nil }

func TestParseNotes(t *testing.T) {
	p := NewOSAScript(fakeRunner("x-coredata://1\tworkbench ideas\t2026\t12\t1\t9\t0\nx-coredata://2\tcreator list\t2026\t12\t10\t9\t0\n", nil))
	n, err := p.Notes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 2 || n[0].ID != "x-coredata://2" || n[0].Title != "creator list" || n[1].Title != "workbench ideas" {
		t.Fatalf("notes should be newest first: %+v", n)
	}
}

func TestNotesCappedAtEightNewestFirst(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&sb, "id%d\tnote %d\t2026\t12\t%d\t9\t0\n", i, i, i)
	}
	n, err := NewOSAScript(fakeRunner(sb.String(), nil)).Notes(context.Background())
	if err != nil || len(n) != 8 || n[0].Title != "note 20" || n[7].Title != "note 13" {
		t.Fatalf("n=%+v err=%v", n, err)
	}
}

func TestPermissionDeniedMapsToErrPermissionDenied(t *testing.T) {
	p := NewOSAScript(fakeRunner("", errors.New(deniedText)))
	if _, err := p.Today(context.Background()); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("err = %v", err)
	}
	if _, err := p.Notes(context.Background()); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("err = %v", err)
	}
}

type flaky struct{ fail atomic.Bool }

func (f *flaky) Today(context.Context) ([]Event, error) {
	if f.fail.Load() {
		return nil, errors.New("boom")
	}
	return []Event{{Title: "Standup", Start: time.Now()}}, nil
}
func (f *flaky) Notes(context.Context) ([]Note, error) { return []Note{{ID: "1", Title: "n"}}, nil }

func TestCacheServesStaleOnError(t *testing.T) {
	f := &flaky{}
	c := NewCache(f, 0)
	c.Refresh(context.Background())
	f.fail.Store(true)
	c.Refresh(context.Background())
	ev, notes, err := c.Snapshot()
	if len(ev) != 1 || len(notes) != 1 {
		t.Fatalf("stale data lost: %v %v", ev, notes)
	}
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

type slow struct{ release chan struct{} }

func (s slow) Today(ctx context.Context) ([]Event, error) { <-s.release; return nil, nil }
func (s slow) Notes(ctx context.Context) ([]Note, error)  { return nil, nil }

func TestCacheSnapshotNeverBlocks(t *testing.T) {
	s := slow{release: make(chan struct{})}
	c := NewCache(s, 0)
	go c.Refresh(context.Background())
	time.Sleep(50 * time.Millisecond) // refresh is stuck inside the provider
	done := make(chan struct{})
	go func() { c.Snapshot(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Snapshot blocked behind a slow refresh")
	}
	close(s.release)
}

type split struct {
	release chan struct{}
}

func (s split) Today(ctx context.Context) ([]Event, error) {
	<-s.release
	return nil, errors.New("calendar timed out")
}
func (s split) Notes(ctx context.Context) ([]Note, error) {
	return []Note{{ID: "1", Title: "fast note"}}, nil
}

func TestSlowCalendarDoesNotHoldBackNotes(t *testing.T) {
	s := split{release: make(chan struct{})}
	c := NewCache(s, 0)
	go c.Refresh(context.Background())
	waitUntil(t, func() bool { _, n, _ := c.Snapshot(); return len(n) == 1 })
	close(s.release)
}

func TestErrorsAreReportedPerSource(t *testing.T) {
	s := split{release: make(chan struct{})}
	close(s.release)
	c := NewCache(s, 0)
	c.Refresh(context.Background())
	evErr, noteErr := c.Errors()
	if evErr == nil || !strings.Contains(evErr.Error(), "calendar timed out") || noteErr != nil {
		t.Fatalf("evErr=%v noteErr=%v", evErr, noteErr)
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 60; i++ {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestDoctorReportsEachSourceAndHintsOnPermission(t *testing.T) {
	var buf strings.Builder
	Doctor(context.Background(), fakeRunner("", errors.New(deniedText)), &buf, time.Second)
	out := buf.String()
	for _, want := range []string{"Calendar", "Notes", "not authorized", "Automation", "tccutil reset AppleEvents"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing %q:\n%s", want, out)
		}
	}
	buf.Reset()
	Doctor(context.Background(), route(map[string]func(context.Context) (string, error){
		"notes":     text("id1\tn\t2026\t12\t1\t9\t0\n"),
		"calendars": text("Work\n"),
		"events":    text("2026\t12\t11\t10\t0\tStandup\n"),
	}), &buf, time.Second)
	for _, want := range []string{"1 note", "Work", "1 event"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("doctor did not report %q:\n%s", want, buf.String())
		}
	}
}

func TestDoctorNeverHangsAndNamesTheStepThatDid(t *testing.T) {
	var buf strings.Builder
	start := time.Now()
	Doctor(context.Background(), route(map[string]func(context.Context) (string, error){
		"notes":     blockUntilDone,
		"calendars": text("Work\nHolidays\n"),
		"events": func(ctx context.Context) (string, error) { // every calendar hangs
			return blockUntilDone(ctx)
		},
	}), &buf, 80*time.Millisecond)
	if time.Since(start) > 3*time.Second {
		t.Fatalf("doctor took %v", time.Since(start))
	}
	out := buf.String()
	for _, want := range []string{"Notes", "timed out", "Work", "Holidays", "permission dialog"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing %q:\n%s", want, out)
		}
	}
}

func TestRunErrorsAlwaysSayWhatWentWrong(t *testing.T) {
	exit := errors.New("exit status 1")
	if got := describeRunError("  script error text \n", exit, nil); got.Error() != "script error text" {
		t.Fatalf("got %q", got)
	}
	if got := describeRunError("", errors.New("signal: killed"), nil); got.Error() != "signal: killed" {
		t.Fatalf("empty output should fall back to the exec error: %q", got)
	}
	got := describeRunError("", errors.New("signal: killed"), context.DeadlineExceeded)
	if !strings.Contains(got.Error(), "timed out") || !strings.Contains(got.Error(), "permission dialog") {
		t.Fatalf("timeout message = %q", got)
	}
}
