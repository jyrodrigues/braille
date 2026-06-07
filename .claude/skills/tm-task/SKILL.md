---
name: tm-task
description: Quick task execution. Creates a task from user input, claims it, does the work, commits, and marks done — all in one session. Use for ad-hoc work that should be tracked.
allowed-tools: Bash(tm *), Bash(git *), Read, Write, Edit, Grep, Glob, Task, WebSearch, WebFetch
---

# /tm-task

Creates a task, does it, and marks it done — all in one session. This is the "do it now, track it" workflow.

Read the `/task-manager` skill first to understand the `tm` CLI, task hierarchy, blocking, and priority.

## When to use this vs other skills

- **`/tm-task`** — You know what needs to be done and a single agent can complete it in one session (~150k tokens), reading only the task body. You want it tracked.
- **`/tm-plan`** — The goal needs decomposition into multiple tasks for multiple agents.
- **`/tm-worker`** — Tasks already exist in the queue. You're pulling from it.

If during your research you realize the work needs to be broken into subtasks for different agents, **stop and tell the user** to use `/tm-plan` instead. Do not decompose into subtasks yourself.

## Prerequisites

Before starting, verify the project is initialized:

```
tm domains
```

If this returns an error about "no tasks directory found", tell the user to run `tm init` first and **stop immediately** — do not attempt to create files or directories manually.

## Workflow

### 1. Research (light)

The user's argument is your goal. Before creating the task, orient yourself:

- Read relevant source files to understand what exists.
- Check for patterns, conventions, and related code.
- Identify which files need to change.

Keep this quick — just enough to write a good task body and pick the right domains.

If the work clearly needs decomposition into subtasks for multiple agents, stop here and tell the user: "This needs multiple agents working separate subtasks. Consider using `/tm-plan` to break it down."

### 2. Create and claim

Run `tm domains` to see available domains. Pick the ones relevant to the work.

Create the task:

```
tm create --title "<clear title>" \
  --body "<what needs to happen, file paths, acceptance criteria>" \
  --domains <domain1>,<domain2> \
  --files <file1>,<file2>
```

**File references (`--files`):** Always include `--files` listing the codebase files the task will touch (create, modify, or read heavily) — files **inside the current codebase only**. Omit `--files` for tasks that don't touch codebase files (research, interviews, external analysis). For files in other codebases, mention them in the `--body` instead.

Note the returned ID. Then immediately claim it:

```
tm claim <id>
```

### 3. Do the work

Execute what the task requires. This could be writing code, creating files, updating configs, etc.

**Stay focused.** Only do what the task asks. If you discover something unrelated, create a task for it (`tm create --title "..." --parent <relevant-parent> --files <files>`) and return to your work.

**If blocked:** Create a blocker task (`tm create --title "..." --blocks <your-task-id>`) and stop. Tell the user what blocked you.

### 4. Verify

Before marking done, verify your work:

- If you wrote code, make sure it compiles/runs.
- If there are acceptance criteria, check each one.
- Run relevant tests if they exist.

### 5. Commit and done

Commit your work referencing the task:

```
git add <files>
git commit -m "<task-id>: <what you did>"
```

Multiple commits per task are fine — commit at natural checkpoints.

### 6. Ask for user validation

Now ask the user if what was done is on par with their expectations. If not, keep working with them. If it is AND ONLY IF THE USER SAID TO DO THIS, mark the task as done:

```
tm update <task-id> --state done --summary "what was accomplished, esp. how it diverged from the task body"
```

If `done` prints a working-tree note that files are still untracked or uncommitted, resolve it: commit work that belongs to the task, attach keepers with `tm update <task-id> --artifacts +<path>`, or discard scratch/build leftovers. A clean tree prints no note.

## Rules

- **Single task only.** One task, completable by a single agent in one session (~150k tokens), reading only the task body. If it needs subtask decomposition, use `/tm-plan`.
- **Commit before done.** Always commit artifacts before `tm update <id> --state done --summary "..."`.
- **No gold-plating.** Do exactly what the goal asks, nothing more.
- **Track blockers.** If blocked, create a blocker task and stop working.
