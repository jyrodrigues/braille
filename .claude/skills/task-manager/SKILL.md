---
name: task-manager
description: Use when tracking work, planning, or coordinating agents through the tm CLI. Covers task creation, hierarchy, blocking dependencies, and the claim-work-done loop.
allowed-tools: Bash(tm *), Read, Grep, Glob
---

# tm CLI

Git-backed CLI for managing hierarchical tasks as markdown files. All task state lives in `task-manager/` and every mutation auto-commits to git. Never edit files in `task-manager/tasks/` directly — all changes go through `tm`.

## Prerequisites

Before starting, verify the project is initialized:

```
tm domains
```

If this returns an error about "no tasks directory found", tell the user to run `tm init` first and **stop immediately** — do not attempt to create files or directories manually.

## Rules

- **All subcommands are non-interactive.** Every `tm` subcommand runs without prompts — missing required arguments produce guide-style errors. Only bare `tm` (no subcommand) launches the interactive TUI. Use `-j`/`--json` when you need structured output.
- **Never run `tm` mutations in parallel.** Every `tm` mutation (create, update, claim, blocker) auto-commits to git. Running two mutations concurrently causes git index.lock contention — commands hang or fail silently. Always run mutation commands **sequentially**, one at a time. Read-only commands (`show`, `show next`, `show last`, `domains`) are safe to parallelize.
- **Claim before working.** `tm claim <id>` or `tm claim next`.
- **One task at a time.** Finish or get blocked before moving on.
- **Don't branch off.** Discovered something? Create a task for it and go back to your current work.
- **When blocked, create a blocker and stop.** `tm create --title "..." --blocks <your-task-id>` moves your task back to ready automatically. Exit — a fresh agent picks up the blocker.
- **Commit your work, then mark done.** `tm update <id> --state done --summary "..."` after committing code/artifacts. The summary is required; focus it on how the work diverged from the original task body.
- **Never mark parent tasks done.** The CLI cascades automatically when all children are terminal.
- **Infrastructure problems get urgent tasks.** `tm create --title "..." --priority urgent` at the project root. Don't debug infra yourself — move on.

## Core Concepts

**States** — Tasks have 5 states: `backlog → ready → in-progress → done/dropped`. Terminal states are `done` and `dropped`. Key transitions:
- `backlog → ready` via `tm update <id> --state ready` (activates entire subtree)
- `ready → backlog` via `tm update <id> --state backlog` (moves entire subtree)
- `ready → in-progress` via `tm claim`
- `in-progress/ready → done` via `tm update <id> --state done --summary "..."` (summary required; requires all blockers and children terminal)
- `any non-terminal → dropped` via `tm update <id> --state drop` (also drops all non-terminal descendants)
- Backlog tasks cannot be claimed or completed directly — activate first.

**Hierarchy** — Tasks form a tree via `--parent <id>`. Parent `00000` is root. Parents exist to group children; they complete automatically.

**Blocking** — `--blocks <id>` or `tm blocker <task> <task> [task...]` creates a DAG of dependencies. The chain form makes each task block the next, so `tm blocker A B C` makes A block B and B block C, applied atomically in one commit. Blocked tasks can't be claimed. Cycles are rejected (including a cycle the chain forms on its own).

**Priority** — `--priority <low|medium|high|urgent>` or `--priority <0-3>` (medium is the default when omitted). Blockers auto-inherit priority from the tasks they block. The `tm show next` algorithm picks: highest priority → shortest path to branch completion → most recently created.

**Cascade** — When all children of a parent reach a terminal state (done/dropped), the parent is automatically marked done, recursively upward. A backlog sibling prevents cascade since backlog is non-terminal. Dropping a task also cascades downward: all non-terminal descendants (backlog, ready, in-progress) are dropped. Descendants already in a terminal state (done, dropped) are left unchanged.

**taskAppend** — Config hooks in `config.yaml` that run shell commands when `tm show --full` displays a task and append their output. Each entry has a name, a command template, and an optional timeout (default 10s). Template variables: `{{.ID}}`, `{{.Title}}`, `{{.State}}`, `{{.Files}}`, `{{.Domains}}`, `{{.Priority}}`. Template functions: `join` (joins slices), `quote` (shell-quotes a string). Suppress with `tm show --full --no-hooks`. Example config:

```yaml
taskAppend:
  - name: lint-check
    command: "golangci-lint run {{.Files}}"
    timeout: 15s
```

**taskGuards** — Named guard commands in `config.yaml` that gate completion. A task references guards by name (`tm create --guards <list>`, `tm update --guards <delta>` using the +/- delta syntax, validated against config). A guard runs exactly when its task transitions to done — directly via `tm update <id> --state done --summary "..."` or by the cascade that same call triggers — never for a descendant's completion. On `--state done`, tm computes the completion set (the target plus every ancestor that will cascade to done because all its children become terminal) and runs every guard in that set, from the target upward, **fail-fast**: the first non-zero exit or timeout aborts everything — nothing is marked done, the task stays in-progress, and the failing guard's name and combined output are returned. Same template variables/functions as `taskAppend` (`{{.ID}}`, `{{.Title}}`, `{{.State}}`, `{{.Priority}}`, `{{.Files}}`, `{{.Domains}}`, `join`, `quote`); timeout defaults to 5m. Example config:

