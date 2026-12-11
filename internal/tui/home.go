package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"kiwi/internal/detect"
	"kiwi/internal/pim"
)

// Layout constants shared by rendering and mouse hit-testing: the left box has a border row and a
// header row above the first agent.
const agentRowTop = 2

func (m Model) homeClick(y int) Model {
	n := len(m.deps.Config.Agents)
	switch {
	case y >= agentRowTop && y < agentRowTop+n:
		m.cursor = y - agentRowTop
		m = m.enterAgent(m.deps.Config.Agents[m.cursor].Name)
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
			dot, status = "●", plural(count, "session")+"  "+stateStyle(st).Render(st.String())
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
	events, notes, _ := m.deps.PIM.Snapshot()
	evErr, noteErr := m.deps.PIM.Errors()
	var out []string
	out = append(out, titleStyle.Render("Today"))
	for _, e := range events {
		when := e.Start.Format("15:04")
		if e.AllDay {
			when = "all day"
		}
		out = append(out, fmt.Sprintf("%s %s", when, e.Title))
	}
	if len(events) == 0 && evErr == nil {
		out = append(out, dimStyle.Render("nothing scheduled"))
	}
	out = append(out, m.sourceProblem("Calendar", evErr)...)
	out = append(out, m.reminderLines()...)
	out = append(out, "", titleStyle.Render("Notes"))
	for _, n := range notes {
		out = append(out, "▸ "+n.Title)
	}
	out = append(out, m.sourceProblem("Notes", noteErr)...)
	return out
}

const maxReminders = 6

// reminderLines is the Reminders section: incomplete reminders due today or overdue, oldest first.
func (m Model) reminderLines() []string {
	if !m.deps.PIM.RemindersEnabled() {
		return nil
	}
	rs, err := m.deps.PIM.Reminders()
	out := []string{"", titleStyle.Render("Reminders")}
	now := time.Now()
	for i, r := range rs {
		if i == maxReminders {
			out = append(out, dimStyle.Render(fmt.Sprintf("+%d more", len(rs)-maxReminders)))
			break
		}
		line := "☐ " + r.Title
		switch {
		case r.Overdue(now):
			late := warnStyle.Render("overdue")
			if d := daysLate(r, now); d > 0 {
				late = warnStyle.Render(fmt.Sprintf("overdue %dd", d))
			}
			line += "  " + late
		case r.HasTime:
			line += "  " + dimStyle.Render(r.Due.Format("15:04"))
		}
		out = append(out, line)
	}
	if len(rs) == 0 && err == nil {
		out = append(out, dimStyle.Render("nothing due"))
	}
	return append(out, m.sourceProblem("Reminders", err)...)
}

// daysLate counts whole days between the reminder's due day and today.
func daysLate(r pim.Reminder, now time.Time) int {
	y, mo, d := now.Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	y, mo, d = r.Due.Date()
	due := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	return int(today.Sub(due).Hours()/24 + 0.5)
}

// sourceProblem explains a failed Calendar or Notes read, with the real error text.
func (m Model) sourceProblem(name string, err error) []string {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pim.ErrRemindersDenied):
		return []string{warnStyle.Render("Reminders: access needed."),
			"Allow your terminal in", "System Settings > Privacy &", "Security > Reminders, or", "run kiwi doctor in a terminal."}
	case errors.Is(err, pim.ErrCalendarDenied):
		return []string{warnStyle.Render("Calendar: access needed."),
			"Allow your terminal in", "System Settings > Privacy &", "Security > Calendars, or", "run kiwi doctor in a terminal."}
	case errors.Is(err, pim.ErrPermissionDenied):
		return []string{warnStyle.Render(name + ": access needed."),
			"Allow your terminal in", "System Settings > Privacy &", "Security > Automation, or", "run kiwi doctor in a terminal."}
	}
	msg := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(msg); len(r) > 70 {
		msg = string(r[:70]) + "…"
	}
	return []string{warnStyle.Render(name + ": " + msg), dimStyle.Render("run kiwi doctor for details")}
}

// screen renders the current screen, unpainted.
func (m Model) renderScreen() string {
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
