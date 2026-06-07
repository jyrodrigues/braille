---
name: tm-recap
description: Summarizes what was accomplished in a completed task tree. Reads all descendant tasks and git commits to present a recap to the user.
allowed-tools: Bash(tm *), Bash(git log *), Bash(git diff *), Bash(git show *), Read, Grep, Glob
---

# /tm-recap

Summarizes what was accomplished in a completed task tree. Use this after a `/tm-worker` loop finishes to understand what the agents did.

## Usage

- `/tm-recap` — recap the most recently completed root task
- `/tm-recap <task-id>` — recap a specific task

## Workflow

### 1. Identify the target task

**If a task ID was provided:** Use it directly. Run `tm show <task-id> -j` to confirm it exists and is done.

**If no task ID was provided:** Find the most recently completed root task:

```bash
tm show last -j
```

Parse the JSON output to get the task ID. If the command fails or returns no task, tell the user: "No completed root tasks found." and stop.

### 2. Read the full task tree

Starting from the target task, read it and all its descendants recursively:

1. Run `tm show <task-id> --body` to get the task's title, state, and body.
2. The output includes a `children:` line listing child IDs. For each child, recursively run `tm show <child-id> --body`.
3. Build a mental map of the full tree: which tasks were done, what each one accomplished, and how they relate.

Keep track of every task ID in the tree — you'll need the full set for the next step.

### 3. Gather git history

Find the commit range that encompasses all work done for this task tree:

1. **First commit**: Find the earliest `task-manager: claim` commit for any task in the tree:
   ```bash
   git log --oneline --reverse --grep="task-manager: claim 00<id>" | head -1
   ```
   Run this for the root task ID first. If the root was never claimed directly (it may only have been auto-completed by cascade), try its first child.

2. **Last commit**: Find the most recent `task-manager: done` commit for any task in the tree:
   ```bash
   git log --oneline --grep="task-manager: done 00<id>" | head -1
   ```
   Use the root task's done commit, which is always the last one (cascaded after all children finish).

3. **Get all commits in the range** (excluding task-manager bookkeeping commits to focus on actual work):
   ```bash
   git log --oneline <first-commit>^..<last-commit> | grep -v "^.\{8\} task-manager:"
   ```

4. If you want more detail on specific commits, use `git show --stat <hash>` to see which files were changed.

### 4. Read key artifacts

If any tasks in the tree produced artifacts (files inside `task-manager/tasks/<id>/`), read them. Artifacts often contain research findings, interview results, or analysis that gives context to the work.

Check for artifacts:
```bash
ls task-manager/tasks/<id>/
```
Any file that isn't `task.md` is an artifact. Read the important-looking ones (`.md` files, analysis results, etc.).

### 5. Present the recap

Structure your summary as follows:

**Title and scope**: What was the root task about? One sentence.

**What was accomplished**: A bulleted list of the concrete outcomes. Focus on *what changed* — new features, bug fixes, refactors, new files created, patterns established. Group related items together. Reference specific task IDs parenthetically where useful.

**Key decisions**: If the task tree involved research or interviews, summarize the important decisions that were made and why.

**Files changed**: List the key files that were created or modified (from git history), grouped by area. Don't list every single file — focus on the important ones.

**Stats**: Number of tasks completed, number of commits, approximate scope.

Keep it concise but complete. The user wants to quickly understand what happened, not read every task body verbatim.

## Rules

- **Read-only.** This skill never modifies tasks, files, or git history.
- **No task creation.** Don't create follow-up tasks — just report.
- **Be concise.** Summarize, don't dump. The user can always `tm show <id> --full` for details.
- **Focus on outcomes.** The user cares about what changed in the codebase, not the process.
