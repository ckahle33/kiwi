package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"kiwi/internal/detect"
)

const tokyoBG = "\x1b[48;2;26;27;38m" // #1a1b26

func TestViewIsPaintedWithTokyoNightOnEveryScreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	m, _, _ := listModel(t, map[string]string{"claude": "printf abc; cat"}, 1)
	m.width, m.height = 90, 24
	screens := map[string]func(Model) Model{
		"agent list": func(m Model) Model { return m },
		"session":    func(m Model) Model { return key(m, tea_enter()) },
		"form":       func(m Model) Model { m.screen, m.form = ScreenCreate, newCreateForm(); return m },
		"home":       func(m Model) Model { m.screen = ScreenHome; return m },
	}
	for name, setup := range screens {
		v := setup(m).View()
		lines := strings.Split(v, "\n")
		if len(lines) != 24 {
			t.Errorf("%s: %d lines, want 24", name, len(lines))
		}
		for i, l := range lines {
			if !strings.HasPrefix(l, tokyoBG) {
				t.Errorf("%s line %d does not start with the theme background: %q", name, i, l)
				break
			}
			if w := lipgloss.Width(l); w != 90 {
				t.Errorf("%s line %d is %d wide, want 90", name, i, w)
				break
			}
			// a reset must be followed by the background again, or the terminal's own background shows through
			for _, reset := range []string{"\x1b[0m", "\x1b[m", "\x1b[49m"} {
				rest := l
				for {
					i := strings.Index(rest, reset)
					if i < 0 {
						break
					}
					rest = rest[i+len(reset):]
					if rest != "" && !strings.HasPrefix(rest, tokyoBG) {
						t.Errorf("%s: %q not followed by the background: %q", name, reset, rest[:min(len(rest), 20)])
						break
					}
				}
			}
		}
	}
}

func TestStatesUseDistinctThemeColors(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	seen := map[string]bool{}
	for _, s := range []int{0, 1, 2, 3} {
		seen[stateStyle(stateOf(s)).Render("x")] = true
	}
	if len(seen) < 3 {
		t.Fatalf("states are not visually distinct: %v", seen)
	}
}

func tea_enter() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyEnter} }

func stateOf(i int) detect.State { return detect.State(i) }
