package tui

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	btnHome    = "[← Home]"
	btnSession = "[+ New session]"
	btnGap     = 2

	sessionRowTop = 2 // first session row in the agent view
)

// keyBytes translates a key press into the bytes a terminal program expects.
func keyBytes(k tea.KeyMsg) []byte {
	var b []byte
	switch k.Type {
	case tea.KeyRunes:
		b = []byte(string(k.Runes))
	case tea.KeySpace:
		b = []byte(" ")
	case tea.KeyEnter:
		b = []byte("\r")
	case tea.KeyBackspace:
		b = []byte{0x7f}
	case tea.KeyTab:
		b = []byte("\t")
	case tea.KeyEsc:
		b = []byte{0x1b}
	case tea.KeyUp:
		b = []byte("\x1b[A")
	case tea.KeyDown:
		b = []byte("\x1b[B")
	case tea.KeyRight:
		b = []byte("\x1b[C")
	case tea.KeyLeft:
		b = []byte("\x1b[D")
	default:
		if k.Type >= 0 && k.Type < 32 { // ctrl+letter and friends
			b = []byte{byte(k.Type)}
		}
	}
	if k.Alt && len(b) > 0 {
		b = append([]byte{0x1b}, b...)
	}
	return b
}

func (m Model) mgr() *Manager {
	mg, _ := m.deps.Sessions.(*Manager)
	return mg
}

func (m Model) panes() []*Pane {
	if mg := m.mgr(); mg != nil {
		return mg.Panes(m.current)
	}
	return nil
}

// fitOpenPane resizes the open session to its column (and a header and a footer line shorter than the window).
func (m Model) fitOpenPane() {
	if mg := m.mgr(); mg != nil && m.openPane != nil {
		_, centerW, _ := m.sessionLayout()
		mg.ResizePane(m.openPane, m.height-2, centerW)
	}
}

// enterAgent opens an agent straight on the new-session prompt; esc from it shows the agent's session list.
func (m Model) enterAgent(name string) Model {
	m.screen, m.current, m.sel = ScreenAgent, name, 0
	return m.askForSession()
}

// askForSession opens the new-session prompt.
func (m Model) askForSession() Model {
	m.asking, m.askText, m.notice = true, "", ""
	return m
}

// askKey edits the new-session prompt: enter starts the session, esc cancels.
func (m Model) askKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEsc:
		m.asking = false
	case tea.KeyEnter:
		task := strings.TrimSpace(m.askText)
		m.asking = false
		return m.newSession(task), nil
	case tea.KeyBackspace:
		if r := []rune(m.askText); len(r) > 0 {
			m.askText = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		m.askText += " "
	case tea.KeyRunes:
		m.askText += strings.Join(strings.Fields(string(k.Runes)), " ") // pasted newlines become spaces
		if len(k.Runes) > 0 && k.Runes[len(k.Runes)-1] == ' ' {
			m.askText += " "
		}
	}
	return m, nil
}

// newSession starts a session whose title is task, passed to the tool as its first input, and opens it full screen.
func (m Model) newSession(task string) Model {
	mg := m.mgr()
	if mg == nil {
		return m
	}
	for _, a := range m.deps.Config.Agents {
		if a.Name == m.current {
			p, err := mg.NewSession(a, task, max(m.height-2, 3), max(m.width, 10))
			if err != nil {
				m.notice = err.Error()
				break
			}
			m.notice = ""
			m.sel = len(mg.Panes(a.Name)) - 1
			m.screen, m.openPane = ScreenSession, p // a new session opens full screen straight away
			m.fitOpenPane()
		}
	}
	return m
}

func (m Model) selected() *Pane {
	ps := m.panes()
	if len(ps) == 0 {
		return nil
	}
	return ps[min(max(m.sel, 0), len(ps)-1)]
}

func (m Model) openSelected() Model {
	if p := m.selected(); p != nil {
		m.screen, m.openPane = ScreenSession, p
		m.fitOpenPane()
	}
	return m
}

func (m Model) closeSession(p *Pane) Model {
	if mg := m.mgr(); mg != nil && p != nil {
		mg.Close(p)
		m.sel = max(min(m.sel, len(mg.Panes(m.current))-1), 0)
	}
	return m
}

func (m Model) switchSelected() Model {
	if p := m.selected(); p != nil {
		if err := m.mgr().Switch(p); err != nil {
			m.notice = err.Error()
		}
	}
	return m
}

