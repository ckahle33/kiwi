package pim

import (
	"context"
	"errors"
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
	p := NewOSAScript(fakeRunner("x-coredata://1\tworkbench ideas\nx-coredata://2\tcreator list\n", nil))
	n, err := p.Notes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 2 || n[0].ID != "x-coredata://1" || n[1].Title != "creator list" {
		t.Fatalf("notes = %+v", n)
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
