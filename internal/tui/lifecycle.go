package tui

import (
	"fmt"
	"path/filepath"

	"kiwi/internal/config"
	"kiwi/internal/worktree"
)

// NewAgent is what the create form collects.
type NewAgent struct {
	Name, Branch string
	Setup        []string
	Chain        []string
}

// CreateAgent makes the agent's worktree, runs its setup recipe and saves it. Nothing is saved on failure.
func CreateAgent(d Deps, in NewAgent) error {
	if in.Name == "" {
		return fmt.Errorf("an agent needs a name")
	}
	if in.Branch == "" {
		in.Branch = in.Name
	}
	if len(in.Chain) == 0 {
		in.Chain = []string{"claude", "codex", "gemini"}
	}
	idx := 0
	for _, a := range d.Config.Agents {
		if a.Name == in.Name {
			return fmt.Errorf("agent %q already exists", in.Name)
		}
		idx = max(idx, a.Index+1)
	}
	dir := filepath.Join(d.WorktreeRoot, in.Name)
	if err := worktree.Create(d.Repo, in.Branch, dir); err != nil {
		return err
	}
	env := []string{fmt.Sprintf("KIWI_PORT_BASE=%d", worktree.PortBase(idx))}
	if err := worktree.RunSetup(dir, in.Setup, env); err != nil {
		_ = worktree.Remove(dir, true)
		return err
	}
	next := *d.Config
	next.Agents = append([]config.Agent(nil), d.Config.Agents...)
	_ = next.Add(config.Agent{Name: in.Name, Branch: in.Branch, Repo: d.Repo, WorktreePath: dir, Chain: in.Chain, Setup: in.Setup, Index: idx})
	if err := next.Save(d.ConfigPath); err != nil {
		_ = worktree.Remove(dir, true)
		return err
	}
	*d.Config = next
	return nil
}

// DeleteAgent removes the agent's worktree and definition. Without force it refuses uncommitted changes.
func DeleteAgent(d Deps, name string, force bool) error {
	for _, a := range d.Config.Agents {
		if a.Name != name {
			continue
		}
		if err := worktree.Remove(a.WorktreePath, force); err != nil {
			return err
		}
		next := *d.Config
		next.Agents = append([]config.Agent(nil), d.Config.Agents...)
		next.Remove(name)
		if err := next.Save(d.ConfigPath); err != nil {
			return err
		}
		*d.Config = next
		return nil
	}
	return fmt.Errorf("no agent named %q", name)
}
