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
	m.screen, m.form = ScreenCreate, &createForm{name: "main-agent", branch: "main", chain: []string{"claude"}, idx: fieldCreate}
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
	if err := DeleteAgent(d, d.Config.Agents[0].Project, "docs", false); !errors.Is(err, worktree.ErrDirty) {
		t.Fatalf("err = %v", err)
	}
	if len(d.Config.Agents) != 1 {
		t.Fatal("agent removed despite refusal")
	}
	if err := DeleteAgent(d, d.Config.Agents[0].Project, "docs", true); err != nil {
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

func formModel(t *testing.T) (Model, Deps) {
	t.Helper()
	d := lifecycleDeps(t)
	m := New(d).(Model)
	next, _ := m.Update(runes("n"))
	return next.(Model), d
}

func TestFormShowsCursorAndPlaceholders(t *testing.T) {
	m, _ := formModel(t)
	v := m.View()
	for _, want := range []string{"█", "same as name", "Name", "Branch", "Setup", "Model order", "[ Create ]", "[ Cancel ]"} {
		if !strings.Contains(v, want) {
			t.Errorf("form missing %q:\n%s", want, v)
		}
	}
}

func TestFormTypingAndTabMovesBetweenFields(t *testing.T) {
	m, _ := formModel(t)
	m = key(m, runes("docs"))
	m = key(m, tea.KeyMsg{Type: tea.KeyTab})
	m = key(m, runes("docs-work"))
	m = key(m, tea.KeyMsg{Type: tea.KeyBackspace})
	if m.form.name != "docs" || m.form.branch != "docs-wor" || m.form.idx != fieldBranch {
		t.Fatalf("form = %+v", m.form)
	}
}

func TestFormRequiresAName(t *testing.T) {
	m, d := formModel(t)
	m.form.idx = fieldCreate
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), "Name is required") || len(d.Config.Agents) != 0 {
		t.Fatalf("view:\n%s\nagents=%v", m.View(), d.Config.Agents)
	}
}

func TestFormRejectsANameWithSpaces(t *testing.T) {
	m, d := formModel(t)
	m = key(m, runes("my docs"))
	m.form.idx = fieldCreate
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), "letters, digits") || len(d.Config.Agents) != 0 {
		t.Fatalf("view:\n%s", m.View())
	}
}

func TestFormChainOrderFollowsSelectionOrder(t *testing.T) {
	m, d := formModel(t)
	m = key(m, runes("docs"))
	m.form.idx = fieldChain
	// the default selection is claude, codex, gemini; clear it, then pick gemini first and claude second
	m.form.chain = nil
	for _, k := range []tea.KeyMsg{{Type: tea.KeyRight}, {Type: tea.KeyRight}, {Type: tea.KeySpace}, {Type: tea.KeyLeft}, {Type: tea.KeyLeft}, {Type: tea.KeySpace}} {
		m = key(m, k)
	}
	if got := strings.Join(m.form.chain, ","); got != "gemini,claude" {
		t.Fatalf("chain = %s", got)
	}
	m.form.idx = fieldCreate
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(d.Config.Agents) != 1 || strings.Join(d.Config.Agents[0].Chain, ",") != "gemini,claude" {
		t.Fatalf("agents = %+v\nview:\n%s", d.Config.Agents, m.View())
	}
	if m.screen != ScreenHome {
		t.Fatalf("screen = %v", m.screen)
	}
}

func TestFormRequiresAtLeastOneTool(t *testing.T) {
	m, d := formModel(t)
	m = key(m, runes("docs"))
	m.form.chain = nil
	m.form.idx = fieldCreate
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), "at least one tool") || len(d.Config.Agents) != 0 {
		t.Fatalf("view:\n%s", m.View())
	}
}

func TestFormMouseFocusesFieldAndCancelReturnsHome(t *testing.T) {
	m, _ := formModel(t)
	m = clickIn(m, 5, formFieldTop+formFieldStride*fieldBranch+1)
	if m.form.idx != fieldBranch {
		t.Fatalf("idx = %d", m.form.idx)
	}
	m = clickIn(m, 14, formButtonsRow)
	if m.screen != ScreenHome || m.form != nil {
		t.Fatalf("screen=%v form=%v", m.screen, m.form)
	}
}

func TestFormVimKeysWorkOutsideTextFieldsAndQCancels(t *testing.T) {
	m, _ := formModel(t)
	// in a text field the letters are just text
	m = key(m, runes("jkq"))
	if m.form.name != "jkq" || m.form.idx != fieldName || m.screen != ScreenCreate {
		t.Fatalf("name=%q idx=%d screen=%v", m.form.name, m.form.idx, m.screen)
	}
	m.form.idx = fieldChain
	m = key(m, runes("l"))
	m = key(m, runes("l"))
	if m.form.chainCur != 2 {
		t.Fatalf("chainCur after l l = %d", m.form.chainCur)
	}
	m = key(m, runes("h"))
	if m.form.chainCur != 1 {
		t.Fatalf("chainCur after h = %d", m.form.chainCur)
	}
	m = key(m, runes("j"))
	if m.form.idx != fieldCreate {
		t.Fatalf("j should move to the next field, idx = %d", m.form.idx)
	}
	m = key(m, runes("l"))
	if m.form.idx != fieldCancel {
		t.Fatalf("l on the buttons should move right, idx = %d", m.form.idx)
	}
	m = key(m, runes("k"))
	m = key(m, runes("k"))
	if m.form.idx != fieldChain {
		t.Fatalf("k k should move back two fields to the chooser, idx = %d", m.form.idx)
	}
	m = key(m, runes("q"))
	if m.screen != ScreenHome || m.form != nil {
		t.Fatalf("q did not cancel: screen=%v", m.screen)
	}
}
