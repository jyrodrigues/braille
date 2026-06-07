---
name: tm-domain-knowledge
description: Use when setting up domain-based knowledge files for a project, or when creating/updating individual domain knowledge files. Produces the domains config and knowledge documents that get injected into task output via `tm claim` and `tm show --full`.
allowed-tools: Bash(tm *), Read, Grep, Glob, Write, Edit
---

# tm-domain-knowledge

Creates and maintains **domain knowledge files** — specialist documents that get automatically appended to `tm claim` and `tm show --full` output when a task carries a matching domain. These files capture implicit codebase knowledge that agents cannot derive from reading a few files: conventions, architectural decisions, competing patterns, invariants, and operational pitfalls.

The goal: after running this skill, every implicit convention, design decision, and danger zone in the codebase is explicitly documented in domain knowledge files. It is better to end up with comprehensive files that users trim than to leave knowledge gaps that cause agent errors.

## Prerequisites

Before starting, verify the project is initialized:

```
tm domains
```

If this returns an error about "no tasks directory found", tell the user to run `tm init` first and **stop immediately** — do not attempt to create files or directories manually.

Domains are a closed set defined in `task-manager/config.yaml`. Every domain maps to a knowledge file. When an agent runs `tm claim next` on a task with domains, the CLI appends each matching domain's knowledge file to the output.

## When to Use

- **Right after `tm init`** — to bootstrap the initial set of domains and knowledge files.
- **New knowledge area appears** — a new language, framework, or concern enters the project.
- **A knowledge file needs a refresh** — conventions changed, tooling updated, patterns evolved.

## Domain Knowledge Files

### Location

```
task-manager/domain-knowledge/
  go.md
  backend.md
  auth.md
  ...
```

Each file is strictly a standalone document — no cross-references between knowledge files. An agent reading `go.md` should not need to also read `backend.md`.

### Config Structure

```yaml
domains:
  go: domain-knowledge/go.md
  backend: domain-knowledge/backend.md
  auth: domain-knowledge/auth.md
  ...
  task-creation: domain-knowledge/task-creation.md
```

Paths are relative to `task-manager/`. A domain without a knowledge file is invalid — every domain must point to an existing file.

### task-creation

One domain is special: **task-creation**. Any task whose body instructs an agent to create subtasks must carry the `task-creation` domain, this is critical!

Read the file in its entirety as you'll be creating tasks down below. Read it in full: `task-manager/domain-knowledge/task-creation.md`.

## How to Write a Domain Knowledge File

### Length

Write what's needed. A simple language domain might be 500 words. A complex architecture domain might be 2500. The goal is completeness, not brevity. Users can trim; agents can't invent knowledge they weren't given.

If a domain file exceeds ~2000 words, consider whether it should be split into two domains. But don't split just for length — split when there are genuinely distinct concerns.

### Templates

Templates live in `.claude/skills/tm-domain-knowledge/templates/`. Each template defines the sections, depth, and quality bar for tasks' contents for each task type. They are used on task creation:

**DAG workflow templates** — guide agents through each layer of the bootstrap process:

| Template | Layer | Purpose |
|----------|-------|---------|
| `templates/survey-area.md` | Layer 1 | Deep-read a code area, produce a structured research artifact |
| `templates/domain-architecture.md` | Layer 2 | Read all surveys, design the domain breakdown, create Layer 3 tasks |
| `templates/cross-domain-analysis.md` | Layer 4 | Find gaps, overlaps, contradictions across all domain files |
| `templates/user-review.md` | Backlog | Present findings to user, resolve conflicts with recommendations |

**Domain-writing templates** — one per domain category, used by Layer 3 tasks:

| Category | Template | When to use |
|----------|----------|-------------|
| Language | `templates/language.md` | Go, Python, Swift, Elm, Rust, TypeScript... |
| Platform | `templates/platform.md` | backend, frontend-web, frontend-ios, cli... |
| Architecture | `templates/architecture.md` | auth, queue-system, data-pipeline, notifications... |
| Service | `templates/service.md` | email-service, media-pipeline, payment-service... |
| Design | `templates/design.md` | design-web, design-ios, design-android... |

All templates are task-body briefs: they are read by the task-**creating** agent (Layer 0 or Layer 2) to write rich task bodies. The task-**executing** agent follows its task body, not the template directly. This means the creating agent selects relevant items from the template's research checklist, adds domain-specific context from the survey artifacts, and produces a self-contained task body.

### Mandatory Sections

Every domain knowledge file must have:

1. **Scope** — what this domain covers, explicit exclusions.
2. **Conventions** — with inline rationale and file path evidence.
3. **Competing Patterns** — even if "No competing patterns identified."
4. **Known Pitfalls** — even if "No known pitfalls identified."

### Evidence-Anchoring Rule

