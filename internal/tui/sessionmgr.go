package tui

import (
	"context"
	"errors"
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"os/exec"
	"sync"

	"kiwi/internal/config"
	"kiwi/internal/detect"
	"kiwi/internal/handoff"
	"kiwi/internal/overlap"
	"kiwi/internal/session"
	"kiwi/internal/term"
	"kiwi/internal/worktree"
)

const maxTail = 16 * 1024

// Pane is one running session as the UI sees it.
type Pane struct {
	ID    string
	Agent string
	Task  string

	mu        sync.Mutex
	tool      session.Tool
	sess      *session.Session
	term      *term.Term
	tail      []byte
	note      string
	pending   bool // quota hit, waiting for the person to approve a switch
	exhausted bool // quota hit and nothing left in the chain
	exited    bool // the process has ended; the screen stays so a final message can be read
	state     detect.State
	rows      int
	cols      int
}

// Title is what the session was started to do; empty prompts show as "untitled".
func (p *Pane) Title() string {
	if p.Task == "" {
		return "untitled"
	}
	return p.Task
}

func (p *Pane) Tool() session.Tool  { p.mu.Lock(); defer p.mu.Unlock(); return p.tool }
func (p *Pane) Note() string        { p.mu.Lock(); defer p.mu.Unlock(); return p.note }
func (p *Pane) Exited() bool        { p.mu.Lock(); defer p.mu.Unlock(); return p.exited }
func (p *Pane) Pending() bool       { p.mu.Lock(); defer p.mu.Unlock(); return p.pending }
func (p *Pane) State() detect.State { p.mu.Lock(); defer p.mu.Unlock(); return p.state }
func (p *Pane) Lines() []string     { p.mu.Lock(); t := p.term; p.mu.Unlock(); return t.Lines() }
func (p *Pane) LinesWithCursor() []string {
	p.mu.Lock()
	t := p.term
	p.mu.Unlock()
	return t.LinesWithCursor()
}
func (p *Pane) PlainLines() []string { p.mu.Lock(); t := p.term; p.mu.Unlock(); return t.PlainLines() }

// Manager owns every session. It satisfies SessionManager.
type Manager struct {
	mu       sync.Mutex
	panes    map[string][]*Pane
	agents   map[string]config.Agent
	auto     map[string]bool
	trackers map[string]*overlap.Tracker
	overlaps map[string][]overlap.Overlap
	next     int
}

// NewManager returns an empty manager.
func NewManager() *Manager {
	return &Manager{panes: map[string][]*Pane{}, agents: map[string]config.Agent{}, auto: map[string]bool{},
		trackers: map[string]*overlap.Tracker{}, overlaps: map[string][]overlap.Overlap{}}
}

func available(t session.Tool) bool { _, err := exec.LookPath(t.Binary()); return err == nil }

func chainOf(a config.Agent) []session.Tool {
	var c []session.Tool
	for _, s := range a.Chain {
		c = append(c, session.Tool(s))
	}
	return c
}

// NewSession starts a session on the first installed tool in the agent's chain.
func (m *Manager) NewSession(a config.Agent, task string, rows, cols int) (*Pane, error) {
	var skipped []string
	for _, t := range chainOf(a) {
		if !available(t) {
			skipped = append(skipped, string(t))
			continue
		}
		m.mu.Lock()
		m.next++
		p := &Pane{ID: fmt.Sprintf("%s/s%d", a.Name, m.next), Agent: a.Key(), Task: task, rows: rows, cols: cols}
		m.agents[a.Key()] = a
		m.mu.Unlock()
		if err := m.start(p, t, task); err != nil { // the task is the first input to the tool
			return nil, err
		}
		if len(skipped) > 0 {
			p.mu.Lock()
			p.note = fmt.Sprintf("%v not installed, skipped", skipped)
			p.mu.Unlock()
		}
		m.mu.Lock()
		m.panes[a.Key()] = append(m.panes[a.Key()], p)
		m.mu.Unlock()
		return p, nil
	}
	return nil, fmt.Errorf("no tool in the chain %v is installed", a.Chain)
}

func (m *Manager) start(p *Pane, t session.Tool, prompt string) error {
	m.mu.Lock()
	a := m.agents[p.Agent]
	m.mu.Unlock()
	env := []string{fmt.Sprintf("KIWI_PORT_BASE=%d", worktree.PortBase(a.Index))}
	p.mu.Lock()
	rows, cols := p.rows, p.cols
	p.mu.Unlock()
	s, err := session.Start(context.Background(), session.Spec{Tool: t, Dir: a.WorktreePath, Env: env, Prompt: prompt, Rows: uint16(rows), Cols: uint16(cols)})
	if err != nil {
		return err
	}
	tm := term.New(rows, cols)
	tm.SetColors(lipgloss.Color(colFG), lipgloss.Color(colBG))
	p.mu.Lock()
	p.tool, p.sess, p.term, p.tail, p.state, p.exited = t, s, tm, nil, detect.Working, false
	p.mu.Unlock()
	go func() {
		for b := range s.Output() {
			p.mu.Lock()
			if p.sess == s {
				tm.Write(b)
				p.tail = append(p.tail, b...)
				if len(p.tail) > maxTail {
					p.tail = p.tail[len(p.tail)-maxTail:]
				}
			}
			p.mu.Unlock()
		}
		p.mu.Lock()
		if p.sess == s {
			p.exited = true
		}
		p.mu.Unlock()
	}()
	return nil
}

