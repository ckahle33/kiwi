package pim

import (
	"context"
	"errors"
	"fmt"
	"os"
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

// --- EventKit helper

func helperOut(stdout string, code int, stderr string) HelperRunner {
	return func(ctx context.Context, path string, args ...string) (string, int, string, error) {
		return stdout, code, stderr, nil
	}
}

func fakeCompile(count *int) func(src, plist, out string) error {
	return func(src, plist, out string) error {
		*count++
		return os.WriteFile(out, []byte("binary"), 0o755)
	}
}

func TestEventKitParsesEventsSortedWithAllDay(t *testing.T) {
	var n int
	ek := newEventKit(t.TempDir(), fakeCompile(&n), helperOut("2026\t12\t11\t14\t30\tCreator call\t0\n2026\t12\t11\t0\t0\tChristmas Eve\t1\n", 0, ""))
	ev, err := ek.Today(context.Background())
	if err != nil || len(ev) != 2 {
		t.Fatalf("ev=%v err=%v", ev, err)
	}
	if ev[0].Title != "Christmas Eve" || !ev[0].AllDay || ev[1].Title != "Creator call" || ev[1].AllDay || ev[1].Start.Hour() != 14 {
		t.Fatalf("events = %+v", ev)
	}
}

func TestEventKitExitCodesBecomeUsefulErrors(t *testing.T) {
	var n int
	_, err := newEventKit(t.TempDir(), fakeCompile(&n), helperOut("", 2, "NOT_AUTHORIZED: refused")).Today(context.Background())
	if !errors.Is(err, ErrCalendarDenied) {
		t.Fatalf("code 2: %v", err)
	}
	_, err = newEventKit(t.TempDir(), fakeCompile(&n), helperOut("", 3, "timed out waiting for the Calendar permission dialog")).Today(context.Background())
	if err == nil || !strings.Contains(err.Error(), "permission dialog") {
		t.Fatalf("code 3: %v", err)
	}
	_, err = newEventKit(t.TempDir(), fakeCompile(&n), helperOut("", 1, "boom")).Today(context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("other code: %v", err)
	}
}

func TestHelperIsBuiltOnceAndRebuiltWhenTheSourceChanges(t *testing.T) {
	dir := t.TempDir()
	var n int
	p1, err := EnsureHelper(dir, []byte("v1"), []byte("plist"), fakeCompile(&n))
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := EnsureHelper(dir, []byte("v1"), []byte("plist"), fakeCompile(&n))
	if n != 1 || p1 != p2 {
		t.Fatalf("builds=%d p1=%s p2=%s", n, p1, p2)
	}
	p3, _ := EnsureHelper(dir, []byte("v2"), []byte("plist"), fakeCompile(&n))
	if n != 2 || p3 == p1 {
		t.Fatalf("source change not rebuilt: builds=%d", n)
	}
	if _, err := os.Stat(p1); err == nil {
		t.Fatal("old helper binary was not cleaned up")
	}
}

func TestMissingCompilerMeansHelperUnavailableAndAppleScriptTakesOver(t *testing.T) {
	failCompile := func(src, plist, out string) error { return fmt.Errorf("%w: swiftc not found", ErrHelperUnavailable) }
	osaRun := route(map[string]func(context.Context) (string, error){
		"calendars": text("Work\n"),
		"events":    text("2026\t12\t11\t9\t0\tFallback event\n"),
		"notes":     text(""),
	})
	p := newHybrid(newEventKit(t.TempDir(), failCompile, helperOut("", 0, "")), NewOSAScript(osaRun))
	ev, err := p.Today(context.Background())
	if err != nil || len(ev) != 1 || ev[0].Title != "Fallback event" {
		t.Fatalf("ev=%v err=%v", ev, err)
	}
}

func TestDeniedCalendarIsNotSilentlyRetriedViaAppleScript(t *testing.T) {
	var n int
	osaCalled := false
	osaRun := func(ctx context.Context, script string) (string, error) { osaCalled = true; return "", nil }
	p := newHybrid(newEventKit(t.TempDir(), fakeCompile(&n), helperOut("", 2, "NOT_AUTHORIZED")), NewOSAScript(osaRun))
	if _, err := p.Today(context.Background()); !errors.Is(err, ErrCalendarDenied) || osaCalled {
		t.Fatalf("err=%v osaCalled=%v", err, osaCalled)
	}
}

// --- doctor

type scripted struct {
	events func(ctx context.Context) ([]Event, error)
	notes  func(ctx context.Context) ([]Note, error)
}

func (s scripted) Today(ctx context.Context) ([]Event, error) { return s.events(ctx) }
func (s scripted) Notes(ctx context.Context) ([]Note, error)  { return s.notes(ctx) }

func TestDoctorReportsEachSource(t *testing.T) {
	var buf strings.Builder
	Doctor(context.Background(), scripted{
		events: func(context.Context) ([]Event, error) { return []Event{{Title: "Standup"}}, nil },
		notes:  func(context.Context) ([]Note, error) { return []Note{{Title: "a"}, {Title: "b"}}, nil },
	}, &buf, time.Second)
	for _, want := range []string{"Notes ... ok, 2 notes", "Calendar ... ok, 1 event today"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q:\n%s", want, buf.String())
		}
	}
}

