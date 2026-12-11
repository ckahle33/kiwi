package detect

import (
	"regexp"

	"kiwi/internal/session"
)

// Source says how a pattern was learned. Only SourceObserved patterns come from real tool output
// captured on this machine; the rest must be replaced with observed samples (see docs/spike-terminal.md).
const (
	SourceObserved   = "observed: fixture in testdata/"
	SourceBinary     = "string found in the installed claude binary; not seen on screen"
	SourceUnverified = "unverified: written from memory, no sample captured"
)

type pattern struct {
	Tool   session.Tool
	State  State
	Re     *regexp.Regexp
	Source string
}

// Line-anchored so prose that merely mentions a limit does not match.
var patterns = []pattern{
	// Quota limits
	{session.Claude, QuotaHit, regexp.MustCompile(`^\s*[⎿⏺●■✕]?\s*(5-hour limit reached|Usage limit reached)\b`), SourceBinary},
	{session.Gemini, QuotaHit, regexp.MustCompile(`^\s*[✕■]?\s*(You have exhausted your capacity|Quota exceeded)\b`), SourceUnverified},
	{session.Codex, QuotaHit, regexp.MustCompile(`^\s*[■✕]?\s*You've hit your usage limit\b`), SourceUnverified},
	// Needs you: approval and trust prompts
	{session.Claude, NeedsYou, regexp.MustCompile(`Yes, I trust this folder`), SourceObserved},
	{session.Gemini, NeedsYou, regexp.MustCompile(`Do you trust the files in this folder\?`), SourceObserved},
	{session.Claude, NeedsYou, regexp.MustCompile(`Do you want to (proceed|make this edit)`), SourceUnverified},
	// Idle at the input prompt
	{session.Claude, Idle, regexp.MustCompile(`\? for shortcuts`), SourceUnverified},
	{session.Gemini, Idle, regexp.MustCompile(`Type your message`), SourceUnverified},
}