Every convention must cite at least one concrete file path as evidence. Every boundary must name the specific anti-pattern. Every tooling entry must contain a complete runnable command. If you cannot find evidence for a convention, it is not confirmed — mark it `<!-- REVIEW -->`.

### Inline Rationale

Each convention can have an optional `*Why: ...*` explaining the reasoning:

```markdown
- All errors are plain `error` values — no custom error types.
  *Why: custom types create coupling between packages; plain errors
  with fmt.Errorf wrapping keep packages independent.*
```

If a decision explains one convention → inline it with that convention. If a decision explains the shape of multiple conventions → put it in Foundational Decisions.

### Foundational Decisions (Optional Section)

For decisions that explain the SHAPE of the entire domain — decisions that don't attach to any single convention because they affect many conventions simultaneously. An entry should only exist if its content is not captured elsewhere in the file and cannot reasonably be captured by text added to any other section.

```markdown
## Foundational Decisions

This project uses git-backed file storage instead of a database.
This single decision explains why: all mutations go through file writes,
there is no concurrent access control, the TaskStore interface has no
transaction methods, and every CLI command that changes state auto-commits.
```

Most domain files will have zero or one entry here. Some complex architecture domains may have more. There is no cap, but each entry must pass the "cannot be captured elsewhere" test.

### Quality Checklist

Before considering a domain knowledge file complete, verify:

- [ ] Every convention cites at least one named file that demonstrates it
- [ ] Every boundary names the specific anti-pattern, not just the prohibition
- [ ] Every tooling entry contains a complete runnable command
- [ ] The Scope section names at least one thing explicitly out of scope
- [ ] Competing Patterns section exists (even if "none identified")
- [ ] Known Pitfalls section exists (even if "none identified")
- [ ] The file would let a context-free agent complete a task without reading source files for orientation

## Domain Categories

Five categories guide discovery — a thinking tool, not a rigid taxonomy. Not every project needs all five. A CLI-only tool might have `go` + `cli` + `task-creation` and nothing else.

1. **Language domains** — how to write code in this project's idiom. Examples: `go`, `elm`, `swift`, `python`, `rust`. One per language used with meaningful complexity.
2. **Platform domains** — how to operate a platform: build, run, test, deploy. Examples: `backend`, `frontend-web`, `frontend-ios`, `cli`, `data-pipeline`.
3. **Architecture domains** — how system parts connect: data flows, contracts, invariants. Examples: `auth`, `queue-system`, `local-first-persistence`, `notification-pipeline`.
4. **Service domains** — bounded services with their own data model and contracts. Examples: `email-service`, `media-pipeline`, `payment-service`.
5. **Design domains** — visual and interaction conventions. Examples: `design-web`, `design-ios`.

Additionally, the **meta domain** `task-creation` is always present (pre-installed by `tm init`).

## Bootstrap DAG

When `/tm-domain-knowledge` is invoked, you ARE the Layer 0 agent. You do the survey planning work inline and create the task DAG. The domain set is a hypothesis refined by evidence — the process does not commit to domains early.

### What you do (Layer 0):

1. Create a **root parent task** (e.g., "Domain Knowledge Bootstrap") — all other tasks are children of this task.
2. Scan the codebase, identify survey areas, read templates, create Layer 1 + Layer 2 tasks.
3. Exit — worker agents handle the rest via `tm claim next`.

After workers complete the DAG, the result is:
- All survey, architecture, writing, and analysis tasks: **done**
- Domain knowledge files: written and hooked up in `task-manager/config.yaml`
- Two tasks left in **backlog**: Summary + Review, and CLAUDE.md Suggestions

```
You (Layer 0): Survey Planning
         Quick structural scan → identifies survey AREAS (not domains).
         Creates Layer 1 tasks + Layer 2 task. Exits.
              │
   ┌──────────┼──────────┐
   ▼          ▼          ▼
Layer 1: Area Surveys (parallel, one per area)
         Deep reads following task body instructions.
         Produce research artifacts. DO NOT decide domains.
              │
              ▼
Layer 2: Domain Architecture (single task, THE critical task)
         Reads all survey artifacts → designs domain breakdown →
         updates config.yaml → creates Layer 3, 4, and backlog tasks.
              │
   ┌──────────┼──────────┐
   ▼          ▼          ▼
Layer 3: Write Domain Files (parallel, one per domain)
         Each follows its task body (written from the appropriate template).
         Full files, evidence-anchored, competing patterns mandatory.
              │
              ▼
Layer 4: Cross-Domain Analysis (single task)
         Reads ALL domain files. Finds gaps, overlaps, contradictions.
         Creates Layer 4a refinement tasks if needed.
              │
   ┌──────────┼──────────┐
   ▼          ▼          ▼
Layer 4a: Domain Refinements (optional, parallel)
         Add/split/merge/correct domains per Layer 4 findings.
              │
              ▼
Backlog: Summary + Review
         Not blocking automated work. User claims when ready.
              │
              ▼
Backlog: CLAUDE.md Suggestions
         Synthesize platform knowledge into build/run/test for CLAUDE.md.
```

