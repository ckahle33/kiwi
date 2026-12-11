package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func collect(s *Session, until string, d time.Duration) string {
	var sb strings.Builder
	timeout := time.After(d)
	for {
		select {
		case b, ok := <-s.Output():
			if !ok {
				return sb.String()
			}
			sb.Write(b)
			if strings.Contains(sb.String(), until) {
				return sb.String()
			}
		case <-timeout:
			return sb.String()
		}
	}
}

func start(t *testing.T, spec Spec) *Session {
	t.Helper()
	s, err := Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s
}

func TestStartRunsInDirAndStreamsOutput(t *testing.T) {
	dir := t.TempDir()
	s := start(t, Spec{Tool: "sh", Args: []string{"-c", "pwd; echo $KIWI_X"}, Dir: dir, Env: []string{"KIWI_X=hello42"}, Rows: 24, Cols: 80})
	out := collect(s, "hello42", 3*time.Second)
	if !strings.Contains(out, "hello42") || !strings.Contains(out, strings.TrimPrefix(dir, "/private")) {
		t.Fatalf("out = %q", out)
	}
}

func TestWriteReachesProcess(t *testing.T) {
	s := start(t, Spec{Tool: "cat", Dir: t.TempDir(), Rows: 24, Cols: 80})
	if err := s.Write([]byte("ping\n")); err != nil {
		t.Fatal(err)
	}
	if out := collect(s, "ping", 3*time.Second); !strings.Contains(out, "ping") {
		t.Fatalf("out = %q", out)
	}
}

func TestResizeUpdatesWindowSize(t *testing.T) {
	s := start(t, Spec{Tool: "sh", Args: []string{"-c", "sleep 0.5; stty size"}, Dir: t.TempDir(), Rows: 24, Cols: 80})
	if err := s.Resize(40, 120); err != nil {
		t.Fatal(err)
	}
	if out := collect(s, "40 120", 3*time.Second); !strings.Contains(out, "40 120") {
		t.Fatalf("out = %q", out)
	}
}

func TestStopTerminatesProcessGroup(t *testing.T) {
	s, err := Start(context.Background(), Spec{Tool: "sh", Args: []string{"-c", "sleep 60 & sleep 60"}, Dir: t.TempDir(), Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	s.Stop()
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("process did not exit after Stop")
	}
}

func TestMissingBinaryReturnsErrToolNotFound(t *testing.T) {
	_, err := Start(context.Background(), Spec{Tool: "kiwi-no-such-tool", Dir: t.TempDir(), Rows: 24, Cols: 80})
	if !errors.Is(err, ErrToolNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestPromptPassedAsFirstArgument(t *testing.T) {
	s := start(t, Spec{Tool: "echo", Prompt: "do the thing", Dir: t.TempDir(), Rows: 24, Cols: 80})
	if out := collect(s, "do the thing", 3*time.Second); !strings.Contains(out, "do the thing") {
		t.Fatalf("out = %q", out)
	}
}

func TestStopWithUnreadOutputDoesNotHang(t *testing.T) {
	s, err := Start(context.Background(), Spec{Tool: "sh", Args: []string{"-c", "yes | head -c 5000000"}, Dir: t.TempDir(), Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // nobody reads Output()
	s.Stop()
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Wait hung after Stop with unread output")
	}
}
