package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"kiwi/internal/config"
	"kiwi/internal/detect"
)

// fakeTools puts executable shell scripts named after the tools first on PATH.
func fakeTools(t *testing.T, scripts map[string]string) {
	t.Helper()
	bin := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH")) // codex stays missing unless scripted
}

func gitRepo(t *testing.T) string {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("one\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "i")
	return dir
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 60; i++ {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func screenHas(p *Pane, s string) bool {
	return strings.Contains(strings.Join(p.PlainLines(), "\n"), s)
}

func agentFor(dir string, chain ...string) config.Agent {
	return config.Agent{Name: "docs", Branch: "docs", WorktreePath: dir, Chain: chain}
}

func TestNewSessionStartsInAgentWorktree(t *testing.T) {
	fakeTools(t, map[string]string{"claude": "pwd; echo port=$KIWI_PORT_BASE; cat"})
	dir := gitRepo(t)
	m := NewManager()
	defer m.StopAll()
	a := agentFor(dir, "claude")
	a.Index = 2
	p, err := m.NewSession(a, "", 20, 240) // wide: temp paths are long
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "pwd output", func() bool { return screenHas(p, dir) && screenHas(p, "port=8200") })
	if m.Count("docs") != 1 {
		t.Fatalf("count = %d", m.Count("docs"))
	}
}

func TestMissingToolInChainSkippedWithNote(t *testing.T) {
	fakeTools(t, map[string]string{"claude": "cat"})
	m := NewManager()
	defer m.StopAll()
	p, err := m.NewSession(agentFor(gitRepo(t), "codex", "claude"), "", 20, 80)
	if err != nil {
		t.Fatal(err)
	}
	if p.Tool() != "claude" || !strings.Contains(p.Note(), "codex") || !strings.Contains(p.Note(), "skipped") {
		t.Fatalf("tool=%s note=%q", p.Tool(), p.Note())
	}
}

func TestKeysForwardedToFocusedPane(t *testing.T) {
	fakeTools(t, map[string]string{"claude": "cat"})
	mgr := NewManager()
	defer mgr.StopAll()
	a := agentFor(gitRepo(t), "claude")
	cfg := &config.Config{Agents: []config.Agent{a}}
	p, _ := mgr.NewSession(a, "", 20, 80)
	m := New(Deps{Config: cfg, Sessions: mgr}).(Model)
	m.screen, m.current, m.openPane = ScreenSession, "docs", p
	for _, k := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("hi")}, {Type: tea.KeyEnter}} {
		next, _ := m.Update(k)
		m = next.(Model)
	}
	waitFor(t, "echoed input", func() bool { return screenHas(p, "hi") })
}

func TestResizeReflowsPanesWithoutPanicAtTinySizes(t *testing.T) {
	fakeTools(t, map[string]string{"claude": "cat"})
	mgr := NewManager()
	defer mgr.StopAll()
	a := agentFor(gitRepo(t), "claude")
	p, _ := mgr.NewSession(a, "", 20, 80)
	mgr.NewSession(a, "", 20, 80)
	m := New(Deps{Config: &config.Config{Agents: []config.Agent{a}}, Sessions: mgr}).(Model)
	for _, screen := range []Screen{ScreenAgent, ScreenSession} {
		m.screen, m.current, m.openPane = screen, "docs", p
		for _, sz := range [][2]int{{10, 4}, {1, 1}, {0, 0}, {500, 200}, {80, 24}} {
			next, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			m = next.(Model)
			_ = m.View()
		}
	}
}

