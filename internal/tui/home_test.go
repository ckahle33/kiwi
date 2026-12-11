package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"kiwi/internal/config"
	"kiwi/internal/detect"
	"kiwi/internal/pim"
)

type fakeSessions struct {
	counts map[string]int
	states map[string]detect.State
}

func (f fakeSessions) Count(agent string) int           { return f.counts[agent] }
func (f fakeSessions) Status(agent string) detect.State { return f.states[agent] }

type deniedProvider struct{}

func (deniedProvider) Today(context.Context) ([]pim.Event, error) {
	return nil, pim.ErrPermissionDenied
}
func (deniedProvider) Notes(context.Context) ([]pim.Note, error) { return nil, pim.ErrPermissionDenied }

type okProvider struct{}

func (okProvider) Today(context.Context) ([]pim.Event, error) {
	return []pim.Event{{Title: "Creator call", Start: time.Date(2026, 12, 11, 14, 30, 0, 0, time.Local)}}, nil
}
func (okProvider) Notes(context.Context) ([]pim.Note, error) {
	return []pim.Note{{ID: "1", Title: "workbench ideas"}}, nil
}

func newModel(t *testing.T, p pim.Provider) Model {
	t.Helper()
	cfg := &config.Config{Agents: []config.Agent{{Name: "docs"}, {Name: "deploy"}, {Name: "login"}}}
	cache := pim.NewCache(p, 0)
	cache.Refresh(context.Background())
	sm := fakeSessions{
		counts: map[string]int{"docs": 2, "deploy": 1},
		states: map[string]detect.State{"docs": detect.Working, "deploy": detect.NeedsYou},
	}
	m := New(Deps{Config: cfg, ConfigPath: t.TempDir() + "/a.json", PIM: cache, Sessions: sm}).(Model)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return next.(Model)
}

func click(m Model, x, y int) Model {
	next, _ := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	return next.(Model)
}

func TestHomeListsAgentsWithStatusAndSessionCount(t *testing.T) {
	v := newModel(t, okProvider{}).View()
	for _, want := range []string{"docs", "2 sessions", "working", "deploy", "1 session", "needs you", "login", "Creator call", "workbench ideas", "+ New agent"} {
		if !strings.Contains(v, want) {
			t.Errorf("home missing %q:\n%s", want, v)
		}
	}
}

func TestClickAgentOpensAgentView(t *testing.T) {
	m := clickIn(newModel(t, okProvider{}), 2, agentRowTop+1) // second agent: deploy
	if m.screen != ScreenAgent || m.current != "deploy" {
		t.Fatalf("screen=%v current=%q", m.screen, m.current)
	}
}

func TestEscStepsBackFromThePromptToTheListAndThenHome(t *testing.T) {
	m := clickIn(newModel(t, okProvider{}), 2, agentRowTop)
	if !m.asking {
		t.Fatal("entering an agent should open the prompt")
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != ScreenAgent || m.asking {
		t.Fatalf("first esc: screen=%v asking=%v", m.screen, m.asking)
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != ScreenHome {
		t.Fatalf("second esc: screen = %v", m.screen)
	}
}

func TestNewAgentButtonOpensCreateForm(t *testing.T) {
	m := clickIn(newModel(t, okProvider{}), 2, agentRowTop+3+1) // button sits one row below the 3 agents
	if m.screen != ScreenCreate {
		t.Fatalf("screen = %v", m.screen)
	}
	m2, _ := newModel(t, okProvider{}).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m2.(Model).screen != ScreenCreate {
		t.Fatal("'n' did not open the form")
	}
}

func TestPermissionDeniedShowsGrantAccessMessage(t *testing.T) {
	v := newModel(t, deniedProvider{}).View()
	if !strings.Contains(v, "System Settings") {
		t.Errorf("no grant-access hint:\n%s", v)
	}
	if !strings.Contains(v, "docs") || !strings.Contains(v, "deploy") {
		t.Errorf("agents missing when access denied:\n%s", v)
	}
}

type brokenProvider struct{}

func (brokenProvider) Today(context.Context) ([]pim.Event, error) {
	return nil, errors.New("Calendar got an error: Application isn't running. (-600)")
}
func (brokenProvider) Notes(context.Context) ([]pim.Note, error) {
	return nil, errors.New("signal: killed")
}

func TestHomeShowsTheRealErrorForEachSource(t *testing.T) {
	v := newModel(t, brokenProvider{}).View()
	for _, want := range []string{"Calendar:", "-600", "Notes:", "signal: killed"} {
		if !strings.Contains(v, want) {
			t.Errorf("home missing %q:\n%s", want, v)
		}
	}
}

type allDayProvider struct{}

func (allDayProvider) Today(context.Context) ([]pim.Event, error) {
	return []pim.Event{{Title: "Christmas Eve", AllDay: true}, {Title: "Creator call", Start: time.Date(2026, 12, 11, 14, 30, 0, 0, time.Local)}}, nil
}
func (allDayProvider) Notes(context.Context) ([]pim.Note, error) { return nil, nil }

func TestHomeShowsAllDayEventsAsSuch(t *testing.T) {
	v := newModel(t, allDayProvider{}).View()
	if !strings.Contains(v, "all day Christmas Eve") || !strings.Contains(v, "14:30 Creator call") {
		t.Fatalf("home:\n%s", v)
	}
}

type calendarDeniedProvider struct{}

func (calendarDeniedProvider) Today(context.Context) ([]pim.Event, error) {
	return nil, pim.ErrCalendarDenied
}
func (calendarDeniedProvider) Notes(context.Context) ([]pim.Note, error) {
	return []pim.Note{{Title: "workbench ideas"}}, nil
}

func TestCalendarDeniedPointsAtTheCalendarsPaneAndNotesStillShow(t *testing.T) {
	v := newModel(t, calendarDeniedProvider{}).View()
	if !strings.Contains(v, "Calendars") || !strings.Contains(v, "workbench ideas") {
		t.Fatalf("home:\n%s", v)
	}
}

type remindersProvider struct {
	okProvider
	items []pim.Reminder
	err   error
}

func (r remindersProvider) Reminders(context.Context) ([]pim.Reminder, error) { return r.items, r.err }

func midnight(daysAgo int) time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d-daysAgo, 0, 0, 0, 0, time.Local)
}

