// Package tui is the Bubble Tea interface: a home screen and a per-agent session view.
package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"kiwi/internal/config"
	"kiwi/internal/detect"
	"kiwi/internal/pim"
)

// Screen is which view is showing.
type Screen int

const (
	ScreenHome    Screen = iota
	ScreenAgent          // list of one agent's sessions
	ScreenSession        // one session, full screen
	ScreenCreate         // the form itself arrives in a later task
)

// SessionManager is what the UI needs to know about running sessions.
// SessionManager is what the home screen needs to know about running sessions.
type SessionManager interface {
	Count(agent string) int
	Status(agent string) detect.State
}

// Deps are the model's collaborators.
type Deps struct {
	Config       *config.Config
	ConfigPath   string
	PIM          *pim.Cache
	Repo         string // repository the agents' worktrees come from
	WorktreeRoot string // directory that holds the worktrees
	Sessions     SessionManager
}

// Model is the root Bubble Tea model.
type Model struct {
	deps          Deps
	screen        Screen
	current       string // agent shown in ScreenAgent
	cursor        int    // highlighted agent on the home screen
	focus         Focus  // the area of the screen that has the keyboard
	tab           string // project whose tab is showing
	tabs          map[string]tabState
	askProject    bool // the new-project prompt is open
	projectText   string
	projectErr    string
	sideCursor    int    // highlighted row of the agents sidebar while it has focus
	noteCursor    int    // highlighted note
	askNote       bool   // the new-note title prompt is open in the notes box
	noteText      string // what has been typed into it
	sel           int    // highlighted session in the agent view
	openPane      *Pane  // session shown full screen
	asking        bool   // the new-session prompt is open
	askText       string // what has been typed into it
	notice        string // last error to show in the agent view
	form          *createForm
	confirmQuit   bool
	width, height int
}

// New returns the root model.
func New(d Deps) tea.Model {
	m := Model{deps: d, width: 100, height: 30}
	if d.Config == nil {
		return m
	}
	d.Config.AdoptOldAgents()
	var start config.Project
	switch {
	case d.Repo != "":
		start = d.Config.ProjectFor(d.Repo)
	case len(m.visibleProjects()) > 0:
		start = m.visibleProjects()[0]
	case len(d.Config.Projects) > 0:
		start = d.Config.Projects[0]
	default:
		start = d.Config.ProjectFor("")
	}
	d.Config.SetHidden(start.Name, false)
	m.tab = start.Name
	m.saveConfig()
	return m
}

type pimMsg struct{}

// noteActionMsg reports the result of opening a note or creating the kiwi folder.
type noteActionMsg struct{ err error }

func (m Model) openNoteCmd(n pim.Note) tea.Cmd {
	c := m.deps.PIM
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return noteActionMsg{err: c.OpenNote(ctx, n.ID)}
	}
}

// createNoteCmd makes a note in the kiwi folder, opens it in the Notes app and refreshes the list.
func (m Model) createNoteCmd(title string) tea.Cmd {
	c := m.deps.PIM
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		id, err := c.CreateNote(ctx, title)
		if err != nil {
			return noteActionMsg{err: err}
		}
		_ = c.OpenNote(ctx, id)
		c.Refresh(ctx)
		return pimMsg{}
	}
}

func (m Model) createFolderCmd() tea.Cmd {
	c := m.deps.PIM
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := c.CreateNotesFolder(ctx); err != nil {
			return noteActionMsg{err: err}
		}
		c.Refresh(ctx)
		return pimMsg{}
	}
}

type pollMsg struct{}

func pollCmd(mg *Manager) tea.Cmd {
	return func() tea.Msg {
		time.Sleep(time.Second)
		mg.Poll()
		return pollMsg{}
	}
}

type tickMsg time.Time

func refreshPIM(c *pim.Cache) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second) // long enough to answer a first-run permission dialog
		defer cancel()
		c.Refresh(ctx)
		return pimMsg{}
	}
}

