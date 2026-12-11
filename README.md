# kiwi

Run several coding-agent sessions at once, one git worktree per agent, with a home screen that also shows today's Calendar events and your Notes. macOS only. For one person for now.

```
go build -o kiwi ./cmd/kiwi && ./kiwi --repo ~/src/workbench.pub
```

- Home: your agents with a status each (working, idle, needs you), Today, Notes. Click an agent (or arrows + enter) to open it. `n` creates an agent, `d` deletes one, `q` quits.
- Agent view: its sessions side by side. `ctrl+n` or `[+ Session]` starts one, `ctrl+t` moves focus, `ctrl+]` or `[← Home]` goes home. Everything else, including Esc, goes to the focused session.
- Each agent has a model chain, for example `claude,codex,gemini`. When a session hits a quota limit kiwi asks once (`ctrl+y`), then switches that agent's sessions to the next installed tool in the same worktree, with a prompt built from the git status, diff and the end of the old output.
- First run: macOS will ask whether your terminal may control Calendar and Notes. If you decline, the home screen still works and says how to allow it (System Settings > Privacy & Security > Automation).

Design: `docs/superpowers/specs/2026-12-11-kiwi-design.md`. Terminal notes: `docs/spike-terminal.md`.

Known limits: quota patterns for gemini and codex are unverified (see `internal/detect/patterns.go`); running sessions end when kiwi quits; the Calendar/Notes scripts have not run against real data.
