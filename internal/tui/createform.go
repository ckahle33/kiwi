package tui

import (
	"fmt"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"kiwi/internal/session"
)

// Form fields, in tab order. The two buttons are fields so keyboard and mouse share one focus model.
const (
	fieldName = iota
	fieldBranch
	fieldSetup
	fieldChain
	fieldCreate
	fieldCancel
	fieldCount
)

// Layout used by both rendering and mouse hit-testing.
const (
	formFieldTop    = 2 // row of the first field's label
	formFieldStride = 3 // label, input, hint
	formButtonsRow  = formFieldTop + formFieldStride*4
)

var allTools = []string{"claude", "codex", "gemini"}

var nameOK = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type createForm struct {
	name, branch, setup string
	chain               []string // selected tools, in failover order
	chainCur            int      // highlighted tool in the chooser
	idx                 int
	err                 string
}

func newCreateForm() *createForm { return &createForm{chain: append([]string(nil), allTools...)} }

func splitList(s, sep string) []string {
	var out []string
	for _, p := range strings.Split(s, sep) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (f *createForm) text() *string {
	switch f.idx {
	case fieldName:
		return &f.name
	case fieldBranch:
		return &f.branch
	case fieldSetup:
		return &f.setup
	}
	return nil
}

func (f *createForm) toggle(tool string) {
	for i, t := range f.chain {
		if t == tool {
			f.chain = append(f.chain[:i], f.chain[i+1:]...)
			return
		}
	}
	f.chain = append(f.chain, tool)
}

func (f *createForm) validate() string {
	switch name := strings.TrimSpace(f.name); {
	case name == "":
		return "Name is required."
	case !nameOK.MatchString(name):
		return "Use letters, digits, - and _ in the name (it becomes a folder name)."
	case len(f.chain) == 0:
		return "Pick at least one tool for the model order."
	}
	return ""
}

func (m Model) submitForm() Model {
	f := m.form
	if f.err = f.validate(); f.err != "" {
		return m
	}
	err := CreateAgent(m.deps, NewAgent{Project: m.tab, Name: strings.TrimSpace(f.name), Branch: strings.TrimSpace(f.branch),
		Setup: splitList(f.setup, "|"), Chain: f.chain})
	if err != nil {
		f.err = err.Error()
		return m
	}
	m.screen, m.form = ScreenHome, nil
	m.cursor = len(m.agents()) - 1
	return m
}

func (m Model) cancelForm() Model { m.screen, m.form = ScreenHome, nil; return m }

func (m Model) formKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.form == nil {
		m.form = newCreateForm()
	}
	f := m.form
	if f.text() == nil && k.Type == tea.KeyRunes && len(k.Runes) == 1 { // vim keys, except where letters are typed
		switch k.Runes[0] {
		case 'j':
			k = tea.KeyMsg{Type: tea.KeyDown}
		case 'k':
			k = tea.KeyMsg{Type: tea.KeyUp}
		case 'h':
			k = tea.KeyMsg{Type: tea.KeyLeft}
		case 'l':
			k = tea.KeyMsg{Type: tea.KeyRight}
		case 'q':
			k = tea.KeyMsg{Type: tea.KeyEsc}
		}
	}
	switch k.Type {
	case tea.KeyEsc:
		return m.cancelForm(), nil
	case tea.KeyTab, tea.KeyDown:
		f.idx = (f.idx + 1) % fieldCount
		return m, nil
	case tea.KeyShiftTab, tea.KeyUp:
		f.idx = (f.idx + fieldCount - 1) % fieldCount
		return m, nil
	}
	switch {
	case f.text() != nil:
		t := f.text()
		switch k.Type {
		case tea.KeyEnter:
			f.idx++
		case tea.KeyBackspace:
			if r := []rune(*t); len(r) > 0 {
				*t = string(r[:len(r)-1])
			}
		case tea.KeySpace:
			*t += " "
		case tea.KeyRunes:
			*t += string(k.Runes)
		}
	case f.idx == fieldChain:
		switch k.Type {
		case tea.KeyLeft:
			f.chainCur = max(f.chainCur-1, 0)
		case tea.KeyRight:
			f.chainCur = min(f.chainCur+1, len(allTools)-1)
		case tea.KeySpace:
			f.toggle(allTools[f.chainCur])
		case tea.KeyEnter:
			f.idx++
		}
	case f.idx == fieldCreate, f.idx == fieldCancel:
		switch k.Type {
		case tea.KeyLeft:
			f.idx = fieldCreate
		case tea.KeyRight:
			f.idx = fieldCancel
		case tea.KeyEnter, tea.KeySpace:
			if f.idx == fieldCancel {
				return m.cancelForm(), nil
			}
			return m.submitForm(), nil
		}
	}
	return m, nil
}

