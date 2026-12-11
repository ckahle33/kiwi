package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	tea "github.com/charmbracelet/bubbletea"

	"kiwi/internal/config"
	"kiwi/internal/pim"
)

type shellProvider struct {
	*notesProvider
}

func (shellProvider) Reminders(context.Context) ([]pim.Reminder, error) {
	return []pim.Reminder{{Title: "Order the thing", Due: midnight(3)}}, nil
}

// shellModel is a model sitting in a full-screen session of the "docs" agent, with two agents,
// calendar, reminders and notes all available.
func shellModel(t *testing.T, width int, script string, sessions int) (Model, *notesProvider, []*Pane) {
	t.Helper()
	fakeTools(t, map[string]string{"claude": script})
	d := lifecycleDeps(t)
	docs := agentFor(d.Repo, "claude")
	deploy := config.Agent{Name: "deploy", WorktreePath: d.Repo, Chain: []string{"claude"}, Index: 1}
	d.Config.Agents = []config.Agent{docs, deploy}
	np := &notesProvider{}
	cache := pim.NewCache(shellProvider{np}, 0)
	cache.Refresh(context.Background())
	d.PIM = cache
	mgr := d.Sessions.(*Manager)
	t.Cleanup(mgr.StopAll)
	var panes []*Pane
	for i := 0; i < sessions; i++ {
		p, err := mgr.NewSession(docs, []string{"tidy the docs", "fix the build"}[i%2], 20, 80)
		if err != nil {
			t.Fatal(err)
		}
		panes = append(panes, p)
	}
	m := New(d).(Model)
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	m = next.(Model)
	m.screen, m.current, m.openPane = ScreenSession, "docs", panes[0]
	m.fitOpenPane()
	return m, np, panes
}

func TestSessionScreenKeepsAgentsRemindersCalendarAndNotesVisible(t *testing.T) {
	m, _, panes := shellModel(t, 140, "echo hello-from-session; cat", 2)
	waitFor(t, "session output", func() bool { return screenHas(panes[0], "hello-from-session") })
	v := m.View()
	for _, want := range []string{
		"Agents", "docs", "deploy", "tidy the docs", "fix the build", // agents, and the current agent's sessions
		"Today", "Creator call", "Reminders", "Order the thing", "Notes", "workbench ideas", // calendar, todos, notes
		"hello-from-session", // the session itself
	} {
		if !strings.Contains(v, want) {
			t.Errorf("session screen missing %q:\n%s", want, v)
		}
	}
	for i, l := range strings.Split(v, "\n") {
		if lipgloss.Width(l) != 140 {
			t.Fatalf("line %d is %d columns wide, want 140: %q", i, lipgloss.Width(l), l)
		}
	}
}

func TestSessionIsSizedToTheCenterColumn(t *testing.T) {
	m, _, panes := shellModel(t, 140, "stty size; cat", 1)
	_, centerW, _ := m.layout()
	if centerW >= 140 || centerW < 60 {
		t.Fatalf("centerW = %d", centerW)
	}
	// rows: window height 30 minus the tab row, the status bar, the box border (2), the title and hint lines (2)
	waitFor(t, "size report", func() bool { return screenHas(panes[0], "24 "+itoa(centerW-2)) })
}

func itoa(n int) string { return fmt.Sprint(n) }

func TestSidebarsCollapseOnNarrowWindows(t *testing.T) {
	cases := []struct {
		width               int
		wantLeft, wantRight bool
		wantCenterAtLeast   int
	}{
		{160, true, true, 80}, {110, true, true, 50}, {90, true, false, 60}, {70, false, false, 70},
	}
	for _, c := range cases {
		m, _, panes := shellModel(t, c.width, "echo hello-from-session; cat", 1)
		waitFor(t, "output", func() bool { return screenHas(panes[0], "hello-from-session") })
		left, center, right := m.layout()
		if (left > 0) != c.wantLeft || (right > 0) != c.wantRight || center < c.wantCenterAtLeast || left+center+right != c.width {
			t.Errorf("width %d: layout = %d/%d/%d", c.width, left, center, right)
		}
		v := m.View()
		if strings.Contains(v, "Reminders") != c.wantRight || strings.Contains(v, "deploy") != c.wantLeft || !strings.Contains(v, "hello-from-session") {
			t.Errorf("width %d: wrong panels shown:\n%s", c.width, v)
		}
	}
}

// rowOf finds the screen row containing text.
func rowOf(t *testing.T, v, text string) int {
	t.Helper()
	for i, l := range strings.Split(v, "\n") {
		if strings.Contains(l, text) {
			return i
		}
	}
	t.Fatalf("%q not on screen:\n%s", text, v)
	return -1
}

func TestClickingAnAgentInTheSidebarOpensItsPrompt(t *testing.T) {
	m, _, _ := shellModel(t, 140, "cat", 1)
	m = click(m, 5, rowOf(t, m.View(), "deploy"))
	if m.screen != ScreenAgent || m.current != "deploy" || !m.asking || m.openPane != nil {
		t.Fatalf("screen=%v current=%q asking=%v", m.screen, m.current, m.asking)
	}
}

func TestClickingASessionInTheSidebarSwitchesToIt(t *testing.T) {
	m, _, panes := shellModel(t, 140, "cat", 2)
	m = click(m, 6, rowOf(t, m.View(), "fix the build"))
	if m.screen != ScreenSession || m.openPane != panes[1] {
		t.Fatalf("screen=%v pane=%v", m.screen, m.openPane)
	}
	if !strings.Contains(m.View(), "fix the build · docs/s") {
		t.Fatalf("header should now show the second session:\n%s", m.View())
	}
}

func TestClickingANoteInTheSidebarOpensItInNotes(t *testing.T) {
	m, np, _ := shellModel(t, 140, "cat", 1)
	next, cmd := m.Update(tea.MouseMsg{X: 130, Y: rowOf(t, m.View(), "creator list"), Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	runCmd(next.(Model), cmd)
	if len(np.opened) != 1 || np.opened[0] != "id-2" {
		t.Fatalf("opened = %v", np.opened)
	}
}

func TestKeysInASessionStillGoToTheSessionIncludingTab(t *testing.T) {
	m, _, panes := shellModel(t, 140, "cat -t", 1) // -t prints a tab as ^I
	m = key(m, tea.KeyMsg{Type: tea.KeyTab})
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	waitFor(t, "tab byte reaching the session", func() bool { return screenHas(panes[0], "^I") })
	if m.screen != ScreenSession {
		t.Fatalf("screen = %v", m.screen)
	}
}

func TestTabOnHomeMovesFocusToTheNotesBoxAndExplainsAMissingFolder(t *testing.T) {
	p := &notesProvider{missing: true}
	m := newModel(t, p)
	m = key(m, tabKey)
	v := m.View()
	if m.focus != FocusRight || !strings.Contains(v, "Press c") || len(thickCols(v)) != 1 {
		t.Fatalf("focus=%v thick=%v:\n%s", m.focus, thickCols(v), v)
	}
}
