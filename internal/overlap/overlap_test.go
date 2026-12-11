package overlap

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestSingleWorkingSessionNoOverlap(t *testing.T) {
	tr := NewTracker()
	tr.Observe(nil, []string{"s1"})
	tr.Observe([]string{"a.go"}, []string{"s1"})
	if got := tr.Overlaps(); len(got) != 0 {
		t.Fatalf("overlaps = %v", got)
	}
}

func TestTwoWorkingSessionsSameFileOverlap(t *testing.T) {
	tr := NewTracker()
	tr.Observe(nil, nil)
	tr.Observe([]string{"a.go"}, []string{"s1", "s2"})
	got := tr.Overlaps()
	want := []Overlap{{File: "a.go", Sessions: []string{"s1", "s2"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestFileDirtyBeforeSessionNotAttributed(t *testing.T) {
	tr := NewTracker()
	tr.Observe([]string{"a.go"}, nil) // baseline: already dirty
	tr.Observe([]string{"a.go"}, []string{"s1", "s2"})
	if got := tr.Overlaps(); len(got) != 0 {
		t.Fatalf("overlaps = %v", got)
	}
}

func TestDirtyFilesListsModifiedAndUntracked(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "i")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed"), 0o644)
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("n"), 0o644)
	got, err := DirtyFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"a.txt", "new.txt"}) {
		t.Fatalf("got %v", got)
	}
}
