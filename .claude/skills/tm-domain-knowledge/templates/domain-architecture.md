---
description: Research brief for creating the Layer 2 task body for the Domain Architecture task. The Layer 0 agent reads this to write a rich task body. The Layer 2 agent follows the task body, not this template directly.
---

# Domain Architecture — Task Body Brief

This template is consumed by the **Layer 0 Survey Planning agent** when creating the Layer 2 task. It defines what the task body should instruct the Layer 2 agent to do.

The Layer 2 agent is the single agent that decides how the codebase is divided into domains. Every subsequent task depends on its decisions. The task body must give it clear methodology and decision criteria.

## What the Task Body Must Include

1. A list of all Layer 1 survey task IDs (the agent must read all artifacts before starting)
2. The methodology below for making domain decisions
3. The output requirements: Domain Map artifact, config.yaml update, Layer 3 task creation
4. References to the domain-writing templates the agent will use when creating Layer 3 task bodies

## Methodology

The task body should instruct the Layer 2 agent to follow these steps:

### Step 1: Read All Survey Artifacts
- Read every artifact from every Layer 1 task before starting analysis
- Cross-survey patterns are invisible until the full picture is assembled

### Step 2: Build the Technology Matrix
- Table of every technology across all surveys: name, type, area(s), version, usage level
- Usage levels: primary (central), secondary (partial), incidental (one-off)

### Step 3: Identify Natural Boundaries
- A domain boundary is justified when at least ONE criterion is met:
  - **Technical boundary**: different technologies, runtimes, build pipelines
  - **Knowledge boundary**: distinct expertise required to work safely
  - **Deployment boundary**: deploys independently
  - **Team boundary**: evidence of different authorship conventions
  - **Consequence boundary**: different severity/recovery for mistakes

### Step 4: Apply Domain Categories
- **Language**: one per language with meaningful complexity. Needed when project has idioms that differ from standard, version-specific constraints, or project-specific tooling.
- **Platform**: one per deployment surface. Covers operations (build, run, test, deploy), not language conventions or system design.
- **Architecture**: one per major cross-cutting concern. Warranted when it spans layers, has non-obvious constraints, or has special failure modes.
- **Service**: one per bounded service with its own data model and contracts.
- **Design**: one per visual platform with an established design system.

### Step 5: Splitting vs Merging
- **Split when**: different expertise needed, different risk profiles, merged file would exceed ~2000 words of substance
- **Merge when**: concerns always appear together, splitting creates <200-word domains, one is a minor variation
- **"Single agent test"**: if injecting both files would confuse an agent (contradictions, redundancy), split. If one merged file would under-inform, split.

### Step 6: Resolve Competing Patterns
- For each cross-survey conflict: which domain owns it, which pattern wins
- Dominant pattern (>70% frequency, newer commits) → convention
- Close frequency → check git-blame age, pick simpler pattern
- Unresolvable from code → mark `<!-- REVIEW -->`

### Step 7: Produce the Domain Map Artifact
- Domain definitions: name, category, scope, covers, does NOT cover, task types that need it, conflicts to resolve, foundational decisions
- Overlap map: pairs of domains that share code, with resolution
- Judgment calls: decisions that needed reasoning, alternatives considered, tradeoffs
- Open questions: 3-5 items for the backlog user review task

### Step 8: Update Config and Create Tasks
- Update `task-manager/config.yaml` with domain entries
- Create empty knowledge files in `task-manager/domain-knowledge/`
- Update task-creation domain knowledge file with the new domain list
- For each domain: read the appropriate template from `.claude/skills/tm-domain-knowledge/templates/{language,platform,architecture,service,design}.md` and create a Layer 3 task with a rich body incorporating:
  - Domain scope and exclusions
  - Survey artifact task IDs to read
  - Conflicts to address
  - Foundational decisions to document
  - Research checklist items from the template (relevant to this domain)
  - Output requirements (mandatory sections, evidence-anchoring, quality checklist)
- Create the Layer 4 task (body written from `.claude/skills/tm-domain-knowledge/templates/cross-domain-analysis.md`)
- Create backlog tasks:
  - Summary + Review (body written from `.claude/skills/tm-domain-knowledge/templates/user-review.md`), blocked by Layer 4
  - CLAUDE.md Suggestions, blocked by Summary + Review

## Quality Criteria for Domain Architecture

The task body should include these criteria for the Layer 2 agent to self-evaluate:

- Every task can look at its domain tags and know which knowledge files to read
- No two domain files contradict each other on the same topic
- No domain file is so broad it becomes a general tutorial
- No domain file is so narrow it has fewer than 5 substantive facts
- The full set of domains covers the entire codebase — no area is orphaned

## Common Mistakes to Call Out

The task body should warn against:

- **Over-splitting**: a 3000-line TypeScript project doesn't need 3 TypeScript domains
- **Under-splitting**: Go backend + React frontend + iOS app is not one `app` domain
- **Naming by technology**: `react` is not a domain name; `frontend-web` is
- **Creating domains for future state**: document what exists, not what's planned
- **Ignoring test code**: test infrastructure may warrant its own domain section
- **Missing architecture domains**: shallow scans find `go` and `backend`; deep surveys find `auth`, `queue-system`, `data-pipeline`. Look at survey "Implicit Knowledge" and "Invariants" sections.
