// Package worktree manages git worktrees for agents.
package worktree

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

var (
	// ErrBranchInUse means the branch is already checked out in another worktree.
	ErrBranchInUse = errors.New("branch already checked out in another worktree")
	// ErrDirty means the worktree has uncommitted changes.
	ErrDirty = errors.New("worktree has uncommitted changes")
)

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Create adds a worktree at dir on branch, creating the branch from the repo's HEAD if needed.
func Create(repo, branch, dir string) error {
	args := []string{"worktree", "add", dir, branch}
	if _, err := runGit(repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		args = []string{"worktree", "add", "-b", branch, dir}
	}
	out, err := runGit(repo, args...)
	if err != nil {
		_ = os.RemoveAll(dir)
		if strings.Contains(out, "already checked out") || strings.Contains(out, "already used by worktree") {
			return fmt.Errorf("%w: %s", ErrBranchInUse, branch)
		}
		return fmt.Errorf("git worktree add: %s", out)
	}
	return nil
}

// Remove deletes the worktree at dir. Without force it refuses if there are uncommitted changes.
func Remove(dir string, force bool) error {
	if !force {
		out, err := runGit(dir, "status", "--porcelain")
		if err != nil {
			return fmt.Errorf("git status: %s", out)
		}
		if out != "" {
			return ErrDirty
		}
	}
	args := []string{"worktree", "remove", dir}
	if force {
		args = append(args, "--force")
	}
	if out, err := runGit(dir, args...); err != nil {
		return fmt.Errorf("git worktree remove: %s", out)
	}
	return nil
}

// RunSetup runs each command with sh -c in dir, stopping at the first failure.
func RunSetup(dir string, cmds []string, env []string) error {
	for _, c := range cmds {
		cmd := exec.Command("sh", "-c", c)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("setup %q: %w: %s", c, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// PortBase is the first port of the 100-port block assigned to the agent at index.
func PortBase(index int) int { return 8000 + index*100 }