// sessionRow is the plain text of list row i; the close button's column is found in it for hit-testing.
func (m Model) sessionRow(i int) string {
	ps := m.panes()
	if i < 0 || i >= len(ps) {
		return ""
	}
	p := ps[i]
	state := p.State().String()
	if p.Exited() {
		state = "exited"
	}
	mark := " "
	if i == m.sel {
		mark = "▌"
	}
	return fmt.Sprintf("%s %-10s %-30s %-7s %-10s [close]", mark, p.ID, clip(p.Title(), 30), p.Tool(), state)
}

// closeColumn is the display column where a row's [close] button starts (not the byte offset: the
// selected-row marker is a multi-byte character).
func closeColumn(row string) int {
	return lipgloss.Width(row[:strings.Index(row, "[close]")])
}

// clip shortens s to at most n columns, ending in an ellipsis when it was cut.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (m Model) agentKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.asking {
		return m.askKey(k)
	}
	n := len(m.panes())
	switch k.String() {
	case "esc", "q":
		m.screen = ScreenHome
	case "up", "k":
		m.sel = max(m.sel-1, 0)
	case "down", "j":
		m.sel = min(m.sel+1, max(n-1, 0))
	case "enter":
		return m.openSelected(), nil
	case "n":
		return m.askForSession(), nil
	case "x":
		return m.closeSession(m.selected()), nil
	case "s":
		return m.switchSelected(), nil
	case "y", "ctrl+y":
		if mg := m.mgr(); mg != nil {
			mg.Confirm(m.current)
		}
	}
	return m, nil
}

func (m Model) sessionKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.screen, m.openPane = ScreenAgent, nil
	case "ctrl+e": // a literal Esc for the session, since plain Esc leaves the screen
		m.mgr().Write(m.openPane, []byte{0x1b})
	default:
		if b := keyBytes(k); len(b) > 0 && m.openPane != nil {
			m.mgr().Write(m.openPane, b)
		}
	}
	return m, nil
}

func (m Model) agentClick(x, y int) Model {
	switch {
	case y == 0:
		start := 0
		for _, b := range []struct {
			label string
			act   func(Model) Model
		}{
			{btnHome, func(m Model) Model { m.screen = ScreenHome; return m }},
			{btnSession, Model.askForSession},
		} {
			w := lipgloss.Width(b.label)
			if x >= start && x < start+w {
				return b.act(m)
			}
			start += w + btnGap
		}
	case y >= sessionRowTop && y < sessionRowTop+len(m.panes()):
		i := y - sessionRowTop
		m.sel = i
		if row := m.sessionRow(i); strings.Contains(row, "[close]") && x >= closeColumn(row) {
			return m.closeSession(m.panes()[i])
		}
		return m.openSelected()
	}
	return m
}

func (m Model) agentView() string {
	gap := strings.Repeat(" ", btnGap)
	head := btnHome + gap + btnSession + gap + titleStyle.Render(m.current)
	mg := m.mgr()
	if mg == nil {
		return head + "\n\n(no session manager)"
	}
	panes := mg.Panes(m.current)
	lines := []string{head, ""}
	if len(panes) == 0 {
		lines = append(lines, "  No sessions yet. Press n or click [+ New session] to start one.")
	}
	var notes []string
	for i, p := range panes {
		row := m.sessionRow(i)
		if i == m.sel {
			row = reverse.Render(row)
		}
		lines = append(lines, row)
		if p.Pending() {
			notes = append(notes, warnStyle.Render(fmt.Sprintf("%s hit its quota. Press y to switch to the next tool (and do it automatically from now on).", p.ID)))
		} else if p.Note() != "" {
			notes = append(notes, dimStyle.Render(p.ID+": "+p.Note()))
		}
	}
	for _, o := range mg.Overlaps(m.current) {
		notes = append(notes, warnStyle.Render(fmt.Sprintf("overlap: %s was changed while %s were both working", o.File, strings.Join(o.Sessions, " and "))))
	}
	if m.notice != "" {
		notes = append(notes, warnStyle.Render(m.notice))
	}
	if len(notes) > 0 {
		lines = append(lines, "")
		lines = append(lines, notes...)
	}
	if m.asking {
		lines = append(lines, "", titleStyle.Render("What should this session work on?"),
			cursorBar+" "+m.askText+accent.Render("█"),
			dimStyle.Render("It becomes the session's title and the first thing claude is told. Empty starts it with no prompt. enter start · esc see this agent's sessions"))
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "", dimStyle.Render("↑/↓ select · enter open full screen · n new · x close · s switch model · q/esc back"))
	return strings.Join(lines, "\n")
}

// Total widths (borders included) of the sidebars that stay on screen around a full-screen session.
const (
	sideLeftW  = 26
	sideRightW = 34
)

