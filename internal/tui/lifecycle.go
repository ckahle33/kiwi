package tui

import (
	"fmt"
	"path/filepath"

	"kiwi/internal/config"
	"kiwi/internal/worktree"
)

// NewAgent is what the create form collects. Project empty means the project kiwi was started in.
type NewAgent struct {
	Project      string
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
	proj, ok := d.Config.Project(in.Project)
	if !ok {
		proj = d.Config.ProjectFor(d.Repo)
	}
	if proj.Repo == "" {
		return fmt.Errorf("project %s has no repository", proj.Name)
	}
	for _, a := range d.Config.AgentsIn(proj.Name) {
		if a.Name == in.Name {
			return fmt.Errorf("agent %q already exists in %s", in.Name, proj.Name)
		}
	}
	idx := 0 // port bases are numbered across all projects, so two projects' dev servers never collide
	for _, a := range d.Config.Agents {
		idx = max(idx, a.Index+1)
	}
	root := proj.Repo + "-worktrees"
	if d.WorktreeRoot != "" && proj.Repo == d.Repo {
		root = d.WorktreeRoot
	}
	dir := filepath.Join(root, in.Name)
	if err := worktree.Create(proj.Repo, in.Branch, dir); err != nil {
		return err
	}
	env := []string{fmt.Sprintf("KIWI_PORT_BASE=%d", worktree.PortBase(idx))}
	if err := worktree.RunSetup(dir, in.Setup, env); err != nil {
		_ = worktree.Remove(dir, true)
		return err
	}
	next := *d.Config
	next.Agents = append([]config.Agent(nil), d.Config.Agents...)
	_ = next.Add(config.Agent{Project: proj.Name, Name: in.Name, Branch: in.Branch, Repo: proj.Repo, WorktreePath: dir, Chain: in.Chain, Setup: in.Setup, Index: idx})
	if err := next.Save(d.ConfigPath); err != nil {
		_ = worktree.Remove(dir, true)
		return err
	}
	*d.Config = next
	return nil
}

// DeleteAgent removes a project's agent: its worktree and its definition. Without force it refuses
// uncommitted changes.
func DeleteAgent(d Deps, project, name string, force bool) error {
	for _, a := range d.Config.AgentsIn(project) {
		if a.Name != name {
			continue
		}
		if err := worktree.Remove(a.WorktreePath, force); err != nil {
			return err
		}
		next := *d.Config
		next.Agents = append([]config.Agent(nil), d.Config.Agents...)
		next.RemoveAgent(project, name)
		if err := next.Save(d.ConfigPath); err != nil {
			return err
		}
		*d.Config = next
		return nil
	}
	return fmt.Errorf("no agent named %q", name)
}
