# Terminal emulation spike

Chosen: `github.com/charmbracelet/x/vt` v0.1.2.

Compared against `hinshun/vt10x` on recorded 100x30 startup screens of the real `claude` (workspace trust prompt) and `gemini` (folder trust dialog). Both rendered the final screen text correctly. x/vt wins because it can render styled (ANSI) lines for display in a pane, which vt10x does not offer (cell-by-cell only), and it is maintained alongside Bubble Tea.

Gotchas found:
- The emulator answers terminal queries (cursor position, colors; gemini sends an OSC 11 color query at startup) on an internal pipe. If nothing reads it, `Write` can block. `term.New` starts a goroutine draining it.
- Gemini repaints over its "Waiting for authentication" frame; the emulator correctly shows only the final frame.
- codex is not installed on this machine, so there is no fixture for it. Add `testdata/codex.bin` when it is.
- Fixtures are startup paints only. Mid-session behavior (long scrollback, resize while a TUI runs) is untested against real tools.

Addition to the plan: `PlainLines()` (unstyled) alongside `Lines()`, because state detection (Task 5) needs plain text.
