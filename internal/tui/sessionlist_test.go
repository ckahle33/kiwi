package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"kiwi/internal/config"
)

func listModel(t *testing.T, tools map[string]string, panes int) (Model, *Manager, []*Pane) {
	t.Helper()
	fakeTools(t, tools)
	d := lifecycleDeps(t)
	a := agentFor(d.Repo, "claude")
	d.Config.Agents = []config.Agent{a}
	mgr := d.Sessions.(*Manager)
	t.Cleanup(mgr.StopAll)
	var ps []*Pane
	for i := 0; i < panes; i++ {
		p, err := mgr.NewSession(a, "", 20, 80)
		if err != nil {
			t.Fatal(err)
		}
		ps = append(ps, p)
	}
	m := New(d).(Model)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	m.screen, m.current = ScreenAgent, "docs"
	return m, mgr, ps
}

func key(m Model, k tea.KeyMsg) Model { next, _ := m.Update(k); return next.(Model) }
func runes(s string) tea.KeyMsg       { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func TestAgentViewListsSessionsAndEnterOpensFullScreen(t *testing.T) {
	m, _, ps := listModel(t, map[string]string{"claude": "cat"}, 2)
	v := m.View()
	for _, want := range []string{ps[0].ID, ps[1].ID, "claude"} {
		if !strings.Contains(v, want) {
			t.Errorf("list missing %q:\n%s", want, v)
		}
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyDown})
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != ScreenSession || m.openPane != ps[1] {
		t.Fatalf("screen=%v pane=%v", m.screen, m.openPane)
	}
}

func TestEscStepsBackThroughScreens(t *testing.T) {
	m, _, _ := listModel(t, map[string]string{"claude": "cat"}, 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != ScreenAgent {
		t.Fatalf("after esc from session: %v", m.screen)
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != ScreenHome {
		t.Fatalf("after esc from list: %v", m.screen)
	}
}

func TestSessionScreenSizesTheSessionToTheWholeWindow(t *testing.T) {
	m, _, ps := listModel(t, map[string]string{"claude": "stty size; cat"}, 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	waitFor(t, "full-window size", func() bool { return screenHas(ps[0], "28 100") })
	_ = m
}

func TestCtrlEForwardsLiteralEsc(t *testing.T) {
	// `cat -v` shows an Escape byte as ^[
	m, _, ps := listModel(t, map[string]string{"claude": "cat -v"}, 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlE})
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	waitFor(t, "escape byte reaching the session", func() bool { return screenHas(ps[0], "^[") })
	if m.screen != ScreenSession {
		t.Fatalf("ctrl+e left the session screen: %v", m.screen)
	}
}

func TestSessionScreenDrawsCursor(t *testing.T) {
	m, _, ps := listModel(t, map[string]string{"claude": "printf abc; cat"}, 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	waitFor(t, "output", func() bool { return screenHas(ps[0], "abc") })
	if !strings.Contains(m.View(), "\x1b[7m") {
		t.Fatalf("no cursor drawn:\n%q", m.View())
	}
}

func TestCloseSessionRemovesItAndStopsTheProcess(t *testing.T) {
	m, mgr, ps := listModel(t, map[string]string{"claude": "cat"}, 2)
	m = key(m, runes("x")) // closes the highlighted (first) session
	if got := mgr.Panes("docs"); len(got) != 1 || got[0] != ps[1] {
		t.Fatalf("panes after close = %v", got)
	}
	done := make(chan struct{})
	go func() { ps[0].sess.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("closed session's process is still running")
	}
	if strings.Contains(m.View(), ps[0].ID) {
		t.Fatalf("closed session still listed:\n%s", m.View())
	}
}

func TestClickCloseOnARowClosesThatSession(t *testing.T) {
	m, mgr, ps := listModel(t, map[string]string{"claude": "cat"}, 2)
	x := strings.Index(m.sessionRow(1), "[close]")
	m = click(m, x+1, sessionRowTop+1)
	if got := mgr.Panes("docs"); len(got) != 1 || got[0] != ps[0] {
		t.Fatalf("panes = %v", got)
	}
	_ = m
}

func TestNewSessionKeyAddsAListedSession(t *testing.T) {
	m, mgr, _ := listModel(t, map[string]string{"claude": "cat"}, 0)
	if !strings.Contains(m.View(), "No sessions yet") {
		t.Fatalf("empty state missing:\n%s", m.View())
	}
	m = key(m, runes("n"))
	if mgr.Count("docs") != 1 || !strings.Contains(m.View(), "docs/s") {
		t.Fatalf("count=%d\n%s", mgr.Count("docs"), m.View())
	}
}
