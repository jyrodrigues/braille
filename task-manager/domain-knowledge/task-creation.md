---
description: Guidelines for creating well-structured tasks with proper hierarchy and domains
---
# Task Creation Guide

Follow these rules when breaking down plans into task DAGs.

## Discover Available Domains

Run `tm domains` to discover the current domain registry. Always run this command rather
than assuming a fixed domain list — domains change throughout project development and
`tm domains` is the canonical source of truth. Never invent domains — only use those
listed in the output.

## Domain Assignment

Every leaf task must have at least one domain. Domains connect tasks to knowledge files so
that workers automatically receive relevant project knowledge. Pick the domain(s) that
best describe the skill area the task requires. If a task spans multiple
domains, assign multiple domains.

## File References

Tasks must reference the codebase files they will create, modify, or read heavily
via the `--files` flag. This helps agents, hooks, `tm claim` and `tm show --full` outputs identify
which files a task touches.

**Always populate `--files` when the task involves codebase files.** This is a core
field — treat it with the same importance as `--domains`.

### When to include `--files`

- Task creates or modifies files in the current codebase → **include them**.
- Task reads codebase files heavily to inform its work → **include them**.
- Task is codebase research → **include them**.
- Task is pure external research (web search, reading docs, interviews) → **omit `--files`**.
- Task references files in a **different** codebase → **do NOT use `--files`**. Mention external file paths in the task `--body` instead.

## Hierarchy Rules

Use **parent tasks** for grouping and phasing. A parent task organizes its children
into a logical unit — it carries no work of its own. Parents auto-complete via
cascade when all children reach a terminal state (done or drop). Never mark a parent
task done manually.

Use **leaf tasks** for actual work. Each leaf task is a single, focused unit that one
agent can claim, execute, and complete in one session. If a task grows beyond what one
agent session can cover (~150k tokens of context), split it into a parent with leaf children.

Typical structure:

```
Phase 1: Data model changes (parent)
  ├── Add User struct with JSON tags (leaf)
  ├── Add migration for users table (leaf)
  └── Add repository interface (leaf)
Phase 2: API endpoints (parent)
  ├── Add POST /users endpoint (leaf)
  └── Add GET /users/:id endpoint (leaf)
```

## Blocking Rules

Use `--blocked-by <id>` for sequential dependencies within or across phases.

- **Within a phase**: only block tasks that genuinely depend on a prior task's output.
  Independent tasks within a phase should NOT block each other — let workers parallelize.
- **Cross-phase blocking**: block the first task of the next phase on the last task of
  the prerequisite phase. Do not block every task in Phase 2 on every task in Phase 1.
- **Blocker chains**: if A blocks B and B blocks C, do not also add A blocks C. The
  transitive dependency is already captured.

Example: if Phase 2 depends on Phase 1, and Phase 1 has tasks 00001, 00002, 00003
(where 00003 is the last), then Phase 2's first task should use `--blocked-by 00003`.

## Granularity

Each leaf task should be completable by a single agent in one session (~150k tokens of
context). A task may produce multiple commits. A fresh agent reading only the task body
and any injected guide files must be able to complete it without additional context. If a
task requires understanding a sibling task's output to proceed, add a blocking dependency.

Signs a task is too large:

- It requires exploring large portions of unfamiliar code just to understand the problem.
- It has multiple independent deliverables that don't need to be done together.
- An agent would lose track of what it's doing before finishing.

Signs a task is too small:

- It is a single-line change with no meaningful verification.
- It duplicates setup that another task already provides.

## Task Body Quality

The body is the worker's only instruction set. Write it so an agent with zero prior
context can complete the task. Include:

- **File paths**: exact paths to files that must be created or modified.
- **Code examples**: snippets, function signatures, struct definitions — whatever
  clarifies the expected output. Use fenced code blocks.
- **Acceptance criteria**: a checklist of conditions that must be true when the task is
  done. Phrase each criterion as a verifiable statement.
- **Test expectations**: if tests exist or must be written, describe what they verify.
- **Dependencies**: if the task reads output from a prior task, reference the task ID
  and describe what to expect in the file system or codebase.

Bad body: "Add validation to the API."
Good body:

```
Add input validation to POST /users in `api/handlers/users.go`.

- Validate that `email` is non-empty and matches a basic email regex.
- Validate that `name` is between 1 and 100 characters.
- Return 400 with a JSON error body listing all validation failures.
- Add tests in `api/handlers/users_test.go` covering:
  - Valid input returns 201.
  - Missing email returns 400 with "email" in the error list.
  - Name exceeding 100 chars returns 400.
```

## Example with parent, domains, files and blockers

```sh
tm create --title "My Task" \
  --description "Important example task" \
  --parent 00389 \
  --domains task-creation,domain-knowledge,go,internal-core \
  --files internal/domain-knowledge/task-creation.md,task-manager/config.yaml,internal/interfaces.go \
  --blocked-by 390,391 \
  --body "$(cat <<'EOF'
Line one
Line two
Line three
EOF
)"
```


## Summary Checklist

Before submitting a task DAG, verify:

1. Every leaf task has at least one domain from `task-manager/config.yaml`.
2. Parent tasks have no domains — they exist only to group children.
3. Blocking edges are minimal: no redundant transitive blocks.
4. Independent tasks within a phase are not blocked on each other.
5. Each leaf body contains file paths, code examples, and acceptance criteria.
6. Each leaf is completable in one agent session (~150k tokens) by a context-free agent.
7. Every leaf that touches codebase files has `--files` populated. Research-only tasks omit it.
