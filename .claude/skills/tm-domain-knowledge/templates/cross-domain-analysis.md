---
description: Research brief for creating the Layer 4 task body for the Cross-Domain Analysis task. The Layer 2 agent reads this to write a rich task body. The Layer 4 agent follows the task body, not this template directly.
---

# Cross-Domain Analysis — Task Body Brief

This template is consumed by the **Layer 2 Domain Architecture agent** when creating the Layer 4 task. It defines what the task body should instruct the Layer 4 agent to do.

The Layer 4 agent reviews all domain knowledge files together to find problems that individual domain authors could not see. Its findings drive Layer 4a refinement tasks and feed into the backlog user review.

## What the Task Body Must Include

1. A list of all domain knowledge files to read (paths in `task-manager/domain-knowledge/`)
2. The analysis methodology below
3. Output requirements: structured findings report, Layer 4a task creation if needed
4. How to update the backlog review task's blocked-by if Layer 4a tasks are created

## Analysis Methodology

The task body should instruct the Layer 4 agent to look for these six categories:

### 1. Gaps — Code with No Domain Coverage
- List every directory in the codebase
- For each, identify which domain(s) would be relevant
- Verify those domain files actually cover it
- Common gaps: shared utilities, CI/build infrastructure, database migrations, generated code, integration test infrastructure, monorepo workspace config
- Format: `GAP: <description> | Area: <paths> | Missing from: <domain(s)> | Impact: <task types> | Recommendation: ADD to <domain> / CREATE <new domain> | Effort: trivial/minor/major`

### 2. Overlaps — Same Topic Covered Twice
- Topics most likely to overlap: error handling, testing, logging, env vars, configuration, deployment
- For each: what Domain A says vs Domain B, whether they conflict
- Format: `OVERLAP: <topic> | Domain A says: <quote> | Domain B says: <quote> | Conflict: yes/no | Verdict: <which is correct> | Recommendation: REMOVE from <domain> / HARMONIZE / CLARIFY scope`

### 3. Contradictions — Direct Conflicts
- One domain says "always X", another says "never X"
- Look for: naming, error handling, testing patterns, build commands, dependency injection
- Format: `CONTRADICTION: <description> | Domain A: "<quote>" | Domain B: "<quote>" | Correct: <which and why> | Fix: Edit <domain> to say <correction>`

### 4. Missing Implicit Knowledge
- Invariants in code but not in any domain file
- CI/linter rules enforcing conventions not mentioned
- Operational knowledge (runbooks, oncall docs) not captured
- Failure modes not documented
- Format: `MISSING: <description> | Evidence: <where found> | Belongs in: <domain> section <section> | Suggested text: "<draft>"`

### 5. Domain Assignment Coherence
- Confusing or ambiguous domain names
- Domains too broad (too many tasks would carry this)
- Domains too narrow (no realistic task would have only this)
- Missing domains for realistic tasks
- Format: `TAXONOMY: <problem> | Recommendation: RENAME/SPLIT/MERGE/ADD | Justification: <example task>`

### 6. Task-Creation Domain Sync
- Every domain in config.yaml appears in task-creation file's domain list
- Every domain in task-creation file exists in config.yaml
- Descriptions in task-creation match what domain files contain

## Analysis Process

The task body should specify this process:

1. Read ALL domain knowledge files before starting (many issues invisible one-at-a-time)
2. Build a coverage matrix: rows = areas/topics, columns = domain categories, cells = which domain file covers it
3. Walk the repository structure — flag directories mapping to no domain
4. Also read: CI config, root scripts/Makefiles, migration dirs, generated code dirs, infrastructure-as-code
5. Compile findings ranked by impact (how many agent-tasks affected)
6. For each finding, state a concrete recommendation: ADD, REMOVE, EDIT, CREATE, RENAME, SPLIT, or MERGE

## Output Format

The task body should specify the findings report structure:

```
Executive Summary (counts per category, top 3 findings)
Coverage Matrix
Gaps
Overlaps
Contradictions
Missing Implicit Knowledge
Taxonomy Issues
Task-Creation Sync
Recommended Refinements (ordered by impact, with effort estimate)
Questions for Backlog User Review
```

## Creating Layer 4a Tasks

The task body should instruct:

- Bundle all `trivial` fixes into a single task
- Give each `major` restructuring its own task
- Each task body: finding, recommendation, specific edits needed
- If Layer 4a tasks are created, update the backlog review task's blocked-by to include them
- If no major changes needed, skip Layer 4a — the backlog review task stays blocked by this task (Layer 4)

## What This Analysis Is NOT

Include in the task body:
- Not a style review — looking for knowledge gaps and contradictions, not prose quality
- Not a re-audit of the codebase — trust domain files, find consistency issues across the knowledge layer
- Not a speculative design review — only propose new domains when there is a concrete coverage gap
