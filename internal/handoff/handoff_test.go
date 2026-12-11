package handoff

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kiwi/internal/session"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func repoWithChange(t *testing.T, newContent string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("one\n"), 0o644)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "init")
	os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte(newContent), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.env"), []byte("TOKEN=hunter2\n"), 0o644) // untracked
	return dir
}

func TestNextToolAdvancesChain(t *testing.T) {
	chain := []session.Tool{session.Claude, session.Codex, session.Gemini}
	got, ok := NextTool(chain, session.Claude, func(session.Tool) bool { return true })
	if !ok || got != session.Codex {
		t.Fatalf("got %v %v", got, ok)
	}
}

func TestNextToolSkipsUnavailable(t *testing.T) {
	chain := []session.Tool{session.Claude, session.Codex, session.Gemini}
	got, ok := NextTool(chain, session.Claude, func(t session.Tool) bool { return t != session.Codex })
	if !ok || got != session.Gemini {
		t.Fatalf("got %v %v", got, ok)
	}
}

func TestNextToolEndOfChainReturnsFalse(t *testing.T) {
	chain := []session.Tool{session.Claude, session.Gemini}
	if _, ok := NextTool(chain, session.Gemini, func(session.Tool) bool { return true }); ok {
		t.Fatal("expected no next tool")
	}
}

func TestBuildPromptIncludesStatusDiffTailAndTask(t *testing.T) {
	dir := repoWithChange(t, "two\n")
	p, err := BuildPrompt(dir, []byte("\x1b[31mI was editing the parser\x1b[0m\r\n"), "finish the docs")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"finish the docs", "tracked.txt", "+two", "I was editing the parser", "secret.env"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "hunter2") {
		t.Fatal("prompt leaked untracked file contents")
	}
	if strings.Contains(p, "\x1b[") {
		t.Fatal("prompt contains raw escape codes")
	}
}

func TestBuildPromptTruncatesHugeDiff(t *testing.T) {
	dir := repoWithChange(t, strings.Repeat("line of change\n", 20000))
	p, err := BuildPrompt(dir, nil, "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(p) > 20000 {
		t.Fatalf("prompt is %d bytes", len(p))
	}
	if !strings.Contains(p, "truncated") {
		t.Fatal("no truncation note")
	}
}
