package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	btnHome    = "[← Home]"
	btnSession = "[+ Session]"
	btnSwitch  = "[Switch model]"
	btnGap     = 2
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

// layout resizes the current agent's panes to fit the window.
func (m Model) layout() {
	mg := m.mgr()
	if mg == nil || m.current == "" {
		return
	}
	n := max(len(mg.Panes(m.current)), 1)
	mg.Resize(m.current, m.height-8, (m.width-2*n)/n)
}

func (m Model) newSession() Model {
	mg := m.mgr()
	if mg == nil {
		return m
	}
	for _, a := range m.deps.Config.Agents {
		if a.Name == m.current {
			if _, err := mg.NewSession(a, "", max(m.height-8, 3), max(m.width/2-2, 10)); err != nil {
				m.notice = err.Error()
			}
		}
	}
	m.layout()
	return m
}

func (m Model) focusedPane() *Pane {
	mg := m.mgr()
	if mg == nil {
		return nil
	}
	ps := mg.Panes(m.current)
	if len(ps) == 0 {
		return nil
	}
	return ps[m.focus%len(ps)]
}

func (m Model) switchFocused() Model {
	if p := m.focusedPane(); p != nil {
		if err := m.mgr().Switch(p); err != nil {
			m.notice = err.Error()
		}
	}
	return m
}

func (m Model) agentKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	mg := m.mgr()
	p := m.focusedPane()
	switch k.String() {
	case "ctrl+]":
		m.screen = ScreenHome
		return m, nil
	case "ctrl+n":
		return m.newSession(), nil
	case "ctrl+t":
		m.focus++
		return m, nil
	case "ctrl+y":
		if mg != nil {
			mg.Confirm(m.current)
		}
		return m, nil
	case "esc":
		if p == nil {
			m.screen = ScreenHome
			return m, nil
		}
	}
	if p != nil {
		if b := keyBytes(k); len(b) > 0 {
			mg.Write(p, b)
		}
	}
	return m, nil
}

func (m Model) agentClick(x, y int) Model {
	if y != 0 {
		if mg := m.mgr(); mg != nil {
			// clicking a pane focuses it
			n := max(len(mg.Panes(m.current)), 1)
			m.focus = min(x*n/max(m.width, 1), n-1)
		}
		return m
	}
	start := 0
	for _, b := range []struct {
		label string
		act   func(Model) Model
	}{
		{btnHome, func(m Model) Model { m.screen = ScreenHome; return m }},
		{btnSession, Model.newSession},
		{btnSwitch, Model.switchFocused},
	} {
		w := lipgloss.Width(b.label)
		if x >= start && x < start+w {
			return b.act(m)
		}
		start += w + btnGap
	}
	return m
}

func (m Model) agentView() string {
	gap := strings.Repeat(" ", btnGap)
	head := btnHome + gap + btnSession + gap + btnSwitch + gap + titleStyle.Render(m.current)
	mg := m.mgr()
	if mg == nil {
		return head + "\n\n(no session manager)"
	}
	panes := mg.Panes(m.current)
	var body string
	if len(panes) == 0 {
		body = "\n  No sessions yet. Click [+ Session] or press ctrl+n to start one.\n"
	} else {
		n := len(panes)
		w := max((m.width-2*n)/n, 10)
		h := max(m.height-8, 3)
		var boxes []string
		var notes []string
		for i, p := range panes {
			lines := p.Lines()
			lines = lines[:min(len(lines), h)]
			style := boxStyle.Padding(0).BorderForeground(lipgloss.Color("240"))
			if i == m.focus%n {
				style = style.BorderForeground(lipgloss.Color("39"))
			}
			state := p.State().String()
			if p.Exited() {
				state = "exited"
			}
			title := fmt.Sprintf("%s · %s · %s", p.ID, p.Tool(), state)
			boxes = append(boxes, style.Width(w).MaxWidth(w+2).Render(titleStyle.Render(title)+"\n"+strings.Join(lines, "\n")))
			if p.Pending() {
				notes = append(notes, warnStyle.Render(fmt.Sprintf("%s hit its quota. Press ctrl+y to switch to the next tool.", p.ID)))
			} else if p.Note() != "" {
				notes = append(notes, dimStyle.Render(p.ID+": "+p.Note()))
			}
		}
		for _, o := range mg.Overlaps(m.current) {
			notes = append(notes, warnStyle.Render(fmt.Sprintf("overlap: %s was changed while %s were both working", o.File, strings.Join(o.Sessions, " and "))))
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, boxes...)
		if len(notes) > 0 {
			body += "\n" + strings.Join(notes, "\n")
		}
	}
	if m.notice != "" {
		body += "\n" + warnStyle.Render(m.notice)
	}
	hint := dimStyle.Render("ctrl+] home · ctrl+n new session · ctrl+t next pane · ctrl+y approve switch")
	return head + "\n" + body + "\n" + hint
}
