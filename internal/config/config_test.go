package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadMissingFileIsEmpty(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope", "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Agents) != 0 {
		t.Fatalf("want empty, got %v", c.Agents)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "agents.json")
	c := Config{}
	a := Agent{Name: "docs", Branch: "docs", Repo: "/r", WorktreePath: "/w", Chain: []string{"claude", "codex"}, Setup: []string{"npm install"}, Index: 1}
	if err := c.Add(a); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, c) {
		t.Fatalf("got %+v want %+v", got, c)
	}
}

func TestAddRejectsDuplicateName(t *testing.T) {
	c := Config{}
	_ = c.Add(Agent{Name: "docs"})
	if err := c.Add(Agent{Name: "docs"}); err == nil {
		t.Fatal("expected duplicate error")
	}
}
