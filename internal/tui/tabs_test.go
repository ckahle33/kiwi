package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"kiwi/internal/config"
	"kiwi/internal/detect"
)

var (
	ctrlRight = tea.KeyMsg{Type: tea.KeyCtrlRight}
	ctrlLeft  = tea.KeyMsg{Type: tea.KeyCtrlLeft}
	ctrlT     = tea.KeyMsg{Type: tea.KeyCtrlT}
	ctrlW     = tea.KeyMsg{Type: tea.KeyCtrlW}
)

// twoProjects is a model with two project tabs: p1 (the repo kiwi started in) with agent "docs", and p2
// with agent "api". Tools are fake shells running script.
func twoProjects(t *testing.T, script string) (m Model, mgr *Manager, p1, p2 string) {
	t.Helper()
	fakeTools(t, map[string]string{"claude": script})
	d := lifecycleDeps(t)
	repo2 := gitRepo(t)
	m = New(d).(Model)
	p1 = m.tab
	p2 = d.Config.ProjectFor(repo2).Name
	d.Config.Agents = append(d.Config.Agents,
		config.Agent{Name: "docs", Project: p1, WorktreePath: d.Repo, Chain: []string{"claude"}},
		config.Agent{Name: "api", Project: p2, WorktreePath: repo2, Chain: []string{"claude"}, Index: 1})
	mgr = d.Sessions.(*Manager)
	t.Cleanup(mgr.StopAll)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	return next.(Model), mgr, p1, p2
}

func tabRow(m Model) string { return strings.Split(ansi.Strip(m.View()), "\n")[0] }

func agentNames(m Model) (out []string) {
	for _, a := range m.agents() {
		out = append(out, a.Name)
	}
	return out
}

func TestTabBarShowsEveryProjectAndANewTabButton(t *testing.T) {
	m, _, p1, p2 := twoProjects(t, "cat")
	row := tabRow(m)
	if !strings.Contains(row, p1) || !strings.Contains(row, p2) || !strings.Contains(row, "+") || strings.Index(row, p1) > strings.Index(row, p2) {
		t.Fatalf("tab row: %q", row)
	}
}

func TestCtrlRightShowsTheNextProjectsAgents(t *testing.T) {
	m, _, _, p2 := twoProjects(t, "cat")
	m = key(m, ctrlRight)
	if m.tab != p2 || strings.Join(agentNames(m), ",") != "api" || !strings.Contains(m.View(), "api") {
		t.Fatalf("tab=%q agents=%v:\n%s", m.tab, agentNames(m), m.View())
	}
	m = key(m, ctrlRight) // last tab: stays
	if m.tab != p2 {
		t.Fatalf("tab = %q", m.tab)
	}
}

func TestSwitchingBackReturnsToWhereYouWere(t *testing.T) {
	m, _, p1, _ := twoProjects(t, "cat")
	m = m.enterAgent("docs")
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc}) // prompt -> docs' session list
	m = key(m, ctrlRight)
	if m.screen != ScreenHome {
		t.Fatalf("a project opened for the first time should start at home: %v", m.screen)
	}
	m = key(m, ctrlLeft)
	if m.tab != p1 || m.screen != ScreenAgent || m.current != "docs" {
		t.Fatalf("tab=%q screen=%v current=%q", m.tab, m.screen, m.current)
	}
}

func TestClickingATabSwitchesToIt(t *testing.T) {
	m, _, _, p2 := twoProjects(t, "cat")
	row := tabRow(m)
	m = click(m, len([]rune(row[:strings.Index(row, p2)])), 0)
	if m.tab != p2 {
		t.Fatalf("tab = %q after clicking it in %q", m.tab, row)
	}
}

func TestCtrlTAddsAProjectFromAFolder(t *testing.T) {
	m, _, _, _ := twoProjects(t, "cat")
	repo3 := gitRepo(t)
	m = key(m, ctrlT)
	if !strings.Contains(statusRow(m.View()), "Project folder") {
		t.Fatalf("no prompt:\n%q", statusRow(m.View()))
	}
	m = key(m, runes(repo3))
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	p, ok := m.deps.Config.Project(m.tab)
	if !ok || len(m.visibleProjects()) != 3 || m.askProject {
		t.Fatalf("tab=%q projects=%v asking=%v", m.tab, m.deps.Config.Projects, m.askProject)
	}
	saved, _ := os.ReadFile(m.deps.ConfigPath)
	if !strings.Contains(string(saved), p.Name) {
		t.Fatalf("project not saved:\n%s", saved)
	}
}

