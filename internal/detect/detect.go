// Package detect classifies a session's screen: working, idle, needs you, or out of quota.
package detect

import (
	"strings"

	"kiwi/internal/session"
	"kiwi/internal/term"
)

// State is what a session is doing.
type State int

const (
	Working State = iota
	Idle
	NeedsYou
	QuotaHit
)

func (s State) String() string {
	return [...]string{"working", "idle", "needs you", "quota hit"}[s]
}

const (
	screenRows = 40
	screenCols = 120
	bottomRows = 12 // only the last non-blank rows are inspected
)

// Classify renders raw output (the recent tail of a session) and classifies the resulting screen.
func Classify(tool session.Tool, tail []byte) State {
	t := term.New(screenRows, screenCols)
	defer t.Close()
	t.Write(tail)
	return ClassifyScreen(tool, t.PlainLines())
}

// ClassifyScreen classifies an already-rendered plain screen. Precedence: quota, needs you, idle, working.
func ClassifyScreen(tool session.Tool, lines []string) State {
	var bottom []string
	for i := len(lines) - 1; i >= 0 && len(bottom) < bottomRows; i-- {
		if l := strings.TrimRight(lines[i], " "); l != "" {
			bottom = append(bottom, l)
		}
	}
	for _, want := range []State{QuotaHit, NeedsYou, Idle} {
		for _, p := range patterns {
			if p.State != want || p.Tool != tool {
				continue
			}
			for _, l := range bottom {
				if p.Re.MatchString(l) {
					return want
				}
			}
		}
	}
	return Working
}
