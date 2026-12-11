package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"kiwi/internal/detect"
)

// Tokyo Night (night variant).
const (
	colBG        = "#1a1b26"
	colFG        = "#c0caf5"
	colBorder    = "#3b4261"
	colSelection = "#283457"
	colComment   = "#565f89"
	colBlue      = "#7aa2f7"
	colGreen     = "#9ece6a"
	colOrange    = "#ff9e64"
	colRed       = "#f7768e"
)

var (
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(colBorder)).Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colBlue))
	dimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color(colComment))
	warnStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colOrange))
	accent     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colBlue))
	reverse    = lipgloss.NewStyle().Background(lipgloss.Color(colSelection)).Foreground(lipgloss.Color(colFG)).Bold(true) // selected row
	cursorBar  = accent.Render("▌")
)

// stateStyle colors a session state: green working, muted idle, orange needs you, red quota.
func stateStyle(s detect.State) lipgloss.Style {
	switch s {
	case detect.Working:
		return lipgloss.NewStyle().Foreground(lipgloss.Color(colGreen))
	case detect.NeedsYou:
		return warnStyle
	case detect.QuotaHit:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colRed))
	}
	return dimStyle
}

// sgr returns the escape sequence a style emits before its text (empty when colors are off).
func sgr(s lipgloss.Style) string {
	pre, _, _ := strings.Cut(s.Render("\x00"), "\x00")
	return pre
}

// View paints the current screen on the theme background, filling the whole window.
func (m Model) View() string {
	return paint(m.renderScreen(), m.width, m.height)
}

// paint pads every line to w columns on the theme background and re-applies it after any reset in the
// content, so styled segments and embedded terminal output never reveal the terminal's own background.
func paint(view string, w, h int) string {
	bg := sgr(lipgloss.NewStyle().Background(lipgloss.Color(colBG)))
	base := bg + sgr(lipgloss.NewStyle().Foreground(lipgloss.Color(colFG)))
	lines := strings.Split(view, "\n")
	out := make([]string, h)
	for i := range out {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(lines[i], w, "")
		}
		if pad := w - lipgloss.Width(l); pad > 0 {
			l += strings.Repeat(" ", pad)
		}
		for _, reset := range []string{"\x1b[0m", "\x1b[m", "\x1b[49m"} {
			l = strings.ReplaceAll(l, reset, reset+base)
		}
		out[i] = base + l
	}
	return strings.Join(out, "\n")
}
