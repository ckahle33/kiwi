# kiwi

Run several coding-agent sessions at once, one git worktree per agent, with a home screen that also shows today's Calendar events and your Notes. macOS only. For one person for now.

```
go build -o kiwi ./cmd/kiwi && ./kiwi --repo ~/src/workbench.pub
```

- Opening an agent from home lands on a prompt ("What should this session work on?"). Enter starts the session and opens it full screen; esc shows that agent's list of sessions instead.
- Home: your agents with a status each (working, idle, needs you), Today, Reminders (incomplete, due today or overdue), Notes. Click an agent (or arrows + enter) to open it. `n` creates an agent, `d` deletes one, `q` quits.
- Agent view: a list of that agent's sessions. `enter` (or a click) opens one full screen, `n` asks what the new session should work on (that text becomes its title and is passed to the tool as its first input; empty starts it with no prompt), `x` (or `[close]`) closes one, `s` switches its model, `esc` goes back.
- Keys: `j`/`k` move up and down in every list, `h`/`l` move sideways in the form's model chooser and buttons, and `q` goes back (from the session list, or cancels the form). Where you are typing (the form's text fields, the new-session prompt, a full-screen session) letters are just typed, so use Esc there. On the home screen `q` quits.
- Full-screen session: the agents list (with the current agent's sessions) stays on the left and Today / Reminders / Notes on the right; click an agent, a session or a note there. Narrow windows drop the right panel (under 120 columns) and then the left (under 90). Everything you type goes to the session, including Tab. `esc` returns to the list; `ctrl+e` sends a real Esc to the session.
- New agent form: name, branch, setup commands, and the model order (pick tools in the order you want them used on quota failover). Tab or click between fields.
- Each agent has a model chain, for example `claude,codex,gemini`. When a session hits a quota limit kiwi asks once (`ctrl+y`), then switches that agent's sessions to the next installed tool in the same worktree, with a prompt built from the git status, diff and the end of the old output.
- First run: macOS will ask whether your terminal may control Calendar and Notes. If you decline, the home screen still works and says how to allow it. Calendar and Reminders are under Privacy & Security > Calendars / Reminders, Notes under Automation. `kiwi doctor` checks all three and says which is missing.

Design: `docs/superpowers/specs/2026-12-11-kiwi-design.md`. Terminal notes: `docs/spike-terminal.md`.

Known limits: quota patterns for gemini and codex are unverified (see `internal/detect/patterns.go`); running sessions end when kiwi quits; the Calendar/Notes scripts have not run against real data.
