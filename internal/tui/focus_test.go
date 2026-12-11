package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var tabKey = tea.KeyMsg{Type: tea.KeyTab}

// thickCols returns the display columns of thick top-left corners on the first screen row: one per box
// that has focus (only the focused box is drawn with a thick border).
func thickCols(view string) []int {
	var cols []int
	x := 0
	for _, r := range strings.Split(ansi.Strip(view), "\n")[1] { // row 0 is the project tabs
		if r == '┏' {
			cols = append(cols, x)
		}
		x++
	}
	return cols
}

func statusRow(view string) string {
	lines := strings.Split(ansi.Strip(view), "\n")
	return lines[len(lines)-1]
}

func TestTabMovesAThickBorderBetweenTheThreeAreas(t *testing.T) {
	m, _, _ := shellModel(t, 140, "cat", 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc}) // back to the agent's session list, focus in the middle
	left, center, _ := m.layout()
	steps := []struct {
		name  string
		focus Focus
		col   int
	}{
		{"start", FocusCenter, left},
		{"tab", FocusRight, left + center},
		{"tab", FocusLeft, 0},
		{"tab", FocusCenter, left},
	}
	for i, s := range steps {
		if i > 0 {
			m = key(m, tabKey)
		}
		if cols := thickCols(m.View()); m.focus != s.focus || len(cols) != 1 || cols[0] != s.col {
			t.Fatalf("step %d (%s): focus=%v thick corners at %v, want focus %v at column %d\n%s", i, s.name, m.focus, cols, s.focus, s.col, m.View())
		}
	}
}

func TestInASessionTabGoesToTheSessionAndCtrlBracketMovesFocus(t *testing.T) {
	m, np, panes := shellModel(t, 140, "cat -t", 1)
	m = key(m, tabKey)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter}) // the terminal echoes a line once it is complete
	waitFor(t, "tab reaching the session", func() bool { return screenHas(panes[0], "^I") })
	if m.focus != FocusCenter {
		t.Fatalf("focus = %v", m.focus)
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	if m.focus != FocusRight {
		t.Fatalf("ctrl+] should move focus on, focus = %v", m.focus)
	}
	m = key(m, runes("ZZZ")) // typed into a sidebar, not the session
	time.Sleep(300 * time.Millisecond)
	if screenHas(panes[0], "ZZZ") {
		t.Fatal("keys typed while a sidebar has focus reached the session")
	}
	m = key(m, tabKey)
	m = key(m, tabKey)
	if m.focus != FocusCenter {
		t.Fatalf("tab from the sidebars should come back to the session, focus = %v", m.focus)
	}
	_ = np
}

func TestStatusBarNamesTheFocusedArea(t *testing.T) {
	m, _, _ := shellModel(t, 140, "cat", 1)
	for _, c := range []struct {
		press tea.Msg
		want  string
	}{
		{nil, "SESSION"},
		{tea.KeyMsg{Type: tea.KeyCtrlCloseBracket}, "CALENDAR"},
		{tabKey, "AGENTS"},
	} {
		if c.press != nil {
			m = key(m, c.press.(tea.KeyMsg))
		}
		if row := statusRow(m.View()); !strings.Contains(row, c.want) {
			t.Fatalf("status bar should say %q:\n%q", c.want, row)
		}
	}
}

func TestSessionIsTheMiddleColumnBetweenAgentsAndTodos(t *testing.T) {
	m, _, panes := shellModel(t, 110, "echo hello-from-session; cat", 1)
	waitFor(t, "output", func() bool { return screenHas(panes[0], "hello-from-session") })
	row := func(text string) int {
		for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
			if i := strings.Index(l, text); i >= 0 {
				return len([]rune(l[:i]))
			}
		}
		t.Fatalf("%q not on screen:\n%s", text, m.View())
		return -1
	}
	agents, session, today := row("Agents"), row("hello-from-session"), row("Today")
	if !(agents < session && session < today) {
		t.Fatalf("columns out of order: agents=%d session=%d today=%d\n%s", agents, session, today, m.View())
	}
}

func TestAgentListScreenKeepsBothSidebars(t *testing.T) {
	m, _, _ := shellModel(t, 140, "cat", 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	v := m.View()
	for _, want := range []string{"Agents", "deploy", "Today", "Reminders", "Notes", "workbench ideas", "tidy the docs"} {
		if !strings.Contains(v, want) {
			t.Errorf("agent screen missing %q:\n%s", want, v)
		}
	}
}

func TestLeftSidebarKeysMoveAndOpenAnAgent(t *testing.T) {
	m, _, _ := shellModel(t, 140, "cat", 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket}) // right
	m = key(m, tabKey)                                    // left
	if m.focus != FocusLeft {
		t.Fatalf("focus = %v", m.focus)
	}
	for i := 0; i < 5 && !(m.screen == ScreenAgent && m.current == "deploy"); i++ {
		// walk down the actionable rows until deploy is selected, then open it
		if _, hits := m.leftSidebar(30); m.sideCursor < len(hits) && hits[m.sideCursor].agent == "deploy" && hits[m.sideCursor].pane == nil {
			m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
			break
		}
		m = key(m, runes("j"))
	}
	if m.screen != ScreenAgent || m.current != "deploy" || !m.asking || m.focus != FocusCenter {
		t.Fatalf("screen=%v current=%q asking=%v focus=%v", m.screen, m.current, m.asking, m.focus)
	}
}