```yaml
taskGuards:
  - name: Test
    command: "go test ./..."
    timeout: 5m
  - name: Lint
    command: "golangci-lint run {{.Files}}"
    timeout: 1m
```

**Backlog inheritance** — Creating a child under a backlog parent automatically inherits the backlog state, even without `--state backlog`. This keeps subtrees consistent.

**Cross-state conflict resolution** — Blocking relationships cannot cross the backlog/ready boundary. If you create a dependency between a backlog task and a ready/in-progress task, `tm` detects the conflict and offers resolution: (1) activate the backlog tree, (2) move the ready tree to backlog, or (3) abort. In non-interactive mode, it shows the options and exits with an error.

## Strengths

- **Session-sized tasks.** Each task maps to a focused unit of work that one agent can complete in a single session (~150k tokens), reading only the task body. A task may produce multiple commits.
- **Domain-agnostic.** Tasks can be anything: writing code, researching a topic, interviewing a user, running tests, calling an API, reviewing a PR.
- **Meta-tasks.** A task can instruct its worker to create more tasks. This is recursive scaffolding — a research task spawns subtopic tasks, a planning task spawns implementation tasks. This is the CLI's most powerful pattern.
- **Fresh context per agent.** Artifacts (code, research files, reviews) bridge between agents. Each agent starts clean, reads what it needs, does one task.
- **Laser focus.** Blockers and side-tasks let you capture ideas without losing focus. Create the task, forget it, stay on track.
- **DAG navigation.** Check ancestors and blockers to understand why a task exists and what depends on it: `tm show <parent-id>` (shows ancestors and children), `tm show <sibling-id>`.
- **Git-backed state.** Task history moves with code history. Every commit captures both. Plans are living artifacts.

## Working with Tasks

### Claiming

```
tm claim next                    # pick the highest-priority available task
tm claim next --parent <id>      # scope to a subtree
tm claim <id>                    # claim a specific task
```

Read the claimed task carefully — its title, description, and body contain your instructions.

### During work

- **Stay focused** on the claimed task.
- **Record findings** with `tm update <id> --body "..."` so future agents have context.
- **Side-discoveries**: `tm create --title "..." --parent <relevant-parent> --files <files>` then return to your task.
- **Blocked**: `tm create --title "..." --blocks <your-task-id>` then stop working.

### Finishing

```
# commit your work first, then:
tm update <your-task-id> --state done --summary "what was accomplished, esp. how it diverged from the task body"
```

### Understanding context

```
tm show <id>                     # frontmatter + artifacts + ancestors + children
tm show <id> --body              # adds task body
tm show <id> --full              # adds body + domain knowledge + hooks
tm show next --parent <id> --json        # what's available in a subtree
```

## Command Reference

| Command | What it does |
|---|---|
| `tm create --title <title> --parent <id>` | Create a task (medium priority) |
| `tm create --title <title> --blocks <id>` | Create a blocker (inherits priority) |
| `tm create --title <title> --blocked-by <id>` | Create a task blocked by another |
| `tm create --title <title> --priority <low\|medium\|high\|urgent\|0-3>` | Create with explicit priority |
| `tm create --title <title> --state backlog` | Create in backlog state instead of ready |
| `tm create --title <title> --body <text>` | Create with body content |
| `tm create --title <title> --description <text>` | Create with short description |
| `tm create --title <title> --files <list>` | Attach file references (comma-separated) |
| `tm create --title <title> --domains <list>` | Attach domains from config |
| `tm create --title <title> --guards <list>` | Attach guards from config taskGuards |
| `tm claim next --parent <id>` | Claim the next prioritized task |
| `tm claim <id>` | Claim a specific task |
| `tm update <id> --state done --summary "..."` | Mark done — summary required (cascades up) |
| `tm update <id> --state drop` | Mark as won't-do (cascades down to descendants, then up to parents) |
| `tm update <id> --state ready` | Activate a backlog subtree → ready |
| `tm update <id> --state backlog` | Move a ready subtree → backlog |
| `tm show <id>` | Frontmatter + artifacts + ancestors + children |
| `tm show <id> --body` | Adds task body |
| `tm show <id> --full` | Adds body + domain knowledge + hooks |
| `tm show <id> --full --no-hooks` | Full output without hook output |
| `tm show <id> [--body] [--full] --json` | View as JSON |
| `tm show next --parent <id> --json` | Available tasks by priority |
| `tm show last --json` | Most recently completed root task |
| `tm update <id> --body <text>` | Replace body content |
| `tm update <id> --title <text>` | Update title |
| `tm update <id> --description <text>` | Update short description |
| `tm update <id> --priority high` | Escalate priority |
| `tm update <id> --artifacts <delta>` | Add/remove artifacts in task folder (`name` or `+/path` adds, `-name` removes; use `--artifacts=-x` to remove first). A path may also be a directory — its whole tree is stored |
| `tm update <id> --files <delta>` | Add/remove file references (bare/`+path` adds, `-path` removes; use `--files=-x` to remove first) |
| `tm update <id> --domains <delta>` | Add/remove domains (bare/`+name` adds, `-name` removes; use `--domains=-x` to remove first) |
| `tm update <id> --guards <delta>` | Add/remove guards (bare/`+name` adds, `-name` removes; use `--guards=-x` to remove first) |
| `tm blocker <task> <task> [task...]` | Declare a chain of blockers (each task blocks the next) |
