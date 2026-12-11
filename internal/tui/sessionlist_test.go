package tui

import (
	"fmt"
	"os"
	"path/filepath"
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
	for _, want := range []string{ps[0].ID, ps[1].ID, "[close]"} {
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

func TestSessionScreenSizesTheSessionToItsColumn(t *testing.T) {
	m, _, ps := listModel(t, map[string]string{"claude": "stty size; cat"}, 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	_, centerW, _ := m.layout()
	waitFor(t, "centre-column size", func() bool { return screenHas(ps[0], "24 "+fmt.Sprint(centerW-2)) })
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
	x := closeColumn(m.sessionRow(1, m.centerInner()))
	m = clickIn(m, x+1, sessionRowTop+1)
	if got := mgr.Panes("docs"); len(got) != 1 || got[0] != ps[0] {
		t.Fatalf("panes = %v", got)
	}
	_ = m
}

func TestNewSessionAsksForAPromptThenStartsClaudeWithIt(t *testing.T) {
	m, mgr, _ := listModel(t, map[string]string{"claude": `printf '%s' "$1" > "$PWD/first.txt"; cat`}, 0)
	if !strings.Contains(m.View(), "No sessions yet") {
		t.Fatalf("empty state missing:\n%s", m.View())
	}
	m = key(m, runes("n"))
	if mgr.Count("docs") != 0 || !strings.Contains(m.View(), "What should this session work on?") || !strings.Contains(m.View(), "█") {
		t.Fatalf("expected a prompt, not a session yet (count=%d):\n%s", mgr.Count("docs"), m.View())
	}
	m = key(m, runes("write the docs"))
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if mgr.Count("docs") != 1 {
		t.Fatalf("count = %d", mgr.Count("docs"))
	}
	if m.screen != ScreenSession || m.openPane == nil {
		t.Fatalf("answering the prompt should open the new session full screen: screen=%v", m.screen)
	}
	if v := m.View(); !strings.Contains(v, "write the docs · docs/s") || strings.Contains(v, "What should this session work on?") {
		t.Fatalf("full-screen header should lead with the title:\n%s", v)
	}
	dir := m.deps.Repo // the agent's worktree in this test
	waitFor(t, "first input reaching claude", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "first.txt"))
		return string(b) == "write the docs"
	})
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if v := m.View(); m.screen != ScreenAgent || !strings.Contains(v, "write the docs") {
		t.Fatalf("esc should return to the list, which shows the title: screen=%v\n%s", m.screen, v)
	}
}

func TestNewSessionPromptEscCancelsWithoutLeavingTheAgent(t *testing.T) {
	m, mgr, _ := listModel(t, map[string]string{"claude": "cat"}, 0)
	m = key(m, runes("n"))
	m = key(m, runes("never mind"))
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != ScreenAgent || mgr.Count("docs") != 0 || strings.Contains(m.View(), "What should this session work on?") {
		t.Fatalf("screen=%v count=%d", m.screen, mgr.Count("docs"))
	}
}

func TestNewSessionEmptyPromptStartsClaudeWithNoArguments(t *testing.T) {
	m, mgr, _ := listModel(t, map[string]string{"claude": `echo args=$#; cat`}, 0)
	m = key(m, runes("n"))
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if mgr.Count("docs") != 1 {
		t.Fatalf("count = %d", mgr.Count("docs"))
	}
	waitFor(t, "no-arg start", func() bool { return screenHas(mgr.Panes("docs")[0], "args=0") })
	if !strings.Contains(m.View(), "untitled") {
		t.Fatalf("empty prompt should show as untitled:\n%s", m.View())
	}
}

func TestPromptTypingDoesNotTriggerListCommands(t *testing.T) {
	m, mgr, _ := listModel(t, map[string]string{"claude": "cat"}, 1)
	m = key(m, runes("n"))
	for _, r := range "xsyn j" { // all of these are list shortcuts
		if r == ' ' {
			m = key(m, tea.KeyMsg{Type: tea.KeySpace})
		} else {
			m = key(m, runes(string(r)))
		}
	}
	if mgr.Count("docs") != 1 || !strings.Contains(m.View(), "xsyn j") {
		t.Fatalf("shortcuts fired while typing (count=%d):\n%s", mgr.Count("docs"), m.View())
	}
}

