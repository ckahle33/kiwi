package pim

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Observed on this machine before access was granted.
const deniedText = "31:49: execution error: Not authorized to send Apple events to Calendar. (-1743)"

func fakeRunner(out string, err error) func(context.Context, string) (string, error) {
	return func(context.Context, string) (string, error) { return out, err }
}

func TestParseEventsFromScriptOutput(t *testing.T) {
	p := NewOSAScript(fakeRunner("2026\t12\t11\t10\t0\tStandup\n2026\t12\t11\t14\t30\tCreator call\n", nil))
	ev, err := p.Today(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) != 2 || ev[1].Title != "Creator call" || ev[1].Start.Hour() != 14 || ev[1].Start.Minute() != 30 || ev[1].Start.Day() != 11 {
		t.Fatalf("events = %+v", ev)
	}
}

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
	Doctor(context.Background(), fakeRunner("", errors.New(deniedText)), &buf)
	out := buf.String()
	for _, want := range []string{"Calendar", "Notes", "not authorized", "Automation", "tccutil reset AppleEvents"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing %q:\n%s", want, out)
		}
	}
	buf.Reset()
	Doctor(context.Background(), fakeRunner("2026\t12\t11\t10\t0\tStandup\n", nil), &buf)
	if !strings.Contains(buf.String(), "1 event") {
		t.Errorf("doctor did not report success:\n%s", buf.String())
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