func TestLeftSidebarEnterOnASessionSwitchesToIt(t *testing.T) {
	m, _, panes := shellModel(t, 140, "cat", 2)
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	m = key(m, tabKey)
	for i := 0; i < 6; i++ {
		if _, hits := m.leftSidebar(30); hits[m.sideCursor].pane == panes[1] {
			break
		}
		m = key(m, runes("j"))
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != ScreenSession || m.openPane != panes[1] || m.focus != FocusCenter {
		t.Fatalf("screen=%v pane=%v focus=%v", m.screen, m.openPane, m.focus)
	}
}

func TestRightSidebarKeysPickAndOpenANoteThenEscReturns(t *testing.T) {
	m, np, _ := shellModel(t, 140, "cat", 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	m = key(m, runes("j"))
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runCmd(next.(Model), cmd)
	if len(np.opened) != 1 || np.opened[0] != "id-2" {
		t.Fatalf("opened = %v", np.opened)
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.focus != FocusCenter || m.screen != ScreenSession {
		t.Fatalf("esc in a sidebar should only return focus: focus=%v screen=%v", m.focus, m.screen)
	}
}

func TestClickingAnAreaFocusesIt(t *testing.T) {
	m, _, _ := shellModel(t, 140, "cat", 1)
	m = click(m, 130, 20) // empty space in the right sidebar
	if m.focus != FocusRight {
		t.Fatalf("focus = %v after clicking the right sidebar", m.focus)
	}
	m = click(m, 5, 25)
	if m.focus != FocusLeft {
		t.Fatalf("focus = %v after clicking the left sidebar", m.focus)
	}
	m = click(m, 60, 10)
	if m.focus != FocusCenter {
		t.Fatalf("focus = %v after clicking the session", m.focus)
	}
}

// clickIn clicks at (cx, cy) measured inside the centre column's box content, the coordinates the
// per-screen layout constants (agentRowTop, sessionRowTop, formFieldTop...) use.
func clickIn(m Model, cx, cy int) Model {
	left, _, _ := m.layout()
	pad := 2 // border + one column of padding
	if m.screen == ScreenSession {
		pad = 1
	}
	return click(m, left+pad+cx, cy+2) // tab row, then the box's top border
}

var (
	altLeft  = tea.KeyMsg{Type: tea.KeyLeft, Alt: true}
	altRight = tea.KeyMsg{Type: tea.KeyRight, Alt: true}
)

func TestOptionArrowsMoveFocusToTheNeighbouringArea(t *testing.T) {
	m, _, _ := shellModel(t, 140, "cat", 1)
	for i, step := range []struct {
		press tea.KeyMsg
		want  Focus
	}{
		{altRight, FocusRight}, {altRight, FocusRight}, // already at the right edge: stays
		{altLeft, FocusCenter}, {altLeft, FocusLeft}, {altLeft, FocusLeft}, {altRight, FocusCenter},
	} {
		m = key(m, step.press)
		if m.focus != step.want {
			t.Fatalf("step %d: focus = %v, want %v", i, m.focus, step.want)
		}
	}
}

func TestOptionArrowsDoNotReachALiveSession(t *testing.T) {
	m, _, panes := shellModel(t, 140, "cat -v", 1)
	m = key(m, altRight)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = key(m, altLeft)
	m = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	time.Sleep(300 * time.Millisecond)
	if screenHas(panes[0], "^[[1;3") || screenHas(panes[0], "^[^[") {
		t.Fatal("option+arrow was sent to the session")
	}
	if m.focus != FocusCenter {
		t.Fatalf("focus = %v", m.focus)
	}
}

func TestNewNoteRowInTheNotesBoxStartsATitlePromptThatCreatesAndOpensTheNote(t *testing.T) {
	m, np, _ := shellModel(t, 140, "cat", 1)
	if !strings.Contains(m.View(), "[+ New note]") {
		t.Fatalf("no new-note row:\n%s", m.View())
	}
	m = click(m, 130, rowOf(t, m.View(), "[+ New note]"))
	if m.focus != FocusRight || !m.askNote || !strings.Contains(m.View(), "Note title") {
		t.Fatalf("focus=%v askNote=%v:\n%s", m.focus, m.askNote, m.View())
	}
	m = key(m, runes("plan q3"))
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runCmd(next.(Model), cmd)
	if len(np.made) != 1 || np.made[0] != "plan q3" || len(np.opened) != 1 || np.opened[0] != "new-id" || m.askNote {
		t.Fatalf("made=%v opened=%v askNote=%v", np.made, np.opened, m.askNote)
	}
}

func TestNKeyInTheNotesBoxStartsAPromptAndEscCancelsIt(t *testing.T) {
	m, np, _ := shellModel(t, 140, "cat", 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	m = key(m, runes("n"))
	if !m.askNote {
		t.Fatal("n should ask for a title")
	}
	m = key(m, runes("q")) // typed into the title, not "go back"
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.askNote || len(np.made) != 0 || m.focus != FocusRight {
		t.Fatalf("askNote=%v made=%v focus=%v", m.askNote, np.made, m.focus)
	}
}

func TestEmptyTitleCreatesAnUntitledNote(t *testing.T) {
	m, np, _ := shellModel(t, 140, "cat", 1)
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	m = key(m, runes("n"))
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCmd(next.(Model), cmd)
	if len(np.made) != 1 || np.made[0] != "Untitled" {
		t.Fatalf("made = %v", np.made)
	}
}