// sessionLayout splits the window into the agents sidebar, the session column and the Today/Reminders/Notes
// sidebar. Narrow windows drop the right sidebar first, then the left, so the session never gets cramped.
func (m Model) sessionLayout() (left, center, right int) {
	switch {
	case m.width >= 120:
		left, right = sideLeftW, sideRightW
	case m.width >= 90:
		left = sideLeftW
	}
	return left, m.width - left - right, right
}

// sideHit says what a row of the agents sidebar opens when clicked.
type sideHit struct {
	agent string
	pane  *Pane
}

// leftSidebar lists the agents, with the current agent's sessions under it. hits[i] belongs to lines[i].
func (m Model) leftSidebar(inner int) (lines []string, hits []sideHit) {
	add := func(s string, h sideHit) { lines, hits = append(lines, s), append(hits, h) }
	add(titleStyle.Render("Agents"), sideHit{})
	mg := m.mgr()
	for _, a := range m.deps.Config.Agents {
		count, dot := 0, "○"
		if mg != nil {
			if count = mg.Count(a.Name); count > 0 {
				dot = stateStyle(mg.Status(a.Name)).Render("●")
			}
		}
		row := fmt.Sprintf("%s %s", dot, clip(a.Name, inner-6))
		if count > 0 {
			row += dimStyle.Render(fmt.Sprintf(" %d", count))
		}
		if a.Name == m.current {
			row = reverse.Render(row)
		}
		add(row, sideHit{agent: a.Name})
		if a.Name != m.current || mg == nil {
			continue
		}
		for _, p := range mg.Panes(a.Name) {
			t := "  ▸ " + clip(p.Title(), inner-4)
			if p == m.openPane {
				t = accent.Render(t)
			}
			add(t, sideHit{agent: a.Name, pane: p})
		}
	}
	return lines, hits
}

// box draws lines in a bordered box of the given total size, cutting what does not fit.
func box(lines []string, totalW, totalH int) string {
	if n := totalH - 2; len(lines) > n {
		lines = lines[:max(n, 0)]
	}
	return boxStyle.Width(totalW - 2).Height(totalH - 2).Render(strings.Join(lines, "\n"))
}

// fit cuts or pads a line to exactly w columns.
func fit(l string, w int) string {
	l = ansi.Truncate(l, w, "")
	if pad := w - lipgloss.Width(l); pad > 0 {
		l += strings.Repeat(" ", pad)
	}
	return l
}

func (m Model) sessionView() string {
	p := m.openPane
	if p == nil {
		return "no session open"
	}
	leftW, centerW, rightW := m.sessionLayout()
	state := p.State().String()
	foot := dimStyle.Render("esc back to the list · ctrl+e sends Esc to the session")
	if p.Exited() {
		state = "exited"
		foot = warnStyle.Render("This session has ended. Press esc, then x to close it.")
	} else if p.Pending() {
		foot = warnStyle.Render("Quota hit. Press esc, then y to switch to the next tool.")
	}
	rows := max(m.height-2, 1)
	lines := []string{titleStyle.Render(fmt.Sprintf("%s · %s · %s · %s", p.Title(), p.ID, p.Tool(), state))}
	term := p.LinesWithCursor()
	lines = append(lines, term[:min(len(term), rows)]...)
	for len(lines) < rows+1 {
		lines = append(lines, "")
	}
	lines = append(lines, foot)
	for i := range lines {
		lines[i] = fit(lines[i], centerW)
	}
	parts := []string{}
	if leftW > 0 {
		ls, _ := m.leftSidebar(leftW - 4)
		parts = append(parts, box(ls, leftW, m.height))
	}
	parts = append(parts, strings.Join(lines, "\n"))
	if rightW > 0 {
		rs, _, _ := m.rightPaneW(rightW - 4)
		parts = append(parts, box(rs, rightW, m.height))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

// sessionClick handles a click on a sidebar beside a full-screen session.
func (m Model) sessionClick(x, y int) (Model, tea.Cmd) {
	leftW, _, rightW := m.sessionLayout()
	switch {
	case x < leftW:
		_, hits := m.leftSidebar(leftW - 4)
		if i := y - 1; i >= 0 && i < len(hits) { // the box's top border is row 0
			switch h := hits[i]; {
			case h.pane != nil:
				m.current, m.openPane = h.agent, h.pane
				m.fitOpenPane()
			case h.agent != "":
				m.openPane = nil
				return m.enterAgent(h.agent), nil
			}
		}
	case rightW > 0 && x >= m.width-rightW && m.deps.PIM != nil:
		_, at, notes := m.rightPaneW(rightW - 4)
		if i := y - 1 - at; at >= 0 && i >= 0 && i < len(notes) {
			return m, m.openNoteCmd(notes[i])
		}
	}
	return m, nil
}
