package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "init")
	return dir
}

func TestCreateMakesWorktreeOnBranch(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(t.TempDir(), "wt")
	if err := Create(repo, "docs", dir); err != nil {
		t.Fatal(err)
	}
	if got := git(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "docs" {
		t.Fatalf("branch = %q", got)
	}
}

func TestCreateBranchInUse(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(t.TempDir(), "wt")
	err := Create(repo, "main", dir) // main is checked out in repo
	if !errors.Is(err, ErrBranchInUse) {
		t.Fatalf("err = %v, want ErrBranchInUse", err)
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		t.Fatal("directory left behind")
	}
}

func TestRemoveDirtyRefusesWithoutForce(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(t.TempDir(), "wt")
	if err := Create(repo, "docs", dir); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(f, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(dir, false); !errors.Is(err, ErrDirty) {
		t.Fatalf("err = %v, want ErrDirty", err)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatal("files lost")
	}
	if err := Remove(dir, true); err != nil {
		t.Fatalf("force remove: %v", err)
	}
}

func TestRunSetupRunsCommandsInDir(t *testing.T) {
	dir := t.TempDir()
	if err := RunSetup(dir, []string{"echo $KIWI_PORT > out.txt"}, []string{"KIWI_PORT=8100"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "out.txt"))
	if strings.TrimSpace(string(b)) != "8100" {
		t.Fatalf("out = %q", b)
	}
}

func TestRunSetupStopsOnFailure(t *testing.T) {
	dir := t.TempDir()
	err := RunSetup(dir, []string{"false", "touch after.txt"}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "after.txt")); statErr == nil {
		t.Fatal("second command ran")
	}
}

func TestPortBaseDistinct(t *testing.T) {
	if PortBase(0) == PortBase(1) || PortBase(1)-PortBase(0) != 100 {
		t.Fatalf("bases %d %d", PortBase(0), PortBase(1))
	}
}
