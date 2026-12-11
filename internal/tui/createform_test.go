package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"kiwi/internal/config"
	"kiwi/internal/worktree"
)

func lifecycleDeps(t *testing.T) Deps {
	t.Helper()
	repo := gitRepo(t)
	cfgPath := filepath.Join(t.TempDir(), "agents.json")
	return Deps{Config: &config.Config{}, ConfigPath: cfgPath, Repo: repo, WorktreeRoot: filepath.Join(t.TempDir(), "wt"), Sessions: NewManager()}
}

func TestCreateAgentMakesWorktreeRunsSetupSavesConfig(t *testing.T) {
	d := lifecycleDeps(t)
	err := CreateAgent(d, NewAgent{Name: "docs", Branch: "docs", Setup: []string{"echo $KIWI_PORT_BASE > setup.txt"}, Chain: []string{"claude", "gemini"}})
	if err != nil {
		t.Fatal(err)
	}
	a := d.Config.Agents[0]
	b, _ := os.ReadFile(filepath.Join(a.WorktreePath, "setup.txt"))
	if strings.TrimSpace(string(b)) != "8000" {
		t.Fatalf("setup output = %q", b)
	}
	saved, err := config.Load(d.ConfigPath)
	if err != nil || len(saved.Agents) != 1 || saved.Agents[0].Name != "docs" || saved.Agents[0].Chain[1] != "gemini" {
		t.Fatalf("saved = %+v err=%v", saved, err)
	}
}

func TestCreateAgentBranchInUseShowsError(t *testing.T) {
	d := lifecycleDeps(t)
	err := CreateAgent(d, NewAgent{Name: "main-agent", Branch: "main", Chain: []string{"claude"}})
	if !errors.Is(err, worktree.ErrBranchInUse) {
		t.Fatalf("err = %v", err)
	}
	if len(d.Config.Agents) != 0 {
		t.Fatal("agent saved despite failure")
	}
	if _, statErr := os.Stat(d.ConfigPath); statErr == nil {
		t.Fatal("config written despite failure")
	}
	// and the form shows it
	m := New(d).(Model)
	m.screen, m.form = ScreenCreate, &createForm{vals: [4]string{"main-agent", "main", "", "claude"}, idx: 3}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if v := next.(Model).View(); !strings.Contains(v, "already checked out") {
		t.Fatalf("form did not show the error:\n%s", v)
	}
}

func TestDeleteDirtyAgentRefusesUnlessForced(t *testing.T) {
	d := lifecycleDeps(t)
	if err := CreateAgent(d, NewAgent{Name: "docs", Branch: "docs", Chain: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	wt := d.Config.Agents[0].WorktreePath
	os.WriteFile(filepath.Join(wt, "tracked.txt"), []byte("dirty"), 0o644)
	if err := DeleteAgent(d, "docs", false); !errors.Is(err, worktree.ErrDirty) {
		t.Fatalf("err = %v", err)
	}
	if len(d.Config.Agents) != 1 {
		t.Fatal("agent removed despite refusal")
	}
	if err := DeleteAgent(d, "docs", true); err != nil {
		t.Fatal(err)
	}
	if len(d.Config.Agents) != 0 {
		t.Fatal("agent still listed after forced delete")
	}
	if _, err := os.Stat(wt); err == nil {
		t.Fatal("worktree still on disk")
	}
}

func TestQuitWithRunningSessionsAsksFirst(t *testing.T) {
	fakeTools(t, map[string]string{"claude": "cat"})
	d := lifecycleDeps(t)
	a := agentFor(d.Repo, "claude")
	d.Config.Agents = []config.Agent{a}
	d.Sessions.(*Manager).NewSession(a, "", 20, 80)
	m := New(d).(Model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd != nil && cmd() == tea.Quit() {
		t.Fatal("quit without asking")
	}
	if v := next.(Model).View(); !strings.Contains(v, "running session") {
		t.Fatalf("no confirmation:\n%s", v)
	}
	_, cmd = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("confirming did not quit")
	}
	if d.Sessions.(*Manager).Count("docs") != 0 {
		t.Fatal("sessions not stopped on quit")
	}
}
