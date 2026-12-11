package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"kiwi/internal/detect"
	"kiwi/internal/pim"
)

// Layout constants shared by rendering and mouse hit-testing: the left box has a border row and a
// header row above the first agent.
const agentRowTop = 2

var (
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Bold(true)
	dimStyle   = lipgloss.NewStyle().Faint(true)
	warnStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("208")).Bold(true)
)

func (m Model) homeClick(y int) Model {
	n := len(m.deps.Config.Agents)
	switch {
	case y >= agentRowTop && y < agentRowTop+n:
		m.cursor = y - agentRowTop
		m.screen, m.current = ScreenAgent, m.deps.Config.Agents[m.cursor].Name
	case y == agentRowTop+n+1:
		m.screen, m.form = ScreenCreate, newCreateForm()
	}
	return m
}

func plural(n int, one string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %ss", n, one)
}

func (m Model) agentLines() []string {
	var rows []string
	for i, a := range m.deps.Config.Agents {
		count := m.deps.Sessions.Count(a.Name)
		dot, status := "○", dimStyle.Render("no sessions")
		if count > 0 {
			st := m.deps.Sessions.Status(a.Name)
			dot, status = "●", plural(count, "session")+"  "+st.String()
			if st == detect.NeedsYou {
				status = plural(count, "session") + "  " + warnStyle.Render("needs you!")
			}
		}
		row := fmt.Sprintf("%s %-10s %s", dot, a.Name, status)
		if i == m.cursor {
			row = cursorBar + reverse.Render(row)
		} else {
			row = " " + row
		}
		rows = append(rows, row)
	}
	return rows
}

func (m Model) calendarLines() []string {
	if m.deps.PIM == nil {
		return []string{dimStyle.Render("Calendar and Notes are not connected.")}
	}
	events, notes, err := m.deps.PIM.Snapshot()
	var out []string
	out = append(out, titleStyle.Render("Today"))
	for _, e := range events {
		out = append(out, fmt.Sprintf("%s %s", e.Start.Format("15:04"), e.Title))
	}
	if len(events) == 0 && err == nil {
		out = append(out, dimStyle.Render("nothing scheduled"))
	}
	out = append(out, "", titleStyle.Render("Notes"))
	for _, n := range notes {
		out = append(out, "▸ "+n.Title)
	}
	if err != nil {
		if strings.Contains(err.Error(), pim.ErrPermissionDenied.Error()) {
			out = append(out, "", warnStyle.Render("Calendar/Notes access needed."),
				"Open System Settings > Privacy &", "Security > Automation and allow", "your terminal to control Calendar", "and Notes, then restart kiwi.")
		} else {
			out = append(out, "", warnStyle.Render("Could not read Calendar/Notes."))
		}
	}
	return out
}

// View renders the home screen (and placeholders for the other screens).
func (m Model) View() string {
	switch m.screen {
	case ScreenAgent:
		return m.agentView()
	case ScreenSession:
		return m.sessionView()
	case ScreenCreate:
		return m.createView()
	}
	left := []string{titleStyle.Render("Agents")}
	left = append(left, m.agentLines()...)
	left = append(left, "", "[+ New agent]")
	leftW := m.width * 55 / 100
	l := boxStyle.Width(leftW - 4).Render(strings.Join(left, "\n"))
	r := boxStyle.Width(m.width - leftW - 4).Render(strings.Join(m.calendarLines(), "\n"))
	hint := dimStyle.Render("click an agent or ↑/↓ + enter to open · n new · d delete · q quit")
	out := lipgloss.JoinHorizontal(lipgloss.Top, l, r) + "\n" + hint
	if m.notice != "" {
		out += "\n" + warnStyle.Render(m.notice)
	}
	if m.confirmQuit {
		out += "\n" + warnStyle.Render(fmt.Sprintf("%s still running. Quit and stop them? (y/n)", plural(m.mgr().Total(), "running session")))
	}
	return out
}
