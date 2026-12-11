package detect

import (
	"os"
	"strings"
	"testing"

	"kiwi/internal/session"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// screen builds a plain screen of 30 rows with the given lines at the bottom.
func screen(bottom ...string) []string {
	rows := make([]string, 30)
	copy(rows[30-len(bottom):], bottom)
	return rows
}

func TestNeedsYouOnApprovalPrompt(t *testing.T) { // observed fixtures
	if got := Classify(session.Claude, fixture(t, "claude.bin")); got != NeedsYou {
		t.Fatalf("claude trust prompt = %v", got)
	}
	if got := Classify(session.Gemini, fixture(t, "gemini.bin")); got != NeedsYou {
		t.Fatalf("gemini trust dialog = %v", got)
	}
}

// Quota samples are synthetic: no real limit message could be triggered on this machine.
// See the Source field in patterns.go.
func TestQuotaHitPerTool(t *testing.T) {
	cases := map[session.Tool]string{
		session.Claude: "  ⎿  Usage limit reached ∙ resets 3pm",
		session.Gemini: "✕ You have exhausted your capacity on this model. RESOURCE_EXHAUSTED",
		session.Codex:  "■ You've hit your usage limit. Try again later.",
	}
	for tool, line := range cases {
		if got := ClassifyScreen(tool, screen("", line, "")); got != QuotaHit {
			t.Errorf("%s = %v", tool, got)
		}
	}
}

func TestIdleAtInputPrompt(t *testing.T) {
	if got := ClassifyScreen(session.Claude, screen("╭──────╮", "│ >    │", "╰──────╯", "  ? for shortcuts")); got != Idle {
		t.Fatalf("got %v", got)
	}
}

func TestDocsTextAboutRateLimitsIsNotQuotaHit(t *testing.T) {
	// Prose far above the bottom, and prose that merely contains the phrase mid-line.
	rows := screen("The README says that Usage limit reached means wait for the reset.", "writing more docs...")
	for i := 0; i < 28; i++ {
		rows[i] = "prose line"
	}
	rows[3] = "Usage limit reached"
	if got := ClassifyScreen(session.Claude, rows); got != Working {
		t.Fatalf("got %v", got)
	}
	if got := ClassifyScreen(session.Codex, screen("Docs: when you've hit your usage limit, the CLI stops.")); got != Working {
		t.Fatalf("codex prose = %v", got)
	}
}

func TestClassifyFromRawBytesTracksRepaint(t *testing.T) {
	tail := []byte(strings.Repeat("work\r\n", 50) + "\x1b[2J\x1b[H\x1b[30;1H  ⎿  Usage limit reached ∙ resets 3pm")
	if got := Classify(session.Claude, tail); got != QuotaHit {
		t.Fatalf("got %v", got)
	}
}

func TestEveryPatternDeclaresItsSource(t *testing.T) {
	for _, p := range patterns {
		if p.Source == "" {
			t.Errorf("pattern %v has no Source", p.Re)
		}
	}
}
