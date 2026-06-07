---
name: tm-research-plan-implement
description: Use when given a high-level goal that needs extensive multi-agent research, user input, and structured planning before implementation. Scaffolds research tasks across multiple agents and produces a task DAG ready for execution via /task-manager.
allowed-tools: Bash(tm *), Read, Write, Grep, Glob
---

# /tm-research-plan-implement

Turns a high-level goal into an executable task DAG. Read the `/task-manager` skill first — all task management goes through the `tm` CLI.

This skill is rigid. Follow the phases in order. Do not skip phases.

## Prerequisites

Before starting, verify the project is initialized:

```
tm domains
```

If this returns an error about "no tasks directory found", tell the user to run `tm init` first and **stop immediately** — do not attempt to create files or directories manually.

## Phase 0: Create the parent task

```
tm create --title "<goal> — planning" --description "Research, interview, and plan for: <goal>"
```

This is the project root. Note its ID (i.e. <project-id>, e.g. `00171`). All following tasks are children of this.

## Phase 1: Broad Research (you do this)

Research the goal broadly. Read relevant code, docs, prior art. Write your findings to a temp file and save it to a task you'll promptly mark as done:

```
tm create --title "Broad research: <goal>" --parent <project-id> --domains research
# write findings to /tmp/broad.md
tm update <broad-task-id> --artifacts /tmp/broad.md
tm update <broad-task-id> --state done --summary "what the research found, esp. surprises vs. the task body"
```

The output must answer: what exists today, what needs to change, what are the major unknowns.

## Phase 2: Identify Topics (you do this)

From your broad research, identify 3–7 major topics that need deep investigation before planning can begin (in rare instances there could be more topics, if so, ask the user if they're fine with researching them all). Each topic should be a distinct area of concern (e.g., "data model migration", "API routing", "performance constraints", "prior art github reference project").

List the topics. You'll create tasks for them next.

## Phase 3: Create Task DAG (you do this)

Create the full task DAG using the `tm` CLI. Every subsequent phase is encoded as tasks with proper parent-child hierarchy and blocking relationships.

**Create tasks one at a time.** Each `tm create` auto-commits to git — never send multiple create calls in the same parallel tool-call batch.

### Step 1: Create research tasks (one per topic)

For each topic identified in Phase 2:

```
tm create --title "Research: <topic>" --parent <project-id> --domains research,task-creation --body "Context: we are planning <goal>.

Read the broad research artifact from task <broad-task-id>.

Research <topic> in depth. Explore the codebase, read docs, search for prior art (you can use subagents for these if it's too much, but keep focused on the research <topic>).

Create child tasks under this task for any subtopics that need separate deep-dives. Each subtopic task must carry the \`research\` domain.

When all subtopics are done (or if no subtopics needed), write your consolidated topic findings and save as an artifact. Mark this task done."
```

### Step 2: Create consolidation task

```
tm create --title "Consolidate research" --parent <project-id> --blocked-by <all-research-task-ids> --domains research --body "Read artifacts from each research task (<list-research-task-ids>). Synthesize all findings into a single document. Structure: key findings, open questions, risks, constraints, and recommendations."
```

### Step 3: Create user interview prep task

```
tm create --title "Prepare user interview questions" --parent <project-id> --blocked-by <consolidation-id> --domains research --body "Read the consolidated research artifact from task <consolidation-id>.

Draft a focused set of questions for the user that resolve open questions, confirm assumptions, and clarify priorities. Save with sections: Questions, (leave Responses blank for next task)."
```

### Step 4: Create user interview task

```
tm create --title "Conduct user interview" --parent <project-id> --blocked-by <interview-prep-id> --domains research --body "Read the interview questions artifact from task <interview-prep-id>.

Present each question to the user and record their responses. Save the completed interview (questions + responses) as an artifact.

Do not interpret or filter — capture the user's words directly."
```

### Step 5: Create plan task

```
tm create --title "Write implementation plan" --parent <project-id> --blocked-by <interview-id> --domains research --body "Read the consolidated research from task <consolidation-id> and the interview responses from task <interview-id>.

Write the implementation plan covering:
- Goals and non-goals
- Architecture / approach
- Phases with scope boundaries
- Risks and mitigations
- Open decisions (if any remain)

Save the plan as an artifact."
```

### Step 6: Create plan review task

```
tm create --title "Review plan with user" --parent <project-id> --blocked-by <plan-id> --domains research --body "Read the implementation plan artifact from task <plan-id>.

Present the plan to the user. Collect feedback, objections, and refinements. Loop until the user is satisfied with the plan.

Save the user's feedback, agreed changes, and final decisions as an artifact.

Then ask the user whether the implementation tasks should be created as **backlog** (planned for later) or **ready** (ready for workers now).

Use AskUserQuestion with options: 'Ready (ready for workers)' vs 'Backlog (planned for later)'.

Save a second artifact with: '# Backlog Decision' section with the user's choice."
```

### Step 7: Create detailed task DAG task

```
tm create --title "Create implementation task DAG" --parent <project-id> --blocked-by <review-id> --domains research,task-creation --body "Read the implementation plan artifact from task <plan-id> and the plan review artifact from task <review-id>.

Create a new project parent task for implementation. Under it, create parent tasks for each phase/scope area, and under those, create leaf tasks (each completable by a single agent in one session, ~150k tokens) with:
- Clear title describing the deliverable
- Body with specific instructions, code examples where helpful, and file paths
- Proper --blocked-by relationships (e.g., phase 1 may block later phases, but independent phases should not block each other)
- **\`--files\` listing the codebase files the task will create or modify.** This is for files inside the current codebase only. Omit \`--files\` for tasks that don't touch codebase files (research, interviews, external analysis). For references to files in other codebases, put them in the body instead.

Each leaf task should be completable by a fresh agent with no prior context beyond reading the task body and referenced/related tasks and artifacts.

Run \`tm domains\` to check the available domains. It's critical that you add the right domains to each task, this is a core stregth of this workflow. When in doubt lean towards adding the domain.

IF the user decided this implementation should be in the backlog, then use \`--state backlog\` for EVERY task created, including the top-level parent, and print: 'Created N tasks in backlog. Run \`tm update <implementation-project-id> --state ready\` when ready to start work.'

This is CRITICAL because there might be active workers pulling tasks and if we create without \`--state backlog\` the tasks are marked as "ready" and a worker might pick them up.

Mark this task done. The planning project is complete."
```

## Done

After Phase 3, your work is finished. The task DAG encodes the entire remaining workflow. Agents executing via `/tm-worker` will pick up tasks in priority/dependency order and drive the process to completion.

Run `tm show <project-id>` to verify the DAG looks right before exiting.