func TestQuotaHitStartsNextToolWithHandoffPrompt(t *testing.T) {
	fakeTools(t, map[string]string{
		"claude": `echo "  ⎿  Usage limit reached ∙ resets 3pm"; sleep 60`,
		"gemini": `printf '%s' "$1" > "$PWD/gemini_prompt.txt"; sleep 60`,
	})
	dir := gitRepo(t)
	os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("two\n"), 0o644)
	m := NewManager()
	defer m.StopAll()
	m.SetAutoFailover("docs", true)
	p, _ := m.NewSession(agentFor(dir, "claude", "codex", "gemini"), "finish the docs", 20, 80)
	waitFor(t, "quota screen", func() bool { return screenHas(p, "Usage limit reached") })
	m.Poll()
	waitFor(t, "gemini prompt file", func() bool { _, err := os.Stat(filepath.Join(dir, "gemini_prompt.txt")); return err == nil })
	b, _ := os.ReadFile(filepath.Join(dir, "gemini_prompt.txt"))
	for _, want := range []string{"finish the docs", "tracked.txt", "+two", "Usage limit reached"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("handoff prompt missing %q:\n%s", want, b)
		}
	}
	if p.Tool() != "gemini" || !strings.Contains(p.Note(), "claude → gemini") {
		t.Fatalf("tool=%s note=%q", p.Tool(), p.Note())
	}
}

func TestFailoverAsksOnceThenRemembers(t *testing.T) {
	fakeTools(t, map[string]string{
		"claude": `echo "  ⎿  Usage limit reached ∙ resets 3pm"; sleep 60`,
		"gemini": `echo gemini-up; sleep 60`,
	})
	dir := gitRepo(t)
	m := NewManager()
	defer m.StopAll()
	a := agentFor(dir, "claude", "gemini")
	p1, _ := m.NewSession(a, "", 20, 80)
	waitFor(t, "quota", func() bool { return screenHas(p1, "Usage limit reached") })
	m.Poll()
	if !p1.Pending() || p1.Tool() != "claude" {
		t.Fatalf("expected a pending approval, got tool=%s pending=%v", p1.Tool(), p1.Pending())
	}
	m.Confirm("docs")
	waitFor(t, "switch", func() bool { return p1.Tool() == "gemini" })
	p2, _ := m.NewSession(a, "", 20, 80)
	waitFor(t, "quota 2", func() bool { return screenHas(p2, "Usage limit reached") })
	m.Poll()
	waitFor(t, "auto switch", func() bool { return p2.Tool() == "gemini" })
	if p2.Pending() {
		t.Fatal("second hit asked again")
	}
}

func TestOverlapWarningShown(t *testing.T) {
	fakeTools(t, map[string]string{"claude": "cat"})
	dir := gitRepo(t)
	mgr := NewManager()
	defer mgr.StopAll()
	a := agentFor(dir, "claude")
	mgr.NewSession(a, "", 20, 80)
	mgr.NewSession(a, "", 20, 80)
	mgr.Poll() // baseline
	os.WriteFile(filepath.Join(dir, "shared.go"), []byte("x"), 0o644)
	mgr.Poll()
	m := New(Deps{Config: &config.Config{Agents: []config.Agent{a}}, Sessions: mgr}).(Model)
	m.screen, m.current = ScreenAgent, "docs"
	v := m.View()
	if !strings.Contains(v, "overlap") || !strings.Contains(v, "shared.go") {
		t.Fatalf("no overlap warning:\n%s", v)
	}
	if mgr.Status("docs") != detect.Working {
		t.Fatalf("status = %v", mgr.Status("docs"))
	}
}

func TestExitedSessionIsNotCountedAsRunning(t *testing.T) {
	fakeTools(t, map[string]string{"claude": "echo done"})
	d := lifecycleDeps(t)
	a := agentFor(d.Repo, "claude")
	d.Config.Agents = []config.Agent{a}
	mgr := d.Sessions.(*Manager)
	p, err := mgr.NewSession(a, "", 20, 80)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "session to exit", func() bool { return p.Exited() })
	if mgr.Total() != 0 || mgr.Count("docs") != 0 {
		t.Fatalf("total=%d count=%d, want 0 live sessions", mgr.Total(), mgr.Count("docs"))
	}
	m := New(d).(Model)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("quit asked for confirmation with no live sessions")
	}
	m.screen, m.current = ScreenAgent, "docs"
	if v := m.View(); !strings.Contains(v, "exited") {
		t.Fatalf("pane does not say it exited:\n%s", v)
	}
}
