---
name: tm-review
description: Systematic review of domain knowledge files against the actual codebase. Creates a task DAG that deep-reads code, compares against existing knowledge, and interviews the user to resolve discrepancies.
allowed-tools: Bash(tm *), Bash(git log *), Bash(git diff *), Read, Write, Edit, Grep, Glob
---

# /tm-review

Creates a task DAG for systematic comparison of domain knowledge files against the actual codebase. Finds stale docs, new patterns, and contradictions — then interviews the user to resolve each one.

Read the `/task-manager` skill first to understand the `tm` CLI, task hierarchy, blocking, and priority.

## Prerequisites

Before starting, verify the project is initialized:

```
tm domains
```

If this returns an error about "no tasks directory found", tell the user to run `tm init` first and **stop immediately** — do not attempt to create files or directories manually.

## Two Modes

- **Full sweep:** `task-manager/domain-knowledge/last-reviewed.txt` doesn't exist, or the user explicitly requests a full review.
- **Incremental:** `task-manager/domain-knowledge/last-reviewed.txt` exists — scope the review to areas changed since that date using `git log --since=<date>`.

Check which mode applies before proceeding.

## Workflow

Do Phases 1–3 in the current session. The tasks you create will be executed later by workers.

### Phase 1: Measure

Understand the codebase scope:

- Count files and approximate LOC per top-level directory.
- List all domains from `tm domains`.
- Read each domain knowledge file in `task-manager/domain-knowledge/`.
- **Incremental only:** run `git log --since=<date> --name-only --pretty=format:` to identify changed files. Group changes by domain.

### Phase 2: Plan

Decide the task breakdown:

- One deep-read task per domain with relevant code changes (incremental) or per major codebase area (full sweep).
- Minimum: 1 deep-read per language domain + 1 for architecture.
- One consolidation+interview task per domain.
- One finalization task.

Present the plan to the user: "I'll create N deep-read tasks and M consolidation tasks covering these areas: ..." Get confirmation before proceeding.

### Phase 3: Create DAG

#### Step 1: Parent task

```
tm create --title "Knowledge review — <date>" --description "Systematic review of domain knowledge against codebase"
```

#### Step 2: Deep-read tasks

One per planned area. Each deep-read task body must include:

- The specific directories and file patterns to read.
- The domain knowledge file(s) to compare against.
- Instructions to flag: **new patterns** not in knowledge, **stale documentation** that doesn't match code, **contradictions** between knowledge and code.
- Frequency counts: how many files follow each pattern, how widespread is the discrepancy.

```
tm create --title "Deep-read: {area}" \
  --parent <review-parent> \
  --body "..." \
  --domains research,<relevant-domain>
```

#### Step 3: Consolidation+interview tasks

One per domain. Blocked by all deep-read tasks that feed into it. Each consolidation task body must include:

- The upstream deep-read task IDs whose artifacts to read.
- The domain knowledge file to update.
- Instructions to interview the user for each finding:

For **new patterns**:
- **convention** — add to the Conventions section of the knowledge file
- **boundary** — add to the Boundaries section
- **skip** — not worth documenting

For **stale documentation**:
- **remove** — delete the outdated content
- **update** — rewrite to match current code
- **skip** — leave as-is

For **contradictions** (knowledge says X, code does Y):
- **update knowledge** — change the knowledge file to match the code
- **update codebase** — create a new task to change the code to match the knowledge
- **skip** — leave the discrepancy

Soft cap on volume: if more than 15 findings, ask the user: "Found N patterns — review all or top 10 by impact?"

```
tm create --title "Consolidate + interview: {domain}" \
  --parent <review-parent> \
  --blocked-by <deep-read-ids> \
  --body "..." \
  --domains research,domain-knowledge
```

All consolidation tasks must carry the `domain-knowledge` domain (safety gate) and `research` domain (artifact handling).

#### Step 4: Finalization task

Blocked by all consolidation tasks. Writes today's ISO date to `task-manager/domain-knowledge/last-reviewed.txt`.

```
tm create --title "Finalize knowledge review" \
  --parent <review-parent> \
  --blocked-by <consolidation-ids> \
  --body "Write today's date (ISO format) to task-manager/domain-knowledge/last-reviewed.txt" \
  --domains domain-knowledge
```

#### Step 5: Verify

```
tm show <review-parent>
```

Print the task (which includes children) for the user to review. You're done.

## Rules

- **Never run `tm` mutations in parallel.** Each `tm create`/`update` auto-commits to git — never send multiple mutation calls in the same parallel tool-call batch. Create tasks one at a time.
- **Don't edit knowledge files yourself.** This skill only creates the task DAG. Workers execute the actual reviews.
- **Use `research` domain.** Deep-read and consolidation tasks carry the `research` domain so workers know how to handle artifacts.
- **Consolidation tasks carry `domain-knowledge` domain.** This triggers the safety gate requiring user approval for all knowledge file edits.
- **One finding, one decision.** During interviews, present findings individually — don't batch them into a single approval.
