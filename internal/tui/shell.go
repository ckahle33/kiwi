package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"kiwi/internal/pim"
)

// Focus is the area of the screen that has the keyboard.
type Focus int

const (
	FocusCenter Focus = iota // the screen itself: agent list, session list, a session, the new-agent form
	FocusLeft                // the agents sidebar
	FocusRight               // Today / Reminders / Notes
)

// layout splits the window into the agents sidebar, the centre column and the Today/Reminders/Notes
// sidebar (total widths, borders included). Narrow windows drop the right sidebar first, then the left,
// so the centre never gets cramped. The home screen's centre is the agent list, so it has no left sidebar.
func (m Model) layout() (left, center, right int) {
	switch {
	case m.width >= 130:
		left, right = 26, 36
	case m.width >= 100:
		left, right = 22, 30
	case m.width >= 80:
		left = 22
	}
	if m.screen == ScreenHome {
		left = 0
		if m.width >= 70 && right == 0 {
			right = 30
		}
	}
	return left, m.width - left - right, right
}

// areas lists the areas currently on screen, left to right.
func (m Model) areas() []Focus {
	left, _, right := m.layout()
	var as []Focus
	if left > 0 {
		as = append(as, FocusLeft)
	}
	as = append(as, FocusCenter)
	if right > 0 {
		as = append(as, FocusRight)
	}
	return as
}

// normalizeFocus moves focus to the centre when its area is not on screen (after a resize or a screen change).
func (m Model) normalizeFocus() Model {
	for _, a := range m.areas() {
		if a == m.focus {
			return m
		}
	}
	m.focus = FocusCenter
	return m
}

// cycleFocus moves focus to the next area on screen: left, centre, right, and around.
func (m Model) cycleFocus() Model {
	as := m.areas()
	next := FocusCenter
	for i, a := range as {
		if a == m.focus {
			next = as[(i+1)%len(as)]
		}
	}
	return m.focusOn(next)
}

// moveFocus moves focus to the neighbouring area (-1 left, +1 right), stopping at the edges.
func (m Model) moveFocus(d int) Model {
	as := m.areas()
	for i, a := range as {
		if a == m.focus {
			return m.focusOn(as[min(max(i+d, 0), len(as)-1)])
		}
	}
	return m.focusOn(FocusCenter)
}

// focusOn gives an area the keyboard and puts its cursor somewhere sensible.
func (m Model) focusOn(f Focus) Model {
	m.focus = f
	switch f {
	case FocusLeft:
		m = m.syncSideCursor()
	case FocusRight:
		_, _, notes := m.rightPane()
		m.noteCursor = min(max(m.noteCursor, 0), max(len(notes)-1, 0))
	}
	return m
}

// tabCyclesFocus reports whether Tab moves focus. It does not when the keyboard belongs to something that
// needs Tab itself: a live session (claude completes with it) or the new-agent form (it moves between fields).
func (m Model) tabCyclesFocus() bool {
	if m.focus != FocusCenter {
		return true
	}
	switch m.screen {
	case ScreenSession:
		return m.openPane == nil || m.openPane.Exited()
	case ScreenCreate:
		return false
	}
	return true
}

// sessionHasKeys reports whether a live session has the keyboard, so keys it may use go to it.
func (m Model) sessionHasKeys() bool {
	return m.focus == FocusCenter && m.screen == ScreenSession && m.openPane != nil && !m.openPane.Exited()
}

// centerInner is the text width inside the centre column's box.
func (m Model) centerInner() int {
	_, c, _ := m.layout()
	if m.screen == ScreenSession {
		return max(c-2, 10) // the session's box has no side padding
	}
	return max(c-4, 10)
}

// areaBox draws lines in a bordered box of the given total size, cutting what does not fit. The box with
// focus gets a thick blue border; the others a thin grey one.
func areaBox(lines []string, totalW, totalH int, focused, pad bool) string {
	if n := totalH - 2; len(lines) > n {
		lines = lines[:max(n, 0)]
	}
	st := boxStyle
	if focused {
		st = st.Border(lipgloss.ThickBorder()).BorderForeground(lipgloss.Color(colBlue))
	}
	if !pad {
		st = st.Padding(0)
	}
	return st.Width(totalW - 2).Height(totalH - 2).Render(strings.Join(lines, "\n"))
}