// formClick handles a left click at (x, y).
func (m Model) formClick(x, y int) Model {
	if m.form == nil {
		return m
	}
	f := m.form
	if y == formButtonsRow {
		switch {
		case x >= 2 && x < 12:
			f.idx = fieldCreate
			return m.submitForm()
		case x >= 14 && x < 24:
			return m.cancelForm()
		}
		return m
	}
	for i := 0; i < fieldChain+1; i++ {
		top := formFieldTop + formFieldStride*i
		if y >= top && y < top+formFieldStride {
			f.idx = i
			return m
		}
	}
	return m
}

func (f *createForm) input(field int, value, placeholder string) string {
	if f.idx != field {
		if value == "" {
			return "  " + dimStyle.Render(placeholder)
		}
		return "  " + value
	}
	if value == "" {
		return cursorBar + " " + accent.Render("█") + dimStyle.Render(placeholder)
	}
	return cursorBar + " " + value + accent.Render("█")
}

func (f *createForm) chainRow() string {
	var parts []string
	for i, t := range allTools {
		box := "[ ]"
		for pos, c := range f.chain {
			if c == t {
				box = fmt.Sprintf("[%d]", pos+1)
			}
		}
		label := box + " " + t
		if !available(session.Tool(t)) {
			label += dimStyle.Render(" (not installed)")
		}
		if f.idx == fieldChain && f.chainCur == i {
			label = reverse.Render(label)
		}
		parts = append(parts, label)
	}
	lead := "  "
	if f.idx == fieldChain {
		lead = cursorBar + " "
	}
	return lead + strings.Join(parts, "   ")
}

func (m Model) createView(inner int) string {
	f := m.form
	if f == nil {
		f = newCreateForm()
	}
	label := func(field int, s string) string {
		if f.idx == field {
			return "  " + accent.Render(s)
		}
		return "  " + titleStyle.Render(s)
	}
	hint := func(s string) string { return "  " + dimStyle.Render(clip(s, max(inner-2, 8))) }
	btn := func(field int, s string) string {
		if f.idx == field {
			return reverse.Render(s)
		}
		return s
	}
	lines := []string{titleStyle.Render("  New agent"), "",
		label(fieldName, "Name"), f.input(fieldName, f.name, "e.g. docs"), hint("Becomes the worktree folder name."),
		label(fieldBranch, "Branch"), f.input(fieldBranch, f.branch, "same as name"), hint("Created from the current HEAD if it does not exist yet."),
		label(fieldSetup, "Setup commands"), f.input(fieldSetup, f.setup, "e.g. npm install | cp ../.dev.vars ."), hint("Run once in the new worktree. Separate commands with |"),
		label(fieldChain, "Model order"), f.chainRow(), hint("←/→ choose · space toggles · the order you pick is the failover order"),
		"  " + btn(fieldCreate, "[ Create ]") + "  " + btn(fieldCancel, "[ Cancel ]"), ""}
	if f.err != "" {
		lines = append(lines, "  "+warnStyle.Render(f.err), "")
	}
	lines = append(lines, "  "+dimStyle.Render("tab / shift+tab move · enter next · esc cancel · click works too · outside text fields: j k h l move, q cancels"))
	return strings.Join(lines, "\n")
}
