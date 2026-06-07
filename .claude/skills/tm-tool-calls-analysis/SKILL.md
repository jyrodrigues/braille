---
name: tm-tool-calls-analysis
description: Use when analyzing tool call logs to improve domain knowledge and agent workflows. Reads task-manager/tool-calls.log, creates analysis tasks by session, and produces actionable improvements.
allowed-tools: Bash(tm *), Bash(wc *), Bash(jq *), Bash(cat *), Read, Grep, Glob
---

# /tm-tool-calls-analysis

Analyzes `task-manager/tool-calls.log` to find agent behavior patterns that reveal gaps in domain knowledge. Creates a task DAG: one analysis task per session, a consolidation task, and a cleanup task.

Read the `/task-manager` skill first to understand the `tm` CLI, task hierarchy, blocking, and priority.

## Prerequisites

Before starting, verify the project is initialized:

```
tm domains
```

If this returns an error about "no tasks directory found", tell the user to run `tm init` first and **stop immediately** — do not attempt to create files or directories manually.

## Step 1: Assess the Log

Check if the log exists and has content:

```bash
wc -l task-manager/tool-calls.log
jq -r '.session' task-manager/tool-calls.log | sort -u | wc -l
```

If the file doesn't exist or is empty, tell the user "No tool call logs to analyze" and stop.

Report to the user: "Found N lines across M sessions."

## Step 2: Read All Domain Knowledge Files

- Read `task-manager/config.yaml` to get the list of domains.
- Read every domain knowledge file listed there.
- Hold them in context — analysis tasks will compare agent behavior against these files.

## Step 3: Plan the Task DAG

### Parent task

```bash
tm create --title "Analyze tool call logs for domain-knowledge improvements"
```

Save the parent ID for all subsequent tasks.

### Analysis tasks — one per session

Extract the list of unique sessions:

```bash
jq -r '.session' task-manager/tool-calls.log | sort -u
```

**Chunking strategy:**
- Sessions with >= 20 log lines get their own dedicated analysis task.
- Sessions with < 20 log lines are batched together, up to 5 sessions per task.

For each analysis task, the body must include:

1. The specific session ID(s) to analyze.
2. Instructions to extract those lines:
   ```
   jq 'select(.session == "SESSION_ID")' task-manager/tool-calls.log
   ```
3. Instructions to read ALL domain knowledge files (list them explicitly with full paths).
4. The analysis focus checklist (see below).
5. Save findings as a research artifact.

```bash
tm create --title "Analyze tool call sessions: SESSION_IDS" \
  --parent <parent-id> \
  --domains research \
  --body "..."
```

### Consolidation task

One task, blocked by all analysis tasks. The body must include:

- The upstream analysis task IDs whose artifacts to read.
- Merge findings, deduplicate, and prioritize by frequency and impact.
- Use `AskUserQuestion` to interview the user about each proposed change — present one finding at a time with options:
  - **apply** — modify the domain knowledge file or CLAUDE.md
  - **skip** — not worth acting on
  - **new hook** — propose a guard hook for this pattern
- Only after user approval: edit domain knowledge files and/or CLAUDE.md.
- Propose new guard hooks if patterns warrant them.

```bash
tm create --title "Consolidate analysis and interview user" \
  --parent <parent-id> \
  --blocked-by <all-analysis-task-ids> \
  --domains research \
  --body "..."
```

### Cleanup task

One task, blocked by the consolidation task. The body must include:

- Instructions to present a summary of what was changed.
- Use `AskUserQuestion` to ask: "Would you like to clear the tool call logs?"
- If yes: truncate `task-manager/tool-calls.log` (write empty file).
- If no: leave logs for future analysis.

```bash
tm create --title "Cleanup: summarize changes and optionally clear logs" \
  --parent <parent-id> \
  --blocked-by <consolidation-task-id> \
  --body "..."
```

## Analysis Focus

Instruct every analysis task to look for these patterns:

1. **Repeated failures** — Bash commands that fail (non-zero exit) before the agent tries the correct command. Suggests missing documentation about the right approach.
2. **Excessive searching** — Sessions where the agent reads many files or runs many Grep/Glob calls to find something. Suggests missing file path documentation in domain knowledge.
3. **Wrong tool usage** — Agent using `go build .` instead of `just build`, or other known anti-patterns from CLAUDE.md or domain knowledge. Suggests stronger wording is needed.
4. **Redundant work** — Agent doing the same operation multiple times in a session. Suggests unclear instructions.
5. **Hook violations** — Guard hook blocks appearing in logs. Agents are still attempting forbidden actions. The rule needs to be in domain knowledge, not just a hook.
6. **Missing patterns** — Common sequences that could be documented as standard workflows (e.g., "always run X before Y").

For each finding, the analysis agent must record:
- **Pattern type** (one of the six above)
- **Session ID(s)** where it appeared
- **Relevant log lines** (abbreviated)
- **Which domain knowledge file is affected** (or "new" if none covers it)
- **Suggested fix** — specific text to add, update, or remove

## Step 4: Output the Tree

After creating all tasks:

```bash
tm show <parent-id>
```

Print the task (which includes children) for the user to review. You're done.

## Rules

- **Don't analyze logs yourself.** This skill only creates the task DAG. Workers execute the actual analysis.
- **Use `research` domain.** Analysis and consolidation tasks carry the `research` domain so workers know how to handle artifacts.
- **One finding, one decision.** During consolidation interviews, present findings individually — don't batch them into a single approval.
- **Explicit session IDs.** Every analysis task body must list the exact session IDs to examine.
- **List all domain knowledge files.** Every analysis task body must list all domain knowledge file paths so the worker can compare against them without having to discover them.
