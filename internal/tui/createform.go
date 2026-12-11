package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

var formLabels = [4]string{"Name", "Branch (blank = same as name)", "Setup commands, separated by |", "Model chain, comma separated"}

type createForm struct {
	vals [4]string
	idx  int
	err  string
}

func newCreateForm() *createForm {
	return &createForm{vals: [4]string{"", "", "", "claude,codex,gemini"}}
}

func splitList(s, sep string) []string {
	var out []string
	for _, p := range strings.Split(s, sep) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (m Model) formKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.form == nil {
		m.form = newCreateForm()
	}
	f := m.form
	switch k.Type {
	case tea.KeyEsc:
		m.screen, m.form = ScreenHome, nil
	case tea.KeyTab, tea.KeyDown:
		f.idx = (f.idx + 1) % len(f.vals)
	case tea.KeyShiftTab, tea.KeyUp:
		f.idx = (f.idx + len(f.vals) - 1) % len(f.vals)
	case tea.KeyBackspace:
		if v := []rune(f.vals[f.idx]); len(v) > 0 {
			f.vals[f.idx] = string(v[:len(v)-1])
		}
	case tea.KeyEnter:
		if f.idx < len(f.vals)-1 {
			f.idx++
			break
		}
		err := CreateAgent(m.deps, NewAgent{Name: strings.TrimSpace(f.vals[0]), Branch: strings.TrimSpace(f.vals[1]),
			Setup: splitList(f.vals[2], "|"), Chain: splitList(f.vals[3], ",")})
		if err != nil {
			f.err = err.Error()
			break
		}
		m.screen, m.form = ScreenHome, nil
		m.cursor = len(m.deps.Config.Agents) - 1
	case tea.KeyRunes, tea.KeySpace:
		f.vals[f.idx] += string(k.Runes)
		if k.Type == tea.KeySpace {
			f.vals[f.idx] += " "
		}
	}
	return m, nil
}

func (m Model) createView() string {
	f := m.form
	if f == nil {
		f = newCreateForm()
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("New agent") + "\n\n")
	for i, l := range formLabels {
		cur := " "
		if i == f.idx {
			cur = ">"
		}
		fmt.Fprintf(&b, "%s %s\n  %s\n\n", cur, dimStyle.Render(l), f.vals[i])
	}
	if f.err != "" {
		b.WriteString(warnStyle.Render(f.err) + "\n\n")
	}
	b.WriteString(dimStyle.Render("tab next field · enter on the last field creates · esc cancels"))
	return b.String()
}