### Domain Assignments for DAG Tasks

Every task in the DAG must carry the appropriate domains so agents get the right knowledge injected:

| Task | Domains |
|------|---------|
| Layer 1: Area Surveys | `research` |
| Layer 2: Domain Architecture | `task-creation`, `research` |
| Layer 3: Write Domain Files | `domain-knowledge` |
| Layer 4: Cross-Domain Analysis | `task-creation`, `domain-knowledge` |
| Layer 4a: Domain Refinements | `domain-knowledge` |
| Backlog: Summary + Review | `domain-knowledge` |
| Backlog: CLAUDE.md Suggestions | `domain-knowledge` |

### Layer 0: Survey Planning (you do this inline)

No separate task — you do this work directly. The agent:

1. Scans the codebase structure — languages, frameworks, build files, directory layout, CI configuration.
2. Reads test files and searches for invariant markers (`never`, `always`, `critical`, `must not`, `invariant`) in comments — these mark boundaries that domain knowledge files must capture.
3. Identifies survey **areas** — not domains. An area is a region of the codebase that requires focused deep reading: a directory tree, a service, a build pipeline, a test infrastructure. Areas are chosen by structural boundaries (separate directories, separate runtimes, separate build systems), not by the domain categories.
4. Reads `.claude/skills/tm-domain-knowledge/templates/survey-area.md` and uses it to create one Layer 1 task per area. Each task body must include:
   - The area's directory paths and approximate file count
   - Specific files or patterns to investigate (entry points, config files, test infrastructure)
   - The research checklist from the survey-area template (relevant items for this area)
   - Output requirements: what the survey artifact must contain
5. Reads `.claude/skills/tm-domain-knowledge/templates/domain-architecture.md` and uses it to create the Layer 2 task (blocked by all Layer 1 tasks) with a rich body covering: methodology, decision criteria, template references for downstream task creation, and output requirements.

You do NOT decide domains, write config.yaml domain entries, or create empty knowledge files. That is Layer 2's job.

### Layer 1: Area Surveys

One task per area, all running in parallel. Each agent follows its task body (written by Layer 0 using the survey-area template) to produce a structured research artifact. Key requirements:

- Read complete files, not snippets. Trace at least one call chain end to end.
- Inventory every technology with version and usage level.
- Document every convention with frequency counts and file path evidence.
- **Surface all competing patterns** — do not hide conflicts by picking a winner silently.
- **Capture implicit knowledge** — invariants, footguns, silent failures, security-sensitive paths.
- **Read test files** — test organization reveals conventions that production code hides.
- Provide **domain hints** (raw observations for Layer 2) without making domain decisions.

Survey artifacts are saved as task artifacts. They are consumed by the Layer 2 task.

### Layer 2: Domain Architecture

The single most critical task in the DAG. This agent reads ALL survey artifacts and designs the domain breakdown. It follows its task body (written by Layer 0 using the domain-architecture template).

The agent:

1. Builds a technology matrix across all surveys.
2. Identifies natural domain boundaries using five criteria: technical boundary, knowledge boundary, deployment boundary, team boundary, consequence boundary.
3. Applies the **"single agent test"**: if an agent working on a task tagged with both domain A and domain B would receive contradictory instructions, split them. If injecting one merged file would leave the agent under-informed, split.
4. Resolves every cross-survey conflict — which domain owns each conflict, which pattern wins.
5. Produces a **Domain Map** artifact: domain names, categories, scopes, explicit exclusions, overlap resolution, judgment calls with reasoning.
6. Updates `task-manager/config.yaml` with the domain entries.
7. Creates empty knowledge files in `task-manager/domain-knowledge/`.
7b. Updates the task-creation domain knowledge file with the new domain list.
8. For each domain, reads the appropriate template (`.claude/skills/tm-domain-knowledge/templates/{language,platform,architecture,service,design}.md`) and creates one Layer 3 task. Each task body must include:
   - The domain's scope and exclusions from the Domain Map
   - References to relevant survey artifacts (task IDs)
   - Specific conflicts from surveys that the domain file must address
   - Foundational decisions to document (if identified in the Domain Map)
   - The research checklist from the template (relevant items for this domain)
   - Output requirements: mandatory sections, evidence-anchoring rule, quality checklist
9. Creates the Layer 4 task, blocked by all Layer 3 tasks.
10. Creates the backlog tasks (Summary + Review blocked by Layer 4, CLAUDE.md Suggestions blocked by Summary + Review).

