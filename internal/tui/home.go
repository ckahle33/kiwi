package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"kiwi/internal/detect"
	"kiwi/internal/pim"
)

// agentRowTop is the row of the first agent in the home screen's centre column (a title row is above it).
const agentRowTop = 1

// homeClick handles a left click at (x, y) inside the home screen's centre column.
func (m Model) homeClick(x, y int) Model {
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

func (m Model) agentLines(inner int) []string {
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
		rows = append(rows, ansi.Truncate(row, inner, "…"))
	}
	return rows
}

// rightPane is the Today / Reminders / Notes column. Lines are wrapped to the box here, not by the box,
// so the row of each note is known exactly and mouse clicks can be matched to it.
func (m Model) rightPane() (lines []string, notesAt int, notes []pim.Note) {
	_, _, rw := m.layout()
	return m.rightPaneW(max(rw-4, 10))
}

// rightPaneW is rightPane for a given text width, so the same column can sit beside a session.
func (m Model) rightPaneW(inner int) (lines []string, notesAt int, notes []pim.Note) {
	wrap := lipgloss.NewStyle().Width(inner)
	add := func(ls ...string) {
		for _, l := range ls {
			lines = append(lines, strings.Split(wrap.Render(l), "\n")...)
		}
	}
	if m.deps.PIM == nil {
		add(dimStyle.Render("Calendar and Notes are not connected."))
		return lines, -1, nil
	}
	events, notes, _ := m.deps.PIM.Snapshot()
	evErr, noteErr := m.deps.PIM.Errors()
	add(titleStyle.Render("Today"))
	for _, e := range events {
		when := e.Start.Format("15:04")
		if e.AllDay {
			when = "all day"
		}
		add(fmt.Sprintf("%s %s", when, e.Title))
	}
	if len(events) == 0 && evErr == nil {
		add(dimStyle.Render("nothing scheduled"))
	}
	add(m.sourceProblem("Calendar", evErr)...)
	add(m.reminderLines(inner)...)
	add("", titleStyle.Render("Notes"))
	notesAt = len(lines)
	for i, n := range notes {
		row := "▸ " + clip(n.Title, inner-2)
		if m.focus == FocusRight && i == m.noteCursor {
			row = cursorBar + reverse.Render(clip(n.Title, inner-2))
		}
		lines = append(lines, row)
	}
	if !errors.Is(noteErr, pim.ErrNotesFolderMissing) {
		if m.askNote {
			add(titleStyle.Render("Note title"), cursorBar+" "+m.noteText+accent.Render("█"), dimStyle.Render("enter create · esc cancel"))
		} else {
			lines = append(lines, dimStyle.Render("[+ New note]"))
		}
	}
	if len(notes) == 0 && noteErr == nil {
		add(dimStyle.Render("no notes in the kiwi folder yet"))
	}
	add(m.sourceProblem("Notes", noteErr)...)
	return lines, notesAt, notes
}

const maxReminders = 6

// reminderLines is the Reminders section: incomplete reminders due today or overdue, oldest first.
func (m Model) reminderLines(inner int) []string {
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
		line, when := "☐ "+r.Title, ""
		switch {
		case r.Overdue(now):
			plain, styled := "overdue", warnStyle
			if d := daysLate(r, now); d > 0 {
				plain = fmt.Sprintf("overdue %dd", d)
			}
			when = styled.Render(plain)
			if lipgloss.Width(line)+2+len(plain) > inner { // would wrap mid-label: put it on its own line
				out = append(out, line, "  "+when)
				continue
			}
		case r.HasTime:
			when = dimStyle.Render(r.Due.Format("15:04"))
		}
		if when != "" {
			line += "  " + when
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
	case errors.Is(err, pim.ErrNotesFolderMissing):
		return []string{warnStyle.Render("No Notes folder named \"kiwi\"."), "Press c to create it (Tab to this box first when you are not on the home screen). Notes in it show here; enter opens one in the Notes app."}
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

// homeLines is the home screen's centre column: every agent with its status, and a button to add one.
func (m Model) homeLines(inner int) []string {
	lines := []string{titleStyle.Render("Agents")}
	lines = append(lines, m.agentLines(inner)...)
	lines = append(lines, "", "[+ New agent]")
	if m.notice != "" {
		lines = append(lines, "", warnStyle.Render(m.notice))
	}
	return lines
}