func TestClickingNewSessionOpensThePrompt(t *testing.T) {
	m, _, _ := listModel(t, map[string]string{"claude": "cat"}, 0)
	m = clickIn(m, 12, 0) // the [+ New session] button on the list's first row
	if !strings.Contains(m.View(), "What should this session work on?") {
		t.Fatalf("no prompt after clicking the button:\n%s", m.View())
	}
}

func TestVimKeysMoveTheSessionListAndQGoesBack(t *testing.T) {
	m, _, ps := listModel(t, map[string]string{"claude": "cat"}, 3)
	m = key(m, runes("j"))
	m = key(m, runes("j"))
	if m.selected() != ps[2] {
		t.Fatalf("after j j: selected = %v", m.selected().ID)
	}
	m = key(m, runes("k"))
	if m.selected() != ps[1] {
		t.Fatalf("after k: selected = %v", m.selected().ID)
	}
	m = key(m, runes("q"))
	if m.screen != ScreenHome {
		t.Fatalf("q from the list: screen = %v", m.screen)
	}
}

func TestVimKeysMoveTheHomeCursorAndQQuitsWhenNothingRuns(t *testing.T) {
	m := newModel(t, okProvider{})
	m = key(m, runes("j"))
	m = key(m, runes("j"))
	if m.cursor != 2 {
		t.Fatalf("cursor = %d", m.cursor)
	}
	m = key(m, runes("k"))
	if m.cursor != 1 {
		t.Fatalf("cursor = %d", m.cursor)
	}
	if _, cmd := m.Update(runes("q")); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("q on home did not quit")
	}
}

func TestQInAFullScreenSessionIsTypedNotBack(t *testing.T) {
	m, _, ps := listModel(t, map[string]string{"claude": "cat"}, 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	for _, r := range "jkq" {
		m = key(m, runes(string(r)))
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	waitFor(t, "typed letters reaching the session", func() bool { return screenHas(ps[0], "jkq") })
	if m.screen != ScreenSession {
		t.Fatalf("q left the session: %v", m.screen)
	}
}

func TestEnteringAnAgentFromHomeOpensThePromptAndEnterStartsTheSession(t *testing.T) {
	fakeTools(t, map[string]string{"claude": `printf '%s' "$1" > "$PWD/first.txt"; cat`})
	d := lifecycleDeps(t)
	a := agentFor(d.Repo, "claude")
	d.Config.Agents = []config.Agent{a}
	mgr := d.Sessions.(*Manager)
	defer mgr.StopAll()
	m := New(d).(Model)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter}) // enter the highlighted agent from home
	if m.screen != ScreenAgent || !m.asking || !strings.Contains(m.View(), "What should this session work on?") {
		t.Fatalf("expected the prompt: screen=%v asking=%v\n%s", m.screen, m.asking, m.View())
	}
	m = key(m, runes("tidy the docs"))
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != ScreenSession || mgr.Count("docs") != 1 {
		t.Fatalf("screen=%v count=%d", m.screen, mgr.Count("docs"))
	}
	waitFor(t, "first input", func() bool {
		b, _ := os.ReadFile(filepath.Join(d.Repo, "first.txt"))
		return string(b) == "tidy the docs"
	})
}

func TestEscFromTheFirstPromptShowsExistingSessions(t *testing.T) {
	m, mgr, ps := listModel(t, map[string]string{"claude": "cat"}, 2)
	m.screen, m.asking = ScreenHome, false
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !m.asking {
		t.Fatal("no prompt on entering an agent that already has sessions")
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	v := m.View()
	if m.screen != ScreenAgent || mgr.Count("docs") != 2 || !strings.Contains(v, ps[0].ID) || !strings.Contains(v, ps[1].ID) {
		t.Fatalf("existing sessions not listed:\n%s", v)
	}
}