### Layer 3: Write Domain Files

One task per domain, all running in parallel. Each agent follows its task body (written by Layer 2 using the appropriate domain-writing template) and writes the full domain knowledge file. The agent organizes the file by what matters most for the specific domain — the output structure is not prescribed by a template.

Key requirements (included in the task body by Layer 2):

- **No word limit** — write what's needed.
- **Evidence-anchored** — every convention cites a file path, every boundary names the anti-pattern.
- **Competing Patterns section is mandatory** — even if empty. For each conflict: describe both patterns, give frequency, give file examples, state a verdict with reasoning.
- **Foundational Decisions section** — for decisions that explain the shape of multiple conventions. Each entry must pass the "cannot be captured elsewhere" test.
- **Inline rationale** — conventions include `*Why: ...*` when the reason is non-obvious.
- **Known Pitfalls section is mandatory** — operational gotchas, historical footguns, surprising behavior.
- Flag uncertain patterns with `<!-- REVIEW: brief description -->` HTML comments.

### Layer 4: Cross-Domain Analysis

A single task that reads ALL domain files together and finds problems that individual domain authors could not see. The agent follows its task body (written by Layer 2 using the cross-domain-analysis template).

The agent looks for:

1. **Gaps** — code areas not covered by any domain file.
2. **Overlaps** — same topic in two domain files, possibly contradictory.
3. **Contradictions** — direct conflicts between domain files.
4. **Missing implicit knowledge** — invariants, CI enforcement, operational procedures not captured.
5. **Taxonomy issues** — domains too broad, too narrow, confusingly named, or missing.
6. **task-creation sync** — verify the task-creation domain file has the correct domain list.

For each finding, the agent states a concrete recommendation: ADD, REMOVE, EDIT, CREATE, RENAME, SPLIT, or MERGE.

If major changes are needed, the agent creates Layer 4a refinement tasks. Trivial fixes (one-line edits) are bundled into a single task. Major restructuring gets its own task.

### Layer 4a: Domain Refinements

Optional tasks created by Layer 4 to address findings. Each task has a specific mandate: add content to a domain file, create a new domain, split an oversized domain, merge overlapping domains, or correct a contradiction.

### Backlog: Summary + Review

Created by Layer 2, blocked by Layer 4 (or Layer 4a if refinement tasks exist). This task is placed in the backlog — it does not block any automated work. The user claims it when they have time to review.

The agent follows its task body (written by Layer 2 using the user-review template):

- Presents each domain file with a summary and flagged items.
- Comes with **recommendations and reasoning** for every competing pattern and open question — not just options.
- Paces the conversation: one domain at a time, waits for user input.
- Applies edits based on user feedback.

### Backlog: CLAUDE.md Suggestions

Created by Layer 2, blocked by the Summary + Review task. Reads all platform domain knowledge files and synthesizes minimal build/run/test instructions to suggest for CLAUDE.md. Platform domains contain deep knowledge; CLAUDE.md gets only the essential commands.

## Managing Domains After Bootstrap

### Updating a Domain Knowledge File

When conventions or tooling change:

1. Edit the knowledge file directly.
2. Commit the knowledge file update alongside the code change.

### Adding a New Domain

1. Add the entry to `task-manager/config.yaml` under `domains:`.
2. Create the knowledge file in `task-manager/domain-knowledge/` using the appropriate template as a research guide.
3. Update the task-creation knowledge file to include the new domain in its domain list.

### Evolving the Domain Set

Domains are hypotheses refined by evidence. The bootstrap process discovers them iteratively:

- Layer 2 creates the initial set based on survey evidence.
- Layer 4 can propose additions, splits, and merges based on cross-domain analysis.
- The backlog review task lets the user override any domain decision.

After bootstrap, domains can be added, split, merged, or removed at any time. There is no requirement to get the domain set perfect in one pass. When an agent working a task notices that a domain file is missing critical knowledge or covers too much, updating the domain set is a normal maintenance operation.

## Rules

- **Never run `tm` mutations in parallel.** Each `tm create`/`update` auto-commits to git — never send multiple mutation calls in the same parallel tool-call batch. Create tasks one at a time.
- **Closed set.** Domains not listed in `config.yaml` are invalid. Agents cannot invent domains at task-assignment time — they must update `config.yaml` first.
- **Every domain has a knowledge file.** A domain without a knowledge file is a broken link.
- **task-creation is mandatory.** It bootstraps every planning task.
- **Keep knowledge files current.** When conventions change, update the knowledge file in the same commit.
- **No cross-references.** Each knowledge file is self-contained. Don't write "see the Go knowledge file" in the backend knowledge file.
- **Evidence over opinion.** Every convention in a domain file must be grounded in observable code. Aspirational conventions that the codebase does not yet follow belong in task descriptions, not domain knowledge files.