// wrapLines wraps every line to w columns, leaving lines that already fit alone.
func wrapLines(lines []string, w int) []string {
	wrap := lipgloss.NewStyle().Width(w)
	var out []string
	for _, l := range lines {
		if lipgloss.Width(l) <= w {
			out = append(out, l)
			continue
		}
		out = append(out, strings.Split(wrap.Render(l), "\n")...)
	}
	return out
}

// fit cuts or pads a line to exactly w columns.
func fit(l string, w int) string {
	l = ansi.Truncate(l, w, "")
	if pad := w - lipgloss.Width(l); pad > 0 {
		l += strings.Repeat(" ", pad)
	}
	return l
}

// renderScreen draws the three areas side by side with a status bar under them.
func (m Model) renderScreen() string {
	m = m.normalizeFocus()
	leftW, centerW, rightW := m.layout()
	boxH := max(m.height-2, 3)
	var cols []string
	if leftW > 0 {
		ls, _ := m.leftSidebar(leftW - 4)
		cols = append(cols, areaBox(wrapLines(ls, leftW-4), leftW, boxH, m.focus == FocusLeft, true))
	}
	var center []string
	switch m.screen {
	case ScreenAgent:
		center = strings.Split(m.agentView(m.centerInner()), "\n")
	case ScreenSession:
		center = m.sessionLines(m.centerInner(), max(boxH-4, 1))
	case ScreenCreate:
		center = strings.Split(m.createView(m.centerInner()), "\n")
	default:
		center = m.homeLines(m.centerInner())
	}
	if m.screen != ScreenSession {
		center = wrapLines(center, m.centerInner())
	}
	cols = append(cols, areaBox(center, centerW, boxH, m.focus == FocusCenter, m.screen != ScreenSession))
	if rightW > 0 {
		rs, _, _ := m.rightPaneW(rightW - 4)
		cols = append(cols, areaBox(rs, rightW, boxH, m.focus == FocusRight, true))
	}
	tabs, _ := m.tabRow()
	return tabs + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, cols...) + "\n" + m.statusBar()
}

// statusBar names the area that has the keyboard and what its keys do.
func (m Model) statusBar() string {
	if m.askProject {
		label := titleStyle.Render("Project folder: ")
		if m.projectErr != "" { // before the path, which can be long enough to push it off screen
			label = titleStyle.Render("Project folder ") + warnStyle.Render("("+m.projectErr+")") + titleStyle.Render(": ")
		}
		return label + m.projectText + accent.Render("█") + dimStyle.Render("  enter add · esc cancel")
	}
	if m.confirmQuit {
		return warnStyle.Render(fmt.Sprintf("%s still running. Quit and stop them? (y/n)", plural(m.mgr().Total(), "running session")))
	}
	name, hint := m.focusHelp()
	pill := lipgloss.NewStyle().Bold(true).Background(lipgloss.Color(colBlue)).Foreground(lipgloss.Color(colBG)).Render(" " + name + " ")
	return pill + " " + dimStyle.Render(hint)
}

func (m Model) focusHelp() (name, hint string) {
	switch m.focus {
	case FocusLeft:
		return "AGENTS", "j/k move · enter open · n new agent · tab or option+←/→ switch area · esc back to the screen"
	case FocusRight:
		return "CALENDAR & NOTES", "j/k pick a note · enter opens it in Notes · n new note · c create the kiwi folder · tab next area · esc back"
	}
	switch m.screen {
	case ScreenHome:
		return "AGENTS", "enter open · n new agent · d delete · tab next area · 1-9 or ctrl+\\ project · ctrl+t add project · q quit"
	case ScreenAgent:
		if m.asking {
			return "NEW SESSION", "enter start · esc cancel · tab next area"
		}
		return "SESSIONS", "enter open · n new · x close · s switch model · tab next area · q back"
	case ScreenSession:
		if m.openPane != nil && m.openPane.Exited() {
			return "SESSION", "this session ended · esc back to the list · tab next area"
		}
		return "SESSION", "keys go to the session (tab too) · ctrl+] switch area · ctrl+\\ next project · esc list · ctrl+e sends Esc"
	case ScreenCreate:
		return "NEW AGENT", "tab / shift+tab move between fields · esc cancel"
	}
	return "", ""
}

