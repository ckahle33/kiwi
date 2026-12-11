// Package config stores projects and their agents on disk.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Agent is a standing role: one worktree, one branch, a model chain and a setup recipe.
type Agent struct {
	Name         string   `json:"name"`
	Branch       string   `json:"branch"`
	Repo         string   `json:"repo"`
	WorktreePath string   `json:"worktreePath"`
	Chain        []string `json:"chain"`
	Setup        []string `json:"setup"`
	Index        int      `json:"index"`
	Project      string   `json:"project,omitempty"` // empty for agents saved before projects existed
}

// Key identifies the agent across projects. Agents saved before projects existed keep their bare name.
func (a Agent) Key() string {
	if a.Project == "" {
		return a.Name
	}
	return a.Project + "/" + a.Name
}

// Project is a repository whose agents share a tab. Hidden projects keep their agents but have no tab.
type Project struct {
	Name   string `json:"name"`
	Repo   string `json:"repo"`
	Hidden bool   `json:"hidden,omitempty"`
}

// Config is the full set of projects and agents.
type Config struct {
	Projects []Project `json:"projects,omitempty"`
	Agents   []Agent   `json:"agents"`
}

// Project returns the named project.
func (c Config) Project(name string) (Project, bool) {
	for _, p := range c.Projects {
		if p.Name == name {
			return p, true
		}
	}
	return Project{}, false
}

// ProjectFor returns the project for repo, adding one named after the repo's folder if there is none.
func (c *Config) ProjectFor(repo string) Project {
	for _, p := range c.Projects {
		if p.Repo == repo {
			return p
		}
	}
	base := filepath.Base(repo)
	if repo == "" {
		base = "default"
	}
	name := base
	for i := 2; ; i++ {
		if _, taken := c.Project(name); !taken {
			break
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
	p := Project{Name: name, Repo: repo}
	c.Projects = append(c.Projects, p)
	return p
}

// SetHidden shows or hides a project's tab.
func (c *Config) SetHidden(name string, hidden bool) {
	for i := range c.Projects {
		if c.Projects[i].Name == name {
			c.Projects[i].Hidden = hidden
		}
	}
}

// belongs reports whether agent a is in project p. Agents saved before projects existed belong to the
// project with their repo, or to the first project when they have none.
func (c Config) belongs(a Agent, p Project) bool {
	if a.Project != "" {
		return a.Project == p.Name
	}
	if a.Repo != "" {
		return a.Repo == p.Repo
	}
	return len(c.Projects) > 0 && c.Projects[0].Name == p.Name
}

// AgentsIn returns the agents of the named project, in the order they were added.
func (c Config) AgentsIn(project string) []Agent {
	p, ok := c.Project(project)
	if !ok {
		return nil
	}
	var out []Agent
	for _, a := range c.Agents {
		if c.belongs(a, p) {
			out = append(out, a)
		}
	}
	return out
}

// AdoptOldAgents makes a project for the repo of every agent saved before projects existed.
func (c *Config) AdoptOldAgents() {
	for _, a := range c.Agents {
		if a.Project == "" && a.Repo != "" {
			c.ProjectFor(a.Repo)
		}
	}
}

// Load reads path. A missing file yields an empty Config.
func Load(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("parse %s: %w", path, err)
	}
	return c, nil
}

// Save writes the config, creating parent directories.
func (c Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Add appends an agent, rejecting a name already used in its project.
func (c *Config) Add(a Agent) error {
	for _, x := range c.AgentsIn(a.Project) {
		if x.Name == a.Name {
			return fmt.Errorf("agent %q already exists in %s", a.Name, a.Project)
		}
	}
	if a.Project == "" { // no projects in use: names are unique across the whole config
		for _, x := range c.Agents {
			if x.Name == a.Name {
				return fmt.Errorf("agent %q already exists", a.Name)
			}
		}
	}
	c.Agents = append(c.Agents, a)
	return nil
}

// RemoveAgent deletes the named agent of a project if present.
func (c *Config) RemoveAgent(project, name string) {
	p, _ := c.Project(project)
	out := c.Agents[:0]
	for _, x := range c.Agents {
		if x.Name == name && (project == "" && x.Project == "" || c.belongs(x, p)) {
			continue
		}
		out = append(out, x)
	}
	c.Agents = out
}