// Count is the number of live sessions for an agent.
func (m *Manager) Count(agent string) int {
	n := 0
	for _, p := range m.Panes(agent) {
		if !p.Exited() {
			n++
		}
	}
	return n
}

// Status is the most urgent state among an agent's sessions.
func (m *Manager) Status(agent string) detect.State {
	worst := detect.Idle
	for _, p := range m.Panes(agent) {
		if p.Exited() && p.State() != detect.QuotaHit {
			continue
		}
		switch s := p.State(); {
		case s == detect.NeedsYou || s == detect.QuotaHit:
			return s
		case s == detect.Working:
			worst = detect.Working
		}
	}
	return worst
}

// Total is the number of live sessions across all agents.
func (m *Manager) Total() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []*Pane
	for _, ps := range m.panes {
		all = append(all, ps...)
	}
	m.mu.Unlock()
	n := 0
	for _, p := range all {
		if !p.Exited() {
			n++
		}
	}
	m.mu.Lock()
	return n
}

// Panes lists an agent's sessions.
func (m *Manager) Panes(agent string) []*Pane {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*Pane(nil), m.panes[agent]...)
}

// Overlaps lists files that look like they are being edited by more than one session.
func (m *Manager) Overlaps(agent string) []overlap.Overlap {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.overlaps[agent]
}

// SetAutoFailover makes quota hits switch tools without asking.
func (m *Manager) SetAutoFailover(agent string, on bool) {
	m.mu.Lock()
	m.auto[agent] = on
	m.mu.Unlock()
}

// Poll classifies every pane, runs failover and updates overlap warnings. Call about once a second.
func (m *Manager) Poll() {
	m.mu.Lock()
	var agents []string
	for a := range m.panes {
		agents = append(agents, a)
	}
	m.mu.Unlock()
	for _, name := range agents {
		var working []string
		for _, p := range m.Panes(name) {
			st := detect.ClassifyScreen(p.Tool(), p.PlainLines())
			p.mu.Lock()
			p.state = st
			exhausted := p.exhausted
			p.mu.Unlock()
			if st == detect.Working {
				working = append(working, p.ID)
			}
			if st != detect.QuotaHit || exhausted {
				continue
			}
			m.mu.Lock()
			auto := m.auto[name]
			m.mu.Unlock()
			if auto {
				_ = m.Switch(p)
			} else {
				p.mu.Lock()
				p.pending = true
				p.mu.Unlock()
			}
		}
		m.observe(name, working)
	}
}

func (m *Manager) observe(agent string, working []string) {
	m.mu.Lock()
	a := m.agents[agent]
	tr := m.trackers[agent]
	if tr == nil {
		tr = overlap.NewTracker()
		m.trackers[agent] = tr
	}
	m.mu.Unlock()
	dirty, err := overlap.DirtyFiles(a.WorktreePath)
	if err != nil {
		return
	}
	tr.Observe(dirty, working)
	m.mu.Lock()
	m.overlaps[agent] = tr.Overlaps()
	m.mu.Unlock()
}

// Confirm approves switching for the agent now and from here on ("ask once, then remember").
func (m *Manager) Confirm(agent string) {
	m.SetAutoFailover(agent, true)
	for _, p := range m.Panes(agent) {
		if p.Pending() {
			_ = m.Switch(p)
		}
	}
}

// Switch moves a pane to the next installed tool in its agent's chain, carrying context over.
func (m *Manager) Switch(p *Pane) error {
	m.mu.Lock()
	a := m.agents[p.Agent]
	m.mu.Unlock()
	p.mu.Lock()
	old, tail, oldSess := p.tool, append([]byte(nil), p.tail...), p.sess
	p.mu.Unlock()
	next, ok := handoff.NextTool(chainOf(a), old, available)
	if !ok {
		p.mu.Lock()
		p.note, p.pending, p.exhausted = "no more tools in the chain", false, true
		p.mu.Unlock()
		return errors.New("no more tools in the chain")
	}
	prompt, err := handoff.BuildPrompt(a.WorktreePath, tail, p.Task)
	if err != nil {
		return err
	}
	if err := m.start(p, next, prompt); err != nil {
		return err
	}
	oldSess.Stop()
	p.mu.Lock()
	p.note, p.pending = fmt.Sprintf("switched %s → %s after quota limit", old, next), false
	p.mu.Unlock()
	return nil
}

// Write sends bytes to a pane's process.
func (m *Manager) Write(p *Pane, b []byte) {
	p.mu.Lock()
	s := p.sess
	p.mu.Unlock()
	_ = s.Write(b)
}

// ResizePane sets one pane's size, clamped to a usable minimum.
func (m *Manager) ResizePane(p *Pane, rows, cols int) {
	rows, cols = max(rows, 3), max(cols, 10)
	p.mu.Lock()
	p.rows, p.cols = rows, cols
	p.term.Resize(rows, cols)
	s := p.sess
	p.mu.Unlock()
	_ = s.Resize(uint16(rows), uint16(cols))
}

// Close stops a session and removes it from its agent's list.
func (m *Manager) Close(p *Pane) {
	m.mu.Lock()
	ps := m.panes[p.Agent]
	for i, q := range ps {
		if q == p {
			m.panes[p.Agent] = append(append([]*Pane(nil), ps[:i]...), ps[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	p.mu.Lock()
	s := p.sess
	p.mu.Unlock()
	s.Stop()
}

// StopAll kills every session.
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ps := range m.panes {
		for _, p := range ps {
			p.mu.Lock()
			s := p.sess
			p.mu.Unlock()
			s.Stop()
		}
	}
	m.panes = map[string][]*Pane{}
}