func TestCtrlTRejectsAFolderThatIsNotARepository(t *testing.T) {
	m, _, p1, _ := twoProjects(t, "cat")
	m = key(m, ctrlT)
	m = key(m, runes(t.TempDir()))
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.visibleProjects()) != 2 || m.tab != p1 || !strings.Contains(statusRow(m.View()), "not a git repository") {
		t.Fatalf("projects=%v status=%q", m.deps.Config.Projects, statusRow(m.View()))
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.askProject {
		t.Fatal("esc should cancel the prompt")
	}
}

func TestCtrlWClosesATabStopsItsSessionsAndKeepsItsAgents(t *testing.T) {
	m, mgr, p1, p2 := twoProjects(t, "cat")
	api := m.deps.Config.AgentsIn(p2)[0]
	if _, err := mgr.NewSession(api, "", 20, 80); err != nil {
		t.Fatal(err)
	}
	if mgr.Count(api.Key()) != 1 || !strings.Contains(tabRow(m), p2+" ●") {
		t.Fatalf("session not filed under %q, or no badge: count=%d row=%q", api.Key(), mgr.Count(api.Key()), tabRow(m))
	}
	m = key(m, ctrlRight)
	m = key(m, ctrlW)
	if m.tab != p1 || len(m.visibleProjects()) != 1 || mgr.Count(api.Key()) != 0 || len(m.deps.Config.AgentsIn(p2)) != 1 {
		t.Fatalf("tab=%q visible=%v sessions=%d agents=%v", m.tab, m.visibleProjects(), mgr.Count(api.Key()), m.deps.Config.AgentsIn(p2))
	}
	m = key(m, ctrlW)
	if len(m.visibleProjects()) != 1 || !strings.Contains(m.View(), "last") {
		t.Fatalf("the last tab was closed or no reason given:\n%s", m.View())
	}
}

func TestCtrlArrowsInASessionSwitchTabsWithoutReachingIt(t *testing.T) {
	m, _, p1, p2 := twoProjects(t, "cat -v")
	m = m.enterAgent("docs")
	m = key(m, runes("hi"))
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter}) // starts a session, full screen
	p := m.openPane
	if p == nil {
		t.Fatal("no session")
	}
	m = key(m, ctrlRight)
	if m.tab != p2 {
		t.Fatalf("tab = %q", m.tab)
	}
	m = key(m, ctrlLeft)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	time.Sleep(300 * time.Millisecond)
	if m.tab != p1 || m.screen != ScreenSession || m.openPane != p || screenHas(p, "^[[1;5") {
		t.Fatalf("tab=%q screen=%v same pane=%v", m.tab, m.screen, m.openPane == p)
	}
}

func TestTabBadgeShowsWhenAnotherProjectNeedsYou(t *testing.T) {
	cfg := &config.Config{
		Projects: []config.Project{{Name: "alpha"}, {Name: "beta"}},
		Agents:   []config.Agent{{Name: "x", Project: "alpha"}, {Name: "y", Project: "beta"}},
	}
	sm := fakeSessions{counts: map[string]int{"beta/y": 1}, states: map[string]detect.State{"beta/y": detect.NeedsYou}}
	m := New(Deps{Config: cfg, ConfigPath: t.TempDir() + "/a.json", Sessions: sm}).(Model)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	row := tabRow(next.(Model))
	if !strings.Contains(row, "beta !") || strings.Contains(row, "alpha !") {
		t.Fatalf("tab row: %q", row)
	}
}

var (
	ctrlH = tea.KeyMsg{Type: tea.KeyCtrlH}
	ctrlL = tea.KeyMsg{Type: tea.KeyCtrlL}
)

func TestCtrlHAndCtrlLMoveBetweenProjectTabs(t *testing.T) {
	m, _, p1, p2 := twoProjects(t, "cat")
	for i, step := range []struct {
		press tea.KeyMsg
		want  string
	}{{ctrlL, p2}, {ctrlL, p2}, {ctrlH, p1}, {ctrlH, p1}} {
		if m = key(m, step.press); m.tab != step.want {
			t.Fatalf("step %d: tab = %q, want %q", i, m.tab, step.want)
		}
	}
}

func TestCtrlHAndCtrlLInASessionSwitchTabsWithoutReachingIt(t *testing.T) {
	m, _, p1, p2 := twoProjects(t, "cat -v")
	m = m.enterAgent("docs")
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	p := m.openPane
	if m = key(m, ctrlL); m.tab != p2 {
		t.Fatalf("tab = %q", m.tab)
	}
	m = key(m, ctrlH)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	time.Sleep(300 * time.Millisecond)
	if m.tab != p1 || m.openPane != p || screenHas(p, "^L") || screenHas(p, "^H") {
		t.Fatalf("tab=%q same pane=%v: ctrl+h/l reached the session or the session was not restored", m.tab, m.openPane == p)
	}
}
