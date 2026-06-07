---
description: How to store, retrieve, and consolidate research artifacts using task folders
---
# Research Artifacts

## Scope

Governs any task that produces research output, reads upstream research, or consolidates
findings from multiple research tasks. This includes broad research, deep-read tasks,
topic investigations, and consolidation tasks.

## Saving Research Output

Write findings to a temp file, then store in the task folder:

1. Write to `/tmp/<slug>.md`
2. Run `tm update <task-id> --artifacts /tmp/<slug>.md`
3. The file is copied into the task's folder and committed automatically

The temp file name should be descriptive (e.g., `/tmp/research-auth-patterns.md`).

## Reading Upstream Artifacts

When a task depends on research from an upstream task:

1. Run `tm show <upstream-task-id>` — artifacts are listed under "Artifacts"
2. Read artifact files from `task-manager/tasks/.../<upstream-task-id>/<artifact-file>`

Always read from task folders, never from `/tmp/`.

## Consolidation

Consolidation tasks synthesize findings from multiple research tasks into a single document.
Pattern:

1. For each upstream research task ID, run `tm show <id>` to find its artifacts
2. Read each artifact from `task-manager/tasks/<id>/`
3. Synthesize into a structured document: key findings, open questions, risks, constraints,
   recommendations
4. Save the consolidated output via `tm update <this-task-id> --artifacts /tmp/consolidated.md`

Be concise — consolidation documents are inputs for downstream tasks (interviews, planning).

## Research File Naming

Use descriptive slugs that include the topic:

- Broad research: `broad-<goal>.md`
- Topic research: `<topic-slug>.md`
- Deep-read output: `patterns-{domain}-{scope}.md`
- Review output: `review-{domain}-{scope}-{date}.md`
- Consolidated: `consolidated.md` or `consolidated-<scope>.md`

## Boundaries

- Always use `tm update --artifacts <path>` to store artifacts — never write directly to
  `task-manager/tasks/`.
- Deep-read tasks produce artifacts only — they do NOT edit knowledge files or source code.
- Consolidation tasks read artifacts and synthesize — they do not re-research.
