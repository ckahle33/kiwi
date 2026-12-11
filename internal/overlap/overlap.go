// Package overlap warns when two sessions in one worktree appear to be editing the same files.
//
// Git cannot say which session wrote a file, so attribution is a heuristic: a file that becomes
// dirty is attributed to every session that was working when it appeared.
package overlap

import (
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// Overlap is one file attributed to two or more sessions.
type Overlap struct {
	File     string
	Sessions []string
}

// Tracker accumulates attributions across observations.
type Tracker struct {
	seen  bool
	prev  map[string]bool
	attrs map[string]map[string]bool // file -> sessions
}

// NewTracker returns an empty tracker. Its first Observe sets the baseline and attributes nothing.
func NewTracker() *Tracker {
	return &Tracker{prev: map[string]bool{}, attrs: map[string]map[string]bool{}}
}

// Observe records the current dirty files and the sessions currently working.
func (t *Tracker) Observe(dirtyNow []string, working []string) {
	now := map[string]bool{}
	for _, f := range dirtyNow {
		now[f] = true
		if t.seen && !t.prev[f] {
			if t.attrs[f] == nil {
				t.attrs[f] = map[string]bool{}
			}
			for _, s := range working {
				t.attrs[f][s] = true
			}
		}
	}
	t.prev, t.seen = now, true
}

// Overlaps lists files attributed to two or more sessions, sorted by file.
func (t *Tracker) Overlaps() []Overlap {
	var out []Overlap
	for f, ss := range t.attrs {
		if len(ss) < 2 {
			continue
		}
		o := Overlap{File: f}
		for s := range ss {
			o.Sessions = append(o.Sessions, s)
		}
		sort.Strings(o.Sessions)
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out
}

// DirtyFiles lists modified, staged and untracked paths in the worktree at dir.
func DirtyFiles(dir string) ([]string, error) {
	cmd := exec.Command("git", "status", "--porcelain", "-uall")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	var files []string
	for _, l := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if len(l) < 4 {
			continue
		}
		p := l[3:]
		if i := strings.Index(p, " -> "); i >= 0 {
			p = p[i+4:]
		}
		files = append(files, strings.Trim(p, `"`))
	}
	return files, nil
}