func TestHomeListsRemindersOverdueFirstWithHowLateTheyAre(t *testing.T) {
	v := newModel(t, remindersProvider{items: []pim.Reminder{
		{Title: "Order the thing", Due: midnight(3)},
		{Title: "Water the plant", Due: midnight(0)},
	}}).View()
	for _, want := range []string{"Reminders", "☐ Order the thing", "overdue 3d", "☐ Water the plant"} {
		if !strings.Contains(v, want) {
			t.Errorf("home missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Water the plant  overdue") || strings.Index(v, "Order the thing") > strings.Index(v, "Water the plant") {
		t.Errorf("an on-time reminder is marked overdue, or the order is wrong:\n%s", v)
	}
}

func TestHomeCapsRemindersAndSaysHowManyMore(t *testing.T) {
	var items []pim.Reminder
	for i := 1; i <= 9; i++ {
		items = append(items, pim.Reminder{Title: fmt.Sprintf("task %d", i), Due: midnight(i)})
	}
	v := newModel(t, remindersProvider{items: items}).View()
	if !strings.Contains(v, "task 6") || strings.Contains(v, "task 7") || !strings.Contains(v, "+3 more") {
		t.Fatalf("home:\n%s", v)
	}
}

func TestHomeSaysWhenNothingIsDueAndHidesTheSectionForProvidersWithoutReminders(t *testing.T) {
	if v := newModel(t, remindersProvider{}).View(); !strings.Contains(v, "Reminders") || !strings.Contains(v, "nothing due") {
		t.Fatalf("empty reminders:\n%s", v)
	}
	if v := newModel(t, okProvider{}).View(); strings.Contains(v, "Reminders") {
		t.Fatalf("section shown although the provider has no reminders:\n%s", v)
	}
}

func TestRemindersDeniedPointsAtTheRemindersPane(t *testing.T) {
	v := newModel(t, remindersProvider{err: pim.ErrRemindersDenied}).View()
	if !strings.Contains(v, "Security > Reminders") || !strings.Contains(v, "workbench ideas") {
		t.Fatalf("home:\n%s", v)
	}
}

type notesProvider struct {
	okProvider
	opened  []string
	created int
	missing bool
	made    []string
}

func (n *notesProvider) Notes(context.Context) ([]pim.Note, error) {
	if n.missing {
		return nil, pim.ErrNotesFolderMissing
	}
	return []pim.Note{{ID: "id-1", Title: "workbench ideas"}, {ID: "id-2", Title: "creator list"}}, nil
}
func (n *notesProvider) OpenNote(ctx context.Context, id string) error {
	n.opened = append(n.opened, id)
	return nil
}
func (n *notesProvider) CreateNote(ctx context.Context, title string) (string, error) {
	n.made = append(n.made, title)
	return "new-id", nil
}
func (n *notesProvider) CreateNotesFolder(ctx context.Context) error { n.created++; return nil }

func runCmd(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	next, _ := m.Update(cmd())
	return next.(Model)
}

func TestTabFocusesNotesAndEnterOpensTheNoteInTheNotesApp(t *testing.T) {
	p := &notesProvider{}
	m := newModel(t, p)
	m = key(m, tea.KeyMsg{Type: tea.KeyTab})
	m = key(m, runes("j"))
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runCmd(next.(Model), cmd)
	if m.focus != FocusRight {
		t.Fatalf("focus = %v", m.focus)
	}
	if len(p.opened) != 1 || p.opened[0] != "id-2" {
		t.Fatalf("opened = %v", p.opened)
	}
	if m.screen != ScreenHome {
		t.Fatalf("opening a note should not leave the home screen: %v", m.screen)
	}
	m = key(m, tea.KeyMsg{Type: tea.KeyTab})
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if next.(Model).screen != ScreenAgent || cmd != nil && len(p.opened) != 1 {
		t.Fatalf("tab back to agents, then enter should open an agent: screen=%v", next.(Model).screen)
	}
}

func TestClickingANoteOpensIt(t *testing.T) {
	p := &notesProvider{}
	m := newModel(t, p)
	y := -1
	for i, line := range strings.Split(m.View(), "\n") {
		if strings.Contains(line, "creator list") {
			y = i
		}
	}
	if y < 0 {
		t.Fatalf("note not on screen:\n%s", m.View())
	}
	next, cmd := m.Update(tea.MouseMsg{X: 70, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	runCmd(next.(Model), cmd)
	if len(p.opened) != 1 || p.opened[0] != "id-2" {
		t.Fatalf("opened = %v (clicked row %d)", p.opened, y)
	}
}

func TestMissingKiwiFolderOffersToCreateIt(t *testing.T) {
	p := &notesProvider{missing: true}
	m := newModel(t, p)
	if v := m.View(); !strings.Contains(v, "kiwi") || !strings.Contains(v, "Press c") {
		t.Fatalf("home:\n%s", v)
	}
	next, cmd := m.Update(runes("c"))
	runCmd(next.(Model), cmd)
	if p.created != 1 {
		t.Fatalf("created = %d", p.created)
	}
}
