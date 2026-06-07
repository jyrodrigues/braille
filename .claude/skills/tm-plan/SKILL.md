---
name: tm-plan
description: Use when given a goal that needs planning before implementation. Researches, interviews the user, and produces a task DAG — all in one session.
allowed-tools: Bash(tm *), Read, Write, Grep, Glob, WebSearch, WebFetch
---

# /tm-plan

Turns a goal into an executable task DAG in a single session. Read the `/task-manager` skill first — all task management goes through the `tm` CLI.

Three phases, done in order: research, interview, create tasks.

## Prerequisites

Before starting, verify the project is initialized:

```
tm domains
```

If this returns an error about "no tasks directory found", tell the user to run `tm init` first and **stop immediately** — do not attempt to create files or directories manually.

## Phase 1: Research

Research the goal yourself. Read relevant code, docs, and search for prior art. Hold your findings in context — no artifact files needed.

If the research is too much, feel free to run subagents to help on your research.

By the end you should know: what exists today, what needs to change, what the major unknowns are, and what decisions the user needs to make.

## Phase 2: Interview

Present your findings and propose an approach. Then use AskUserQuestion to resolve open decisions, confirm assumptions, and clarify priorities. Iterate until the user confirms the plan is solid.

Guidelines for the interview:
- Lead with a concise summary of what you found and your proposed approach.
- Ask targeted questions — don't dump everything at once. 1-3 questions per round.
- Use AskUserQuestion options to present concrete choices (e.g., "JWT vs session cookies" not "what auth approach?").
- Ask whether this should be created as **backlog** (planned for later) or **ready** (ready for workers now). Use AskUserQuestion with options: "Ready (ready for workers)" vs "Backlog (planned for later)".
- After each round, summarize what's been decided and what remains.
- Repeat until the user says the plan is ready.

## Phase 3: Create Tasks

Once the user approves, create the full task DAG.

**Create tasks one at a time.** Each `tm create` auto-commits to git — never send multiple create calls in the same parallel tool-call batch.

### Step 1: Project parent

```
tm create --title "<goal>" --description "<one-line summary of the agreed plan>"
```

Note the ID (e.g., `00050`). All tasks below are children of this.

### Step 2: Phase/area parents (if needed)

If the plan has distinct phases or areas, create parent tasks to group them:

```
tm create --title "<phase name>" --parent <project-id>
```

### Step 3: Leaf tasks

Create leaf tasks under the appropriate parent. Each leaf must be completable by a single agent in one session (~150k tokens), reading only the task body.

Run `tm domains` to check the available domains. It's critical that you add the right domains to each task, this is a core stregth of this workflow. When in doubt lean towards adding the domain.

```
tm create --title "<clear deliverable title>" \
  --parent <parent-id> \
  --blocked-by <dependency-ids> \
  --body "<instructions with file paths, code examples, acceptance criteria>" \
  --domains <domain1>,<domain2> \
  --files <file1>,<file2>
```

Rules for leaf tasks:
- Each task should be completable by a single agent in one session (~150k tokens), reading only the task body.
- Body includes specific file paths, function names, and code examples where helpful.
- **Always include `--files`** listing the codebase files the task will touch (create, modify, or read heavily) — files **inside the current codebase only**. Omit `--files` for tasks that don't touch codebase files (research, interviews, external analysis). For files in other codebases, mention them in the `--body` instead.
- Use `--blocked-by` for real dependencies between tasks. Don't over-constrain — independent tasks should be parallelizable.
- Set `--priority high` for critical-path tasks, `--priority low` for nice-to-haves.

### Step 4: Verify

```
tm show <project-id>
```

Print the task (which includes children) for the user to review.

### Step 5: Backlog (if chosen)

If the user chose backlog during the interview, every task must be created with `--state backlog`, e.g.

```
tm create --title "<goal>" --description "<one-line summary of the agreed plan>" --state backlog
# or
tm create --title "<phase name>" --parent <project-id> --state backlog
# or
tm create --title "<clear deliverable title>" \
  --parent <parent-id> \
  --blocked-by <dependency-ids> \
  --body "<instructions with file paths, code examples, acceptance criteria>" \
  --domains <domain1>,<domain2> \
  --files <file1>,<file2> \
  --state backlog
```

This is CRITICAL because there might be active workers pulling tasks and if we create without `--state backlog` the tasks are marked as "ready" and a worker might pick them up.

Print: "Created N tasks in backlog. Run `tm update <project-id> --state ready` when ready to start work."

If the user chose ready (or didn't specify), skip this step — tasks are already in ready state and ready for workers.
