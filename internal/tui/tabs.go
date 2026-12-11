package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"kiwi/internal/config"
	"kiwi/internal/detect"
)

// tabState is where you were in a project, restored when you come back to its tab.
type tabState struct {
	screen      Screen
	current     string
	pane        *Pane
	sel, cursor int
}

// visibleProjects are the projects that have a tab, in order.
func (m Model) visibleProjects() []config.Project {
	var out []config.Project
	for _, p := range m.deps.Config.Projects {
		if !p.Hidden {
			out = append(out, p)
		}
	}
	return out
}

// agents are the agents of the current tab's project.
func (m Model) agents() []config.Agent { return m.deps.Config.AgentsIn(m.tab) }

// keyOf is the session-manager key of the current project's agent called name.
func (m Model) keyOf(name string) string {
	for _, a := range m.agents() {
		if a.Name == name {
			return a.Key()
		}
	}
	return name
}

// saveConfig writes the config, ignoring failures: the in-memory state stays right for this run.
func (m Model) saveConfig() {
	if m.deps.ConfigPath != "" {
		_ = m.deps.Config.Save(m.deps.ConfigPath)
	}
}

// switchTo shows project name, remembering where you were in the current one.
func (m Model) switchTo(name string) Model {
	if name == m.tab {
		return m
	}
	if m.tabs == nil {
		m.tabs = map[string]tabState{}
	}
	st := tabState{screen: m.screen, current: m.current, pane: m.openPane, sel: m.sel, cursor: m.cursor}
	if st.screen == ScreenCreate {
		st.screen = ScreenHome
	}
	m.tabs[m.tab] = st
	m.tab = name
	next, ok := m.tabs[name]
	if !ok {
		next = tabState{screen: ScreenHome}
	}
	m.screen, m.current, m.openPane, m.sel, m.cursor = next.screen, next.current, next.pane, next.sel, next.cursor
	m.asking, m.form, m.focus, m.notice = false, nil, FocusCenter, ""
	if m.screen == ScreenSession {
		if m.openPane == nil {
			m.screen = ScreenAgent
		} else {
			m.fitOpenPane()
		}
	}
	return m
}

// switchTab moves d tabs left or right, stopping at the ends.
func (m Model) switchTab(d int) Model {
	ps := m.visibleProjects()
	for i, p := range ps {
		if p.Name == m.tab {
			return m.switchTo(ps[min(max(i+d, 0), len(ps)-1)].Name)
		}
	}
	return m
}

// cycleTab moves to the next tab, wrapping from the last to the first.
func (m Model) cycleTab() Model {
	ps := m.visibleProjects()
	for i, p := range ps {
		if p.Name == m.tab {
			return m.switchTo(ps[(i+1)%len(ps)].Name)
		}
	}
	return m
}

// digitsSwitchTabs reports whether 1-9 jump to a tab: everywhere except where they would be typed (a
// live session, the new-session prompt, the new-agent form and the new-note title).
func (m Model) digitsSwitchTabs() bool {
	if m.sessionHasKeys() {
		return false
	}
	switch m.focus {
	case FocusCenter:
		return m.screen != ScreenCreate && !(m.screen == ScreenAgent && m.asking)
	case FocusRight:
		return !m.askNote
	}
	return true
}

// closeTab stops the current project's sessions and hides its tab; its agents and worktrees stay.
func (m Model) closeTab() Model {
	ps := m.visibleProjects()
	if len(ps) <= 1 {
		m.notice = "This is the last project tab; kiwi keeps one open."
		return m
	}
	if mg := m.mgr(); mg != nil {
		for _, a := range m.agents() {
			for _, p := range mg.Panes(a.Key()) {
				mg.Close(p)
			}
		}
	}
	closing, next := m.tab, ""
	for i, p := range ps {
		if p.Name == closing {
			if i > 0 {
				next = ps[i-1].Name
			} else {
				next = ps[i+1].Name
			}
		}
	}
	m.deps.Config.SetHidden(closing, true)
	m.saveConfig()
	m = m.switchTo(next)
	delete(m.tabs, closing)
	return m
}

// addProject opens a tab for the git repository containing dir.
func (m Model) addProject(dir string) (Model, error) {
	if strings.HasPrefix(dir, "~/") {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, dir[2:])
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return m, errors.New("not a git repository")
	}
	p := m.deps.Config.ProjectFor(strings.TrimSpace(string(out)))
	m.deps.Config.SetHidden(p.Name, false)
	m.saveConfig()
	return m.switchTo(p.Name), nil
}

// projectKey edits the new-project prompt.
func (m Model) projectKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEsc:
		m.askProject, m.projectErr = false, ""
	case tea.KeyEnter:
		next, err := m.addProject(strings.TrimSpace(m.projectText))
		if err != nil {
			m.projectErr = err.Error()
			return m, nil
		}
		next.askProject, next.projectErr = false, ""
		return next, nil
	case tea.KeyBackspace:
		if r := []rune(m.projectText); len(r) > 0 {
			m.projectText = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		m.projectText += " "
	case tea.KeyRunes:
		m.projectText += string(k.Runes)
	}
	return m, nil
}

// tabBadge summarises a project's sessions: "!" when one needs you, "●" when any is running.
func (m Model) tabBadge(project string) (plain, styled string) {
	running := false
	for _, a := range m.deps.Config.AgentsIn(project) {
		if m.deps.Sessions == nil || m.deps.Sessions.Count(a.Key()) == 0 {
			continue
		}
		running = true
		if st := m.deps.Sessions.Status(a.Key()); st == detect.NeedsYou || st == detect.QuotaHit {
			return " !", " " + warnStyle.Render("!")
		}
	}
	if running {
		return " ●", " " + stateStyle(detect.Working).Render("●")
	}
	return "", ""
}

// tabSpan is where a tab sits on the tab row; name "" is the new-project button.
type tabSpan struct {
	name       string
	start, end int
}

// tabRow draws the project tabs and returns where each one is, for clicks.
func (m Model) tabRow() (string, []tabSpan) {
	var b strings.Builder
	var spans []tabSpan
	x := 0
	for i, p := range m.visibleProjects() {
		plainBadge, badge := m.tabBadge(p.Name)
		num := ""
		if i < 9 {
			num = fmt.Sprintf("%d ", i+1)
		}
		plain := " " + num + p.Name + plainBadge + " "
		var label string
		if p.Name == m.tab {
			label = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color(colSelection)).Foreground(lipgloss.Color(colBlue)).Render(" "+num+p.Name) + badge + reverse.Render(" ")
		} else {
			label = dimStyle.Render(" "+num+p.Name) + badge + " "
		}
		w := lipgloss.Width(plain)
		spans = append(spans, tabSpan{p.Name, x, x + w})
		b.WriteString(label + dimStyle.Render("│"))
		x += w + 1
	}
	spans = append(spans, tabSpan{"", x, x + 3})
	b.WriteString(accent.Render(" + "))
	return b.String(), spans
}

// tabClick switches to the tab at column x, or starts adding a project from the + button.
func (m Model) tabClick(x int) Model {
	_, spans := m.tabRow()
	for _, s := range spans {
		if x >= s.start && x < s.end {
			if s.name == "" {
				m.askProject, m.projectText, m.projectErr = true, "", ""
				return m
			}
			return m.switchTo(s.name)
		}
	}
	return m
}
