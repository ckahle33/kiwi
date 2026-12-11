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

func TestProjectForCreatesOneProjectPerRepoNamedAfterItsFolder(t *testing.T) {
	var c Config
	a := c.ProjectFor("/src/app")
	if a.Name != "app" || a.Repo != "/src/app" || len(c.Projects) != 1 {
		t.Fatalf("a=%+v projects=%v", a, c.Projects)
	}
	if again := c.ProjectFor("/src/app"); again.Name != "app" || len(c.Projects) != 1 {
		t.Fatalf("second call made another project: %v", c.Projects)
	}
	if other := c.ProjectFor("/work/app"); other.Name != "app-2" {
		t.Fatalf("same folder name in another place: %+v", other)
	}
}

func TestAgentsInGroupsByProjectAndOldAgentsByRepo(t *testing.T) {
	c := Config{
		Projects: []Project{{Name: "app", Repo: "/src/app"}, {Name: "site", Repo: "/src/site"}},
		Agents: []Agent{
			{Name: "docs", Project: "app"},
			{Name: "docs", Project: "site"},
			{Name: "old", Repo: "/src/site"}, // saved before projects existed
		},
	}
	names := func(as []Agent) (out []string) {
		for _, a := range as {
			out = append(out, a.Name)
		}
		return
	}
	if got := names(c.AgentsIn("app")); len(got) != 1 || got[0] != "docs" {
		t.Fatalf("app: %v", got)
	}
	if got := names(c.AgentsIn("site")); len(got) != 2 || got[1] != "old" {
		t.Fatalf("site: %v", got)
	}
}

func TestAddAllowsTheSameNameInDifferentProjects(t *testing.T) {
	c := Config{Projects: []Project{{Name: "app"}, {Name: "site"}}}
	if err := c.Add(Agent{Name: "docs", Project: "app"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Add(Agent{Name: "docs", Project: "site"}); err != nil {
		t.Fatalf("same name in another project: %v", err)
	}
	if err := c.Add(Agent{Name: "docs", Project: "app"}); err == nil {
		t.Fatal("duplicate in the same project accepted")
	}
	c.RemoveAgent("app", "docs")
	if len(c.AgentsIn("app")) != 0 || len(c.AgentsIn("site")) != 1 {
		t.Fatalf("remove took the wrong agent: %v", c.Agents)
	}
}

func TestKeysAreUniqueAcrossProjectsAndUnchangedForOldAgents(t *testing.T) {
	if k := (Agent{Name: "docs", Project: "app"}).Key(); k != "app/docs" {
		t.Fatalf("key = %q", k)
	}
	if k := (Agent{Name: "docs"}).Key(); k != "docs" {
		t.Fatalf("old agent key = %q", k)
	}
}

func TestAdoptOldAgentsMakesAProjectForEachRepo(t *testing.T) {
	c := Config{Agents: []Agent{{Name: "a", Repo: "/src/one"}, {Name: "b", Repo: "/src/two"}, {Name: "c", Repo: "/src/one"}}}
	c.AdoptOldAgents()
	if len(c.Projects) != 2 || len(c.AgentsIn("one")) != 2 || len(c.AgentsIn("two")) != 1 {
		t.Fatalf("projects=%v", c.Projects)
	}
}