func tick() tea.Cmd {
	return tea.Tick(time.Minute, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Init starts the first Calendar/Notes fetch and the refresh timer.
func (m Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.deps.PIM != nil {
		cmds = append(cmds, refreshPIM(m.deps.PIM), tick())
	}
	if mg := m.mgr(); mg != nil {
		cmds = append(cmds, pollCmd(mg))
	}
	return tea.Batch(cmds...)
}

// Update handles input and messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.fitOpenPane()
	case pollMsg:
		if mg := m.mgr(); mg != nil {
			return m, pollCmd(mg)
		}
	case tickMsg:
		if m.deps.PIM != nil {
			return m, tea.Batch(refreshPIM(m.deps.PIM), tick())
		}
	case tea.MouseMsg:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			return m.click(msg.X, msg.Y)
		}
	case noteActionMsg:
		if msg.err != nil {
			m.notice = msg.err.Error()
		}
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	m = m.normalizeFocus()
	if m.confirmQuit {
		if k.String() == "y" {
			if mg := m.mgr(); mg != nil {
				mg.StopAll()
			}
			return m, tea.Quit
		}
		m.confirmQuit = false
		return m, nil
	}
	if m.askProject {
		return m.projectKey(k)
	}
	switch k.String() {
	case "ctrl+\\":
		return m.cycleTab(), nil
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if m.digitsSwitchTabs() {
			if ps := m.visibleProjects(); int(k.Runes[0]-'1') < len(ps) {
				return m.switchTo(ps[k.Runes[0]-'1'].Name), nil
			}
			return m, nil
		}
	case "ctrl+l", "ctrl+right":
		return m.switchTab(1), nil
	case "ctrl+h", "ctrl+left":
		return m.switchTab(-1), nil
	case "ctrl+t":
		if !m.sessionHasKeys() {
			m.askProject, m.projectText, m.projectErr = true, "", ""
			return m, nil
		}
	case "ctrl+w":
		if !m.sessionHasKeys() {
			return m.closeTab(), nil
		}
	case "ctrl+]":
		return m.cycleFocus(), nil
	case "alt+left":
		return m.moveFocus(-1), nil
	case "alt+right":
		return m.moveFocus(1), nil
	case "tab":
		if m.tabCyclesFocus() {
			return m.cycleFocus(), nil
		}
	}
	switch m.focus {
	case FocusLeft:
		return m.leftKey(k)
	case FocusRight:
		return m.rightKey(k)
	}
	switch m.screen {
	case ScreenHome:
		agents := m.agents()
		n := len(agents)
		switch k.String() {
		case "[":
			return m.switchTab(-1), nil
		case "]":
			return m.switchTab(1), nil
		case "ctrl+c", "q":
			if mg := m.mgr(); mg != nil && mg.Total() > 0 {
				m.confirmQuit = true
				return m, nil
			}
			return m, tea.Quit
		case "d":
			if n > 0 {
				if err := DeleteAgent(m.deps, m.tab, agents[m.cursor].Name, false); err != nil {
					m.notice = err.Error() + " (press D to delete anyway)"
				} else {
					m.cursor = max(min(m.cursor, len(m.agents())-1), 0)
				}
			}
		case "D":
			if n > 0 {
				if err := DeleteAgent(m.deps, m.tab, agents[m.cursor].Name, true); err != nil {
					m.notice = err.Error()
				} else {
					m.cursor = max(min(m.cursor, len(m.agents())-1), 0)
				}
			}
		case "c":
			return m.createFolderIfMissing()
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < n-1 {
				m.cursor++
			}
		case "enter":
			if n > 0 {
				return m.enterAgent(agents[m.cursor].Name), nil
			}
		case "n":
			m.screen, m.form = ScreenCreate, newCreateForm()
		}
	case ScreenAgent:
		return m.agentKey(k)
	case ScreenSession:
		return m.sessionKey(k)
	case ScreenCreate:
		return m.formKey(k)
	default:
		if k.String() == "esc" {
			m.screen = ScreenHome
		}
	}
	return m, nil
}