// sideHit says what a row of the agents sidebar opens.
type sideHit struct {
	agent  string
	pane   *Pane
	create bool
}

func (h sideHit) actionable() bool { return h.agent != "" || h.pane != nil || h.create }

// leftSidebar lists the agents, with the current agent's sessions under it and a button to add an agent.
// hits[i] says what lines[i] opens.
func (m Model) leftSidebar(inner int) (lines []string, hits []sideHit) {
	add := func(s string, h sideHit) { lines, hits = append(lines, s), append(hits, h) }
	row := func(plain string, styled string, i int) string {
		if m.focus == FocusLeft && i == m.sideCursor {
			return reverse.Render(plain)
		}
		return styled
	}
	add(titleStyle.Render("Agents"), sideHit{})
	mg := m.mgr()
	for _, a := range m.agents() {
		count, dot, styledDot := 0, "○", "○"
		if mg != nil {
			if count = mg.Count(a.Key()); count > 0 {
				dot, styledDot = "●", stateStyle(mg.Status(a.Key())).Render("●")
			}
		}
		suffix := ""
		if count > 0 {
			suffix = fmt.Sprintf(" %d", count)
		}
		name := clip(a.Name, inner-6)
		plain := fmt.Sprintf("%s %s%s", dot, name, suffix)
		styled := fmt.Sprintf("%s %s%s", styledDot, name, dimStyle.Render(suffix))
		if a.Name == m.current && m.screen != ScreenHome {
			styled = fmt.Sprintf("%s %s%s", styledDot, accent.Render(name), dimStyle.Render(suffix))
		}
		add(row(plain, styled, len(lines)), sideHit{agent: a.Name})
		if a.Name != m.current || mg == nil || m.screen == ScreenHome {
			continue
		}
		for _, p := range mg.Panes(a.Key()) {
			t := "  ▸ " + clip(p.Title(), inner-4)
			styled := t
			if p == m.openPane {
				styled = accent.Render(t)
			}
			add(row(t, styled, len(lines)), sideHit{agent: a.Name, pane: p})
		}
	}
	add("", sideHit{})
	add(row("[+ New agent]", "[+ New agent]", len(lines)), sideHit{create: true})
	return lines, hits
}

// syncSideCursor puts the sidebar cursor on the open session, or else on the current agent.
func (m Model) syncSideCursor() Model {
	_, hits := m.leftSidebar(20)
	m.sideCursor = 0
	for i, h := range hits {
		if h.pane != nil && h.pane == m.openPane {
			m.sideCursor = i
			return m
		}
	}
	for i, h := range hits {
		if h.agent != "" && h.pane == nil && h.agent == m.current {
			m.sideCursor = i
			return m
		}
	}
	for i, h := range hits {
		if h.actionable() {
			m.sideCursor = i
			break
		}
	}
	return m
}

// sideActivate does what clicking (or pressing enter on) row i of the agents sidebar does.
func (m Model) sideActivate(i int) Model {
	_, hits := m.leftSidebar(20)
	if i < 0 || i >= len(hits) {
		return m
	}
	m.focus = FocusCenter
	switch h := hits[i]; {
	case h.pane != nil:
		m.current, m.openPane, m.screen = h.agent, h.pane, ScreenSession
		m.fitOpenPane()
	case h.create:
		m.screen, m.form = ScreenCreate, newCreateForm()
	case h.agent != "":
		m.openPane = nil
		return m.enterAgent(h.agent)
	}
	return m
}

// leftKey handles keys while the agents sidebar has focus.
func (m Model) leftKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	_, hits := m.leftSidebar(20)
	step := func(d int) {
		for i := m.sideCursor + d; i >= 0 && i < len(hits); i += d {
			if hits[i].actionable() {
				m.sideCursor = i
				return
			}
		}
	}
	switch k.String() {
	case "up", "k":
		step(-1)
	case "down", "j":
		step(1)
	case "enter":
		return m.sideActivate(m.sideCursor), nil
	case "n":
		m.focus, m.screen, m.form = FocusCenter, ScreenCreate, newCreateForm()
	case "esc", "q":
		m.focus = FocusCenter
	}
	return m, nil
}