func TestDoctorGivesTheRightFixForEachPermission(t *testing.T) {
	var buf strings.Builder
	Doctor(context.Background(), scripted{
		events: func(context.Context) ([]Event, error) { return nil, ErrCalendarDenied },
		notes:  func(context.Context) ([]Note, error) { return nil, ErrPermissionDenied },
	}, &buf, time.Second)
	out := buf.String()
	for _, want := range []string{"Privacy & Security > Calendars", "Privacy & Security > Automation", "tccutil reset"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestDoctorNeverHangsAndNamesTheStepThatDid(t *testing.T) {
	var buf strings.Builder
	start := time.Now()
	Doctor(context.Background(), scripted{
		events: func(ctx context.Context) ([]Event, error) { <-ctx.Done(); return nil, ctx.Err() },
		notes:  func(ctx context.Context) ([]Note, error) { <-ctx.Done(); return nil, ctx.Err() },
	}, &buf, 80*time.Millisecond)
	if time.Since(start) > 3*time.Second {
		t.Fatalf("doctor took %v", time.Since(start))
	}
	for _, want := range []string{"Notes ... timed out", "Calendar ... timed out", "permission dialog"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q:\n%s", want, buf.String())
		}
	}
}

// --- reminders

func TestEventKitParsesRemindersWithAndWithoutATime(t *testing.T) {
	var n int
	var gotArgs []string
	run := func(ctx context.Context, path string, args ...string) (string, int, string, error) {
		gotArgs = args
		return "2026\t12\t4\t8\t30\tFeed the cat\tReminders\n2026\t11\t24\t-1\t-1\tCall the plumber\tHome\n", 0, "", nil
	}
	rs, err := newEventKit(t.TempDir(), fakeCompile(&n), run).Reminders(context.Background())
	if err != nil || len(gotArgs) != 1 || gotArgs[0] != "reminders" {
		t.Fatalf("err=%v args=%v", err, gotArgs)
	}
	if len(rs) != 2 || rs[0].Title != "Call the plumber" || rs[0].HasTime || rs[0].List != "Home" || rs[1].Title != "Feed the cat" || !rs[1].HasTime || rs[1].Due.Hour() != 8 {
		t.Fatalf("reminders (sorted by due date) = %+v", rs)
	}
}

func TestReminderOverdueRules(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.Local)
	cases := []struct {
		name string
		r    Reminder
		want bool
	}{
		{"earlier today with a time", Reminder{Due: time.Date(2026, 12, 11, 8, 0, 0, 0, time.Local), HasTime: true}, true},
		{"later today with a time", Reminder{Due: time.Date(2026, 12, 11, 15, 0, 0, 0, time.Local), HasTime: true}, false},
		{"today, date only", Reminder{Due: time.Date(2026, 12, 11, 0, 0, 0, 0, time.Local)}, false},
		{"yesterday, date only", Reminder{Due: time.Date(2026, 12, 10, 0, 0, 0, 0, time.Local)}, true},
	}
	for _, c := range cases {
		if got := c.r.Overdue(now); got != c.want {
			t.Errorf("%s: Overdue = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRemindersExitCodeTwoIsRemindersDenied(t *testing.T) {
	var n int
	_, err := newEventKit(t.TempDir(), fakeCompile(&n), helperOut("", 2, "NOT_AUTHORIZED")).Reminders(context.Background())
	if !errors.Is(err, ErrRemindersDenied) {
		t.Fatalf("err = %v", err)
	}
}

type withReminders struct {
	scripted
	reminders func(ctx context.Context) ([]Reminder, error)
}

func (w withReminders) Reminders(ctx context.Context) ([]Reminder, error) { return w.reminders(ctx) }

func TestCacheFetchesRemindersAndKeepsTheirErrorSeparate(t *testing.T) {
	ok := scripted{
		events: func(context.Context) ([]Event, error) { return []Event{{Title: "Standup"}}, nil },
		notes:  func(context.Context) ([]Note, error) { return nil, nil },
	}
	c := NewCache(withReminders{ok, func(context.Context) ([]Reminder, error) { return nil, ErrRemindersDenied }}, 0)
	c.Refresh(context.Background())
	rs, rerr := c.Reminders()
	ev, _, _ := c.Snapshot()
	if !errors.Is(rerr, ErrRemindersDenied) || len(rs) != 0 || len(ev) != 1 {
		t.Fatalf("rs=%v rerr=%v ev=%v", rs, rerr, ev)
	}
	c = NewCache(withReminders{ok, func(context.Context) ([]Reminder, error) { return []Reminder{{Title: "Feed the cat"}}, nil }}, 0)
	c.Refresh(context.Background())
	if rs, rerr := c.Reminders(); rerr != nil || len(rs) != 1 {
		t.Fatalf("rs=%v rerr=%v", rs, rerr)
	}
}

func TestCacheStillWorksForProvidersWithoutReminders(t *testing.T) {
	c := NewCache(scripted{
		events: func(context.Context) ([]Event, error) { return nil, nil },
		notes:  func(context.Context) ([]Note, error) { return nil, nil },
	}, 0)
	c.Refresh(context.Background())
	if rs, err := c.Reminders(); len(rs) != 0 || err != nil {
		t.Fatalf("rs=%v err=%v", rs, err)
	}
}

func TestDoctorAlsoChecksRemindersAndSaysWhereToAllowThem(t *testing.T) {
	var buf strings.Builder
	p := withReminders{
		scripted{
			events: func(context.Context) ([]Event, error) { return nil, nil },
			notes:  func(context.Context) ([]Note, error) { return nil, nil },
		},
		func(context.Context) ([]Reminder, error) { return nil, ErrRemindersDenied },
	}
	Doctor(context.Background(), p, &buf, time.Second)
	for _, want := range []string{"Reminders ... not authorized", "Privacy & Security > Reminders"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q:\n%s", want, buf.String())
		}
	}
	buf.Reset()
	p.reminders = func(context.Context) ([]Reminder, error) { return []Reminder{{Title: "a"}, {Title: "b"}}, nil }
	Doctor(context.Background(), p, &buf, time.Second)
	if !strings.Contains(buf.String(), "Reminders ... ok, 2 reminders") {
		t.Errorf("doctor output:\n%s", buf.String())
	}
}

// --- the kiwi folder in Notes

func TestNotesAreReadOnlyFromTheKiwiFolder(t *testing.T) {
	var asked string
	p := NewOSAScript(func(ctx context.Context, script string) (string, error) { asked = script; return "", nil })
	if _, err := p.Notes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked, `is "kiwi"`) || strings.Contains(asked, "every note") {
		t.Fatalf("the notes script should look only inside the folder named kiwi:\n%s", asked)
	}
}

func TestNoKiwiFolderBecomesAnErrorTheUIcanExplain(t *testing.T) {
	_, err := NewOSAScript(fakeRunner("NOFOLDER\n", nil)).Notes(context.Background())
	if !errors.Is(err, ErrNotesFolderMissing) {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenNoteShowsItByIdInTheNotesApp(t *testing.T) {
	var asked string
	p := NewOSAScript(func(ctx context.Context, script string) (string, error) { asked = script; return "", nil })
	na, ok := p.(NoteActions)
	if !ok {
		t.Fatal("the AppleScript provider should be able to open notes")
	}
	if err := na.OpenNote(context.Background(), `x-coredata://AB-12/ICNote/p5 "q"`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked, "activate") || !strings.Contains(asked, `show note id "x-coredata://AB-12/ICNote/p5 \"q\""`) {
		t.Fatalf("script:\n%s", asked)
	}
}

func TestCreateFolderMakesTheKiwiFolder(t *testing.T) {
	var asked string
	p := NewOSAScript(func(ctx context.Context, script string) (string, error) { asked = script; return "", nil })
	if err := p.(NoteActions).CreateNotesFolder(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked, "make new folder") || !strings.Contains(asked, `"kiwi"`) {
		t.Fatalf("script:\n%s", asked)
	}
}

type actionsProvider struct {
	scripted
	opened  []string
	created int
	titles  []string
}

func (a *actionsProvider) OpenNote(ctx context.Context, id string) error {
	a.opened = append(a.opened, id)
	return nil
}
func (a *actionsProvider) CreateNote(ctx context.Context, title string) (string, error) {
	a.titles = append(a.titles, title)
	return "new-id", nil
}
func (a *actionsProvider) CreateNotesFolder(ctx context.Context) error { a.created++; return nil }

func TestCacheForwardsNoteActionsAndSaysWhenUnsupported(t *testing.T) {
	a := &actionsProvider{}
	c := NewCache(a, 0)
	if err := c.OpenNote(context.Background(), "id1"); err != nil || len(a.opened) != 1 || a.opened[0] != "id1" {
		t.Fatalf("err=%v opened=%v", err, a.opened)
	}
	if err := c.CreateNotesFolder(context.Background()); err != nil || a.created != 1 {
		t.Fatalf("err=%v created=%d", err, a.created)
	}
	plain := NewCache(scripted{}, 0)
	if err := plain.OpenNote(context.Background(), "id1"); err == nil {
		t.Fatal("expected an error from a provider that cannot open notes")
	}
}

func TestDoctorExplainsAMissingKiwiFolderInsteadOfCallingItAFailure(t *testing.T) {
	var buf strings.Builder
	Doctor(context.Background(), scripted{
		events: func(context.Context) ([]Event, error) { return nil, nil },
		notes:  func(context.Context) ([]Note, error) { return nil, ErrNotesFolderMissing },
	}, &buf, time.Second)
	out := buf.String()
	if strings.Contains(out, "failed") || !strings.Contains(out, `no folder named "kiwi"`) || !strings.Contains(out, "press c") {
		t.Fatalf("doctor output:\n%s", out)
	}
}

func TestCreateNoteMakesANoteInTheKiwiFolderAndReturnsItsID(t *testing.T) {
	var asked string
	p := NewOSAScript(func(ctx context.Context, script string) (string, error) {
		asked = script
		return "x-coredata://AB/ICNote/p9\n", nil
	})
	id, err := p.(NoteActions).CreateNote(context.Background(), `Plan "A" & <b>`)
	if err != nil || id != "x-coredata://AB/ICNote/p9" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	for _, want := range []string{"make new note", `is "kiwi"`, `name:"Plan \"A\" & <b>"`, "&amp;", "&lt;b&gt;"} {
		if !strings.Contains(asked, want) {
			t.Errorf("script missing %q:\n%s", want, asked)
		}
	}
}

func TestCreateNoteInAMissingFolderIsReportedAsSuch(t *testing.T) {
	_, err := NewOSAScript(fakeRunner("NOFOLDER\n", nil)).(NoteActions).CreateNote(context.Background(), "x")
	if !errors.Is(err, ErrNotesFolderMissing) {
		t.Fatalf("err = %v", err)
	}
}

func TestCacheForwardsCreateNote(t *testing.T) {
	a := &actionsProvider{}
	id, err := NewCache(a, 0).CreateNote(context.Background(), "hello")
	if err != nil || id != "new-id" || len(a.titles) != 1 || a.titles[0] != "hello" {
		t.Fatalf("id=%q err=%v titles=%v", id, err, a.titles)
	}
}
