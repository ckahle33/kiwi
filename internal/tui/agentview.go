package tui

import (
	"fmt"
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

// fitOpenPane resizes the open session to fill the window (minus a header and a footer line).
func (m Model) fitOpenPane() {
	if mg := m.mgr(); mg != nil && m.openPane != nil {
		mg.ResizePane(m.openPane, m.height-2, m.width)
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

func (m Model) sessionView() string {
	p := m.openPane
	if p == nil {
		return "no session open"
	}
	state := p.State().String()
	foot := dimStyle.Render("esc back to the list · ctrl+e sends Esc to the session")
	if p.Exited() {
		state = "exited"
		foot = warnStyle.Render("This session has ended. Press esc, then x to close it.")
	} else if p.Pending() {
		foot = warnStyle.Render("Quota hit. Press esc, then y to switch to the next tool.")
	}
	head := titleStyle.Render(fmt.Sprintf("%s · %s · %s · %s", p.Title(), p.ID, p.Tool(), state))
	lines := p.LinesWithCursor()
	lines = lines[:min(len(lines), max(m.height-2, 1))]
	return head + "\n" + strings.Join(lines, "\n") + "\n" + foot
}
