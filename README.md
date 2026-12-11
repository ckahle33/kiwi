# kiwi

Run several coding agents at once from one terminal, no tmux needed. Each agent gets its own git worktree and runs Claude Code, Codex or Gemini sessions, falling back to the next tool when one hits its quota. Today's Calendar, Reminders and a `kiwi` Notes folder stay in view. macOS only.

## Install

Needs Go 1.27+, git, and `claude`, `codex` or `gemini` on your `PATH`. Xcode command line tools are needed to show Reminders.

```
git clone https://github.com/ckahle33/kiwi.git && cd kiwi
go build -o kiwi ./cmd/kiwi
kiwi --repo ~/src/myapp     # or run kiwi inside the repo; later runs reopen your projects
```

## Use

1. `n` creates an agent: name, branch, setup commands (e.g. `npm install | cp ../app/.dev.vars .`) and tool order.
2. `enter` on an agent, type a task. It becomes the session's title and first prompt.
3. `esc` goes back: session → session list → home.

Each repo is a project tab across the top; a tab shows ● when its sessions run and ! when one needs you. The focused area has a thick blue border. The status bar shows its keys.

| Key | Does |
|---|---|
| `tab` / `ctrl+]` | Next area (in a session, tab goes to the session; use `ctrl+]`) |
| `option+←/→` | Area to the left or right |
| `ctrl+\` | Next project tab, from anywhere (also `ctrl+←/→`, and `[` `]` on home) |
| `1`–`9` | Jump to that project tab (except where you're typing) |
| `ctrl+t` / `ctrl+w` | Add a project from a folder / close its tab (stops its sessions, keeps its agents) |
| `j` `k` `enter` `esc` | Move, open, back |
| `n` | New agent, session, or note (in the Notes box) |
| `x` / `s` / `y` | Close session / switch tool / approve quota switch |
| `d` / `D` | Delete agent / also discard uncommitted changes |
| `ctrl+e` | Send Esc to the session |
| `q` | Back; quits from home |

## Notes

- Worktrees live in `<repo>-worktrees/<agent>`; projects and agents in `~/.config/kiwi/agents.json`. Agent names only need to be unique within a project.
- Sessions get `KIWI_PORT_BASE` (8000, 8100, …) so dev servers don't collide.
- On quota, kiwi asks once, then restarts the next tool in the same worktree with the task, git diff and recent output.
- Calendar, Reminders and Notes are read-only; kiwi only reads the `kiwi` Notes folder. `kiwi doctor` checks access.
- Option+arrows don't work in Terminal.app; use `tab` / `ctrl+]`. macOS uses ctrl+←/→ to switch Spaces; `ctrl+\` and `1`–`9` always work.

## Limits

Sessions stop when kiwi quits. Gemini/Codex quota detection is unverified.
