// Package config stores agent definitions on disk.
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
}

// Config is the full set of agents.
type Config struct {
	Agents []Agent `json:"agents"`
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

// Add appends an agent, rejecting duplicate names.
func (c *Config) Add(a Agent) error {
	for _, x := range c.Agents {
		if x.Name == a.Name {
			return fmt.Errorf("agent %q already exists", a.Name)
		}
	}
	c.Agents = append(c.Agents, a)
	return nil
}

// Remove deletes the named agent if present.
func (c *Config) Remove(name string) {
	out := c.Agents[:0]
	for _, x := range c.Agents {
		if x.Name != name {
			out = append(out, x)
		}
	}
	c.Agents = out
}
