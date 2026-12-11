// Package session runs coding CLIs inside pseudo-terminals.
package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

// Tool names a coding CLI. Its binary is the tool name itself.
type Tool string

const (
	Claude Tool = "claude"
	Codex  Tool = "codex"
	Gemini Tool = "gemini"
)

// Binary is the executable name looked up on PATH.
func (t Tool) Binary() string { return string(t) }

// ErrToolNotFound means the tool's binary is not installed.
var ErrToolNotFound = errors.New("tool not found on PATH")

// Spec describes a session to start.
type Spec struct {
	Tool       Tool
	Args       []string // extra arguments placed before the prompt
	Dir        string
	Env        []string
	Prompt     string // passed as the tool's first positional argument (claude, gemini and codex all take one)
	Rows, Cols uint16
}

// Session is one running CLI.
type Session struct {
	cmd  *exec.Cmd
	ptmx *os.File
	out  chan []byte
	done chan struct{}
	stop chan struct{}
	err  error
	once sync.Once
}

// Start launches the tool in its own process group on a new pseudo-terminal.
func Start(ctx context.Context, s Spec) (*Session, error) {
	bin, err := exec.LookPath(s.Tool.Binary())
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrToolNotFound, s.Tool)
	}
	args := append([]string{}, s.Args...)
	if s.Prompt != "" {
		args = append(args, s.Prompt)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), append([]string{"TERM=xterm-256color"}, s.Env...)...)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: s.Rows, Cols: s.Cols})
	if err != nil {
		return nil, err
	}
	se := &Session{cmd: cmd, ptmx: ptmx, out: make(chan []byte, 256), done: make(chan struct{}), stop: make(chan struct{})}
	go se.pump()
	return se, nil
}

func (s *Session) pump() {
	buf := make([]byte, 32*1024)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			b := make([]byte, n)
			copy(b, buf[:n])
			select {
			case s.out <- b:
			case <-s.stop:
			}
		}
		if err != nil {
			break
		}
	}
	s.err = s.cmd.Wait()
	close(s.out)
	close(s.done)
}

// Output streams raw terminal output until the process exits.
func (s *Session) Output() <-chan []byte { return s.out }

// Write sends input to the process.
func (s *Session) Write(p []byte) error {
	_, err := s.ptmx.Write(p)
	return err
}

// Resize changes the terminal size.
func (s *Session) Resize(rows, cols uint16) error {
	return pty.Setsize(s.ptmx, &pty.Winsize{Rows: rows, Cols: cols})
}

// Wait blocks until the process has exited and returns its exit error.
func (s *Session) Wait() error {
	<-s.done
	return s.err
}

// Stop kills the whole process group.
func (s *Session) Stop() {
	s.once.Do(func() {
		close(s.stop)
		if s.cmd.Process != nil {
			_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = s.ptmx.Close()
	})
}
