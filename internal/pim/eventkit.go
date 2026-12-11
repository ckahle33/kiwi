package pim

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Calendar events are read by a small Swift helper that uses EventKit. Scripting Calendar.app is far too
// slow on real calendars (minutes) and does not expand recurring events. The helper's source is embedded
// here and compiled once into the config directory, keyed by a hash of the source.

//go:embed eventkit/kiwi-events.swift
var helperSource []byte

//go:embed eventkit/Info.plist
var helperPlist []byte

// ErrHelperUnavailable means the helper could not be built or run (no Swift compiler, for example); callers
// fall back to scripting Calendar.
var ErrHelperUnavailable = errors.New("calendar helper unavailable")

// HelperRunner runs the helper binary and reports its output and exit code.
type HelperRunner func(ctx context.Context, path string, args ...string) (stdout string, code int, stderr string, err error)

// EnsureHelper returns the path of the compiled helper for this source, compiling it if needed and removing
// binaries built from older sources.
func EnsureHelper(binDir string, src, plist []byte, compile func(srcPath, plistPath, outPath string) error) (string, error) {
	sum := sha256.Sum256(append(append([]byte(nil), src...), plist...))
	out := filepath.Join(binDir, "kiwi-events-"+hex.EncodeToString(sum[:])[:12])
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("%w: %v", ErrHelperUnavailable, err)
	}
	work, err := os.MkdirTemp(binDir, "build-")
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrHelperUnavailable, err)
	}
	defer os.RemoveAll(work)
	srcPath, plistPath, tmpOut := filepath.Join(work, "kiwi-events.swift"), filepath.Join(work, "Info.plist"), filepath.Join(work, "out")
	if err := os.WriteFile(srcPath, src, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(plistPath, plist, 0o644); err != nil {
		return "", err
	}
	if err := compile(srcPath, plistPath, tmpOut); err != nil {
		if errors.Is(err, ErrHelperUnavailable) {
			return "", err
		}
		return "", fmt.Errorf("%w: %v", ErrHelperUnavailable, err)
	}
	if err := os.Rename(tmpOut, out); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(binDir, "kiwi-events-*"))
	for _, o := range old {
		if o != out {
			_ = os.Remove(o)
		}
	}
	return out, nil
}

// CompileWithSwiftc builds the helper with swiftc, embedding the Info.plist macOS needs to show the permission dialog.
func CompileWithSwiftc(src, plist, out string) error {
	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		return fmt.Errorf("%w: swiftc not found (install Xcode or the command line tools)", ErrHelperUnavailable)
	}
	cmd := exec.Command(swiftc, "-O", src, "-o", out, "-Xlinker", "-sectcreate", "-Xlinker", "__TEXT", "-Xlinker", "__info_plist", "-Xlinker", plist)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("swiftc failed: %s", strings.TrimSpace(string(b)))
	}
	return nil
}

// RunHelper is the real HelperRunner.
func RunHelper(ctx context.Context, path string, args ...string) (string, int, string, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return stdout.String(), ee.ExitCode(), stderr.String(), nil
	}
	if err != nil {
		return "", -1, stderr.String(), err
	}
	return stdout.String(), 0, stderr.String(), nil
}

type eventKit struct {
	binDir  string
	compile func(src, plist, out string) error
	run     HelperRunner
	mu      sync.Mutex
	path    string
}

func newEventKit(binDir string, compile func(src, plist, out string) error, run HelperRunner) *eventKit {
	return &eventKit{binDir: binDir, compile: compile, run: run}
}

func (e *eventKit) helper() (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.path != "" {
		return e.path, nil
	}
	p, err := EnsureHelper(e.binDir, helperSource, helperPlist, e.compile)
	if err == nil {
		e.path = p
	}
	return p, err
}