// rightKey handles keys while Today / Reminders / Notes has focus.
func (m Model) rightKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.askNote {
		return m.noteTitleKey(k)
	}
	_, _, notes := m.rightPane()
	switch k.String() {
	case "up", "k":
		m.noteCursor = max(m.noteCursor-1, 0)
	case "down", "j":
		m.noteCursor = min(m.noteCursor+1, max(len(notes)-1, 0))
	case "enter":
		if m.noteCursor < len(notes) {
			return m, m.openNoteCmd(notes[m.noteCursor])
		}
	case "c":
		return m.createFolderIfMissing()
	case "n":
		return m.startNoteTitle(), nil
	case "esc", "q":
		m.focus = FocusCenter
	}
	return m, nil
}

// startNoteTitle opens the new-note title prompt, unless there is no kiwi folder to put a note in.
func (m Model) startNoteTitle() Model {
	if m.deps.PIM == nil {
		return m
	}
	if _, err := m.deps.PIM.Errors(); errors.Is(err, pim.ErrNotesFolderMissing) {
		return m
	}
	m.askNote, m.noteText = true, ""
	return m
}

// noteTitleKey edits the new-note title: enter creates the note, esc cancels.
func (m Model) noteTitleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEsc:
		m.askNote = false
	case tea.KeyEnter:
		title := strings.TrimSpace(m.noteText)
		if title == "" {
			title = "Untitled"
		}
		m.askNote = false
		return m, m.createNoteCmd(title)
	case tea.KeyBackspace:
		if r := []rune(m.noteText); len(r) > 0 {
			m.noteText = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		m.noteText += " "
	case tea.KeyRunes:
		m.noteText += strings.Join(strings.Fields(string(k.Runes)), " ")
		if len(k.Runes) > 0 && k.Runes[len(k.Runes)-1] == ' ' {
			m.noteText += " "
		}
	}
	return m, nil
}

// createFolderIfMissing starts creating the kiwi Notes folder when Notes says it does not exist.
func (m Model) createFolderIfMissing() (Model, tea.Cmd) {
	if m.deps.PIM != nil {
		if _, err := m.deps.PIM.Errors(); errors.Is(err, pim.ErrNotesFolderMissing) {
			return m, m.createFolderCmd()
		}
	}
	return m, nil
}

// click handles a left click at screen position (x, y): it focuses the area under the pointer and does
// what the row there does.
func (m Model) click(x, y int) (Model, tea.Cmd) {
	m = m.normalizeFocus()
	if y == 0 {
		return m.tabClick(x), nil
	}
	y-- // below the tab row, rows count from the top of the boxes
	leftW, centerW, rightW := m.layout()
	switch {
	case x < leftW:
		m = m.focusOn(FocusLeft)
		_, hits := m.leftSidebar(leftW - 4)
		if i := y - 1; i >= 0 && i < len(hits) && hits[i].actionable() { // the box's top border is row 0
			m.sideCursor = i
			return m.sideActivate(i), nil
		}
	case rightW > 0 && x >= leftW+centerW:
		m = m.focusOn(FocusRight)
		_, at, notes := m.rightPaneW(rightW - 4)
		if i := y - 1 - at; at >= 0 && i >= 0 && i < len(notes) {
			m.noteCursor = i
			return m, m.openNoteCmd(notes[i])
		} else if at >= 0 && i == len(notes) && !m.askNote { // the [+ New note] row
			return m.startNoteTitle(), nil
		}
	default:
		m.focus = FocusCenter
		pad := 2 // border and one column of padding
		if m.screen == ScreenSession {
			pad = 1
		}
		cx, cy := x-leftW-pad, y-1
		switch m.screen {
		case ScreenHome:
			return m.homeClick(cx, cy), nil
		case ScreenAgent:
			return m.agentClick(cx, cy), nil
		case ScreenCreate:
			return m.formClick(cx, cy), nil
		}
	}
	return m, nil
}
