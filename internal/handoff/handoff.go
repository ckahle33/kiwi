// Package handoff builds the context passed to the next tool when a session runs out of quota.
package handoff

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"kiwi/internal/session"
)

const (
	maxDiffBytes = 8000
	maxTailBytes = 3000
)

// NextTool returns the first available tool after current in chain. If current is not in chain, the search starts at the beginning.
func NextTool(chain []session.Tool, current session.Tool, available func(session.Tool) bool) (session.Tool, bool) {
	start := 0
	for i, t := range chain {
		if t == current {
			start = i + 1
			break
		}
	}
	for _, t := range chain[start:] {
		if available(t) {
			return t, true
		}
	}
	return "", false
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[=>()][A-Za-z0-9]?`)

func plain(b []byte) string {
	s := ansi.ReplaceAllString(string(b), "")
	return strings.ReplaceAll(s, "\r", "")
}

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}

// BuildPrompt returns the prompt for the next tool: the task, git status, a capped tracked diff,
// and the end of the previous session's output. Untracked files appear by name only.
func BuildPrompt(dir string, outputTail []byte, task string) (string, error) {
	status, err := runGit(dir, "status", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("git status: %w", err)
	}
	diff, err := runGit(dir, "diff", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git diff: %w", err)
	}
	if len(diff) > maxDiffBytes {
		diff = diff[:maxDiffBytes] + "\n[diff truncated]\n"
	}
	tail := plain(outputTail)
	if len(tail) > maxTailBytes {
		tail = tail[len(tail)-maxTailBytes:]
	}
	var b strings.Builder
	b.WriteString("You are taking over a task from another coding assistant that ran out of quota. Continue from the current state of this working directory.\n\n")
	if task != "" {
		fmt.Fprintf(&b, "Task: %s\n\n", task)
	}
	fmt.Fprintf(&b, "Files changed so far (git status):\n%s\n", status)
	fmt.Fprintf(&b, "Tracked changes (git diff HEAD):\n%s\n", diff)
	fmt.Fprintf(&b, "End of the previous assistant's output:\n%s\n", tail)
	return b.String(), nil
}