// Today lists today's events across every calendar.
func (e *eventKit) Today(ctx context.Context) ([]Event, error) {
	path, err := e.helper()
	if err != nil {
		return nil, err
	}
	out, code, stderr, err := e.run(ctx, path)
	switch {
	case err != nil:
		if ctx.Err() != nil {
			return nil, describeRunError("", err, ctx.Err())
		}
		return nil, fmt.Errorf("%w: %v", ErrHelperUnavailable, err)
	case code == 2:
		return nil, ErrCalendarDenied
	case code != 0:
		return nil, fmt.Errorf("calendar helper: %s", strings.TrimSpace(stderr))
	}
	var evs []Event
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 7 {
			continue
		}
		n := make([]int, 5)
		for i := range n {
			n[i], _ = strconv.Atoi(f[i])
		}
		evs = append(evs, Event{Title: f[5], AllDay: f[6] == "1", Start: time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], 0, 0, time.Local)})
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Start.Before(evs[j].Start) })
	return evs, nil
}

// Reminders lists incomplete reminders due today or earlier, oldest first.
func (e *eventKit) Reminders(ctx context.Context) ([]Reminder, error) {
	path, err := e.helper()
	if err != nil {
		return nil, err
	}
	out, code, stderr, err := e.run(ctx, path, "reminders")
	switch {
	case err != nil:
		if ctx.Err() != nil {
			return nil, describeRunError("", err, ctx.Err())
		}
		return nil, fmt.Errorf("%w: %v", ErrHelperUnavailable, err)
	case code == 2:
		return nil, ErrRemindersDenied
	case code != 0:
		return nil, fmt.Errorf("reminders helper: %s", strings.TrimSpace(stderr))
	}
	var rs []Reminder
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 7 {
			continue
		}
		n := make([]int, 5)
		for i := range n {
			n[i], _ = strconv.Atoi(f[i])
		}
		due := time.Date(n[0], time.Month(n[1]), n[2], max(n[3], 0), max(n[4], 0), 0, 0, time.Local)
		rs = append(rs, Reminder{Title: f[5], List: f[6], Due: due, HasTime: n[3] >= 0})
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].Due.Before(rs[j].Due) })
	return rs, nil
}

type eventSource interface {
	Today(ctx context.Context) ([]Event, error)
	Reminders(ctx context.Context) ([]Reminder, error)
}

// hybrid reads events with EventKit (falling back to scripting Calendar if the helper cannot be built)
// and Notes with scripting.
type hybrid struct {
	ek  eventSource
	osa Provider
}

func newHybrid(ek eventSource, osa Provider) hybrid { return hybrid{ek: ek, osa: osa} }

// NewDefault is the provider kiwi uses: binDir holds the compiled calendar helper.
func NewDefault(osaRun func(ctx context.Context, script string) (string, error), binDir string) Provider {
	return newHybrid(newEventKit(binDir, CompileWithSwiftc, RunHelper), NewOSAScript(osaRun))
}

func (h hybrid) Today(ctx context.Context) ([]Event, error) {
	ev, err := h.ek.Today(ctx)
	if errors.Is(err, ErrHelperUnavailable) {
		return h.osa.Today(ctx)
	}
	return ev, err
}

// Reminders has no scripting fallback: without the helper there is no fast, reliable way to read them.
func (h hybrid) Reminders(ctx context.Context) ([]Reminder, error) { return h.ek.Reminders(ctx) }

func (h hybrid) OpenNote(ctx context.Context, id string) error {
	if na, ok := h.osa.(NoteActions); ok {
		return na.OpenNote(ctx, id)
	}
	return errors.New("cannot open notes")
}

func (h hybrid) CreateNote(ctx context.Context, title string) (string, error) {
	if na, ok := h.osa.(NoteActions); ok {
		return na.CreateNote(ctx, title)
	}
	return "", errors.New("cannot create notes")
}

func (h hybrid) CreateNotesFolder(ctx context.Context) error {
	if na, ok := h.osa.(NoteActions); ok {
		return na.CreateNotesFolder(ctx)
	}
	return errors.New("cannot create the folder")
}

func (h hybrid) Notes(ctx context.Context) ([]Note, error) { return h.osa.Notes(ctx) }
