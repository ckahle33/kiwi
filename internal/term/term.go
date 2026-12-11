// Package term wraps a VT emulator so a session's raw output can be shown in a pane.
package term

import (
	"image/color"
	"io"
	"strings"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
)

// Term is a concurrency-safe terminal screen.
type Term struct {
	mu sync.Mutex
	e  *vt.Emulator
}

// New returns a terminal of the given size.
func New(rows, cols int) *Term {
	e := vt.NewEmulator(cols, rows)
	// The emulator answers terminal queries (cursor position, colors) on an
	// internal pipe; it must be drained or Write blocks.
	go io.Copy(io.Discard, e)
	return &Term{e: e}
}

// Write feeds raw process output to the screen.
func (t *Term) Write(p []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.e.Write(p)
}

// Resize changes the screen size.
func (t *Term) Resize(rows, cols int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.e.Resize(cols, rows)
}

// Lines returns the screen as styled (ANSI) lines, one per row.
func (t *Term) Lines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.rows(t.e.Render())
}

// LinesWithCursor is Lines with the cursor cell drawn in reverse video, unless the program hid the cursor.
func (t *Term) LinesWithCursor() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	pos := t.e.CursorPosition()
	cell := t.e.CellAt(pos.X, pos.Y)
	if t.e.CursorHidden() || cell == nil {
		return t.rows(t.e.Render())
	}
	orig := cell.Clone()
	c := cell.Clone()
	if c.Content == "" {
		c.Content = " "
	}
	c.Style.Attrs |= uv.AttrReverse
	t.e.SetCell(pos.X, pos.Y, c)
	out := t.rows(t.e.Render())
	t.e.SetCell(pos.X, pos.Y, orig)
	return out
}

// PlainLines returns the screen as unstyled text, one per row.
func (t *Term) PlainLines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.rows(t.e.String())
}

func (t *Term) rows(s string) []string {
	h := t.e.Height()
	l := strings.Split(s, "\n")
	for len(l) < h {
		l = append(l, "")
	}
	return l[:h]
}

// Cursor returns the zero-based cursor row and column.
func (t *Term) Cursor() (row, col int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.e.CursorPosition()
	return p.Y, p.X
}

// Close stops the emulator's internal pipes.
func (t *Term) Close() { t.e.Close() }

// SetColors sets the default foreground and background, which programs learn when they ask the terminal.
func (t *Term) SetColors(fg, bg color.Color) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.e.SetDefaultForegroundColor(fg)
	t.e.SetDefaultBackgroundColor(bg)
}

// Background is the default background color.
func (t *Term) Background() color.Color {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.e.BackgroundColor()
}
