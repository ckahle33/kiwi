# kiwi

Run several coding-agent sessions at once from one terminal program. Each agent gets its own git worktree, and its sessions run Claude Code, Codex or Gemini CLI with automatic fallback to the next tool when one runs out of quota. A dashboard alongside shows today's Calendar events, Reminders and the notes in a Notes folder named `kiwi`. macOS only.

```
go build -o kiwi ./cmd/kiwi && ./kiwi --repo ~/src/workbench.pub
```

- Opening an agent from home lands on a prompt ("What should this session work on?"). Enter starts the session and opens it full screen; esc shows that agent's list of sessions instead.
- Home: your agents with a status each (working, idle, needs you), Today, Reminders (incomplete, due today or overdue), Notes (from the `kiwi` folder). Click an agent (or arrows + enter) to open it. `n` creates an agent, `d` deletes one, `q` quits.
- Agent view: a list of that agent's sessions. `enter` (or a click) opens one full screen, `n` asks what the new session should work on (that text becomes its title and is passed to the tool as its first input; empty starts it with no prompt), `x` (or `[close]`) closes one, `s` switches its model, `esc` goes back.
- Keys: `j`/`k` move up and down in every list, `h`/`l` move sideways in the form's model chooser and buttons, and `q` goes back (from the session list, or cancels the form). Where you are typing (the form's text fields, the new-session prompt, a full-screen session) letters are just typed, so use Esc there. On the home screen `q` quits.
- Three areas on every screen except home: the agents list on the left (the current agent's sessions under it), the screen in the middle (session list, prompt, a full-screen session, the new-agent form) and Today / Reminders / Notes on the right. The area with the keyboard has a thick blue border, and the status bar under it names it and lists its keys. `tab` moves focus left, middle, right and around, and Option+←/→ moves to the neighbouring area (also inside a session; Terminal.app needs "Use Option as Meta key" turned on for it); click an area to focus it. In the sidebars `j`/`k` move, `enter` opens (an agent's prompt, a session, a note in the Notes app), `esc` returns to the middle. In the Notes box `n` (or the `[+ New note]` row) asks for a title, creates the note in the kiwi folder and opens it in Notes. Windows under 130 columns get narrower sidebars, under 100 lose the right one, under 80 lose both.
- Full-screen session: everything you type goes to the session, including Tab (claude uses it). `ctrl+]` moves focus to the next area instead; `esc` returns to the list; `ctrl+e` sends a real Esc to the session.
- New agent form: name, branch, setup commands, and the model order (pick tools in the order you want them used on quota failover). Tab or click between fields.
- Each agent has a model chain, for example `claude,codex,gemini`. When a session hits a quota limit kiwi asks once (`ctrl+y`), then switches that agent's sessions to the next installed tool in the same worktree, with a prompt built from the git status, diff and the end of the old output.
- First run: macOS will ask whether your terminal may access Calendar, Reminders and Notes. If you decline, the home screen still works and says how to allow it. Calendar and Reminders are under Privacy & Security > Calendars / Reminders, Notes under Automation. `kiwi doctor` checks all three and says which is missing.

Design: `docs/superpowers/specs/2026-12-11-kiwi-design.md`. Terminal notes: `docs/spike-terminal.md`.

Known limits: quota patterns for gemini and codex are unverified and codex itself has not been tested (see `internal/detect/patterns.go`); running sessions end when kiwi quits; all agents belong to the one repository you launch kiwi in.
