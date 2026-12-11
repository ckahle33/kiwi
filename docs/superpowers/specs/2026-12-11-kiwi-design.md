# kiwi: design

Status: approved by Craig. Project name: kiwi.

## Intent and why

Craig builds workbench.pub with several AI coding agents at once and wants one program to run them. He wants to create n agents, each with y sessions running in parallel, one agent per concern (docs, deployment, and so on). The program also shows his Mac Calendar and Notes on a home screen. It exists to help build workbench.pub and is for Craig first. Other users come later, so nothing should make a later cleanup for strangers impossible, but nothing is built for them now.

## Model

- **Agent:** a standing role. Concretely, one git worktree (and branch) of one repository, plus a model chain and a setup recipe.
- **Session:** one running coding CLI (claude, codex or gemini) inside an agent's worktree. An agent has 0..y sessions.
- **Model chain:** an ordered list per agent, for example claude, then codex, then gemini. When the current tool hits a quota limit, the manager moves the session to the next entry.

## Goals

- Create, list, open, stop and delete agents and sessions from one terminal program.
- Home screen shows every agent with a status (working, idle, needs you), plus Today's calendar and a Notes list.
- Click an agent to open it full screen with its sessions in panes. Esc returns home.
- Failover on quota limits across claude, codex and gemini, resuming in the same worktree.
- Usable without knowing tmux: visible buttons, mouse support, a hint bar of keys.
- Worktree creation runs a per-agent setup recipe (install dependencies, copy untracked files such as `.dev.vars`) and assigns a port offset so dev servers don't collide.

## Non-goals

- No install, first-run polish or documentation for strangers yet.
- No editing Calendar or Notes (read-only).
- No headless or batch execution of tasks.
- No support for multiple repositories in the first version (one repo, many worktrees).
- No remote or cloud sessions.

## Anti-goals

- It must not lose a session's work when failing over. State lives in the worktree, and a failover never discards uncommitted changes.
- It must not make Craig learn tmux or a new key language to do basic things.
- Two sessions silently overwriting each other's edits.

## Constraints

- macOS only (Calendar and Notes via Apple's scripting; the platform is a given).
- Go with Bubble Tea (my call, because it ships as one binary and handles mouse and multi-pane layout; it replaces my earlier TypeScript suggestion).
- Session terminals are owned by the program via pseudo-terminals, with no tmux dependency.
- Calendar and Notes need macOS permission grants; the first run must explain the prompts.

## Approaches considered

1. **Layer over tmux and workmux.** Fastest and attachable with plain tmux, but quota detection means scraping pane text, and it requires tmux users' mental model, which works against the "inviting" goal.
2. **Own session supervisor (chosen).** The program owns the terminals and draws its own panes. Detection reads the raw output stream, and the interface is under our control. More work, because terminal rendering has to be built.
3. **Headless runs.** Simplest and cleanest failover, but sessions can't be interacted with. Rejected.

Craig chose 2 for the sake of people who don't use tmux.

## Screens

Home (chosen layout B, from the mockup):

```
┌ Home ──────────────────────────────────────────────────────────────┐
│ Agents                              Today            Notes          │
│ ● docs    2 sessions  working       10:00 Standup    ▸ ideas        │
│ ● deploy  1 session   needs you!    14:30 Call       ▸ creators     │
│ ○ login   0 sessions                                                │
│ [+ New agent]                                                       │
└─────────────────────────────────────────────────────────────────────┘
   click an agent to open it full screen, esc to come back home
```

Agent view: that agent's sessions as panes, buttons for New session and Switch model, a hint bar of keys, and a line showing the current tool and failover state.

## Decisions Craig made

- Agents differ mainly by worktree (one branch per agent).
- Fallback models include other tools: gemini and codex, not only Claude models.
- Own supervisor, no tmux.
- Layout B.
- For Craig first, generalize later.

## My calls (please check these)

- **Failover handoff:** the next tool starts in the same worktree with a generated prompt: git status and diff summary, the tail of the old session's output, and a one-line task note. The worktree is the source of truth, not the transcript.
- **Sessions share their agent's worktree.** The manager tracks which files each session has changed and warns on overlap. A session may get its own worktree on request.
- **Needs-you detection:** a session is "needs you" when its CLI is waiting at an approval or input prompt, found by matching known prompts in the output stream. Patterns are per tool and live in one table.
- **Calendar and Notes:** read via AppleScript, cached and refreshed on a timer, never on the render path (Notes access through AppleScript is slow).
- **Persistence:** agent definitions in a config file in `~/.config/kiwi/`. Running sessions don't survive the manager exiting in version 1 (stated limit; the manager asks before quitting).
- **First repository:** workbench.pub.

## Left to the builder

- Choice of terminal-emulation library for rendering a session pane faithfully (the riskiest piece; do a spike first).
- Exact quota and approval-prompt patterns for each CLI. These must be observed from the real tools, not guessed, and kept in one table.
- Port-offset scheme and the setup recipe format.
- Keybindings, color, and exact wording.
- Whether failover is automatic or asks first (default: ask once, then remember per agent).

## Risks

- Terminal rendering fidelity for three different CLIs, each with its own full-screen UI.
- CLI output formats change, which breaks quota detection. The single pattern table limits the damage.
- Failover quality depends on how well the generated prompt carries over context.
