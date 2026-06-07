---
description: Research brief for creating Layer 1 task bodies for area surveys. The Layer 0 agent reads this to know what to include in each survey task body. The Layer 1 agent follows the task body, not this template directly.
---

# Area Survey — Task Body Brief

This template is consumed by the **Layer 0 Survey Planning agent** when creating Layer 1 tasks. It defines what the task body should instruct the Layer 1 agent to research and document.

The Layer 1 agent produces a research artifact — not a domain knowledge file. The Domain Architecture task (Layer 2) reads all survey artifacts to make domain breakdown decisions. The Layer 1 agent's job is to observe and document faithfully, including conflicts.

## What the Task Body Must Include

When creating a Layer 1 survey task, the task body must contain:

1. The area name and the directory paths to survey
2. Approximate file count
3. Specific entry points, config files, and test infrastructure to investigate
4. The research checklist below (all items — surveys must be comprehensive)
5. Output format: a structured research artifact saved as a task artifact

## Research Checklist

The Layer 0 agent should include ALL of the following in the task body. Surveys must be thorough — every gap left by a survey becomes a blind spot in every downstream domain file.

### Technology Inventory
- Every language, framework, library, and tool in this area
- For each: name, version (from lock files, go.mod, package.json, etc.), which directories, core vs dev dependency, actively used vs vestigial
- Do not guess versions — say "unknown" if not determinable

### Entry Points and Public Surface
- Public functions, types, interfaces, endpoints that other areas call into
- Configuration consumed (env vars, config files, flags)
- Events or messages emitted or consumed
- Data stores owned (databases, file paths, caches)
- For each: internal callers vs external consumers

### Internal Structure
- File organization and layering patterns (handler → service → repository, etc.)
- Primary data model: actual struct/type/class definitions, not summaries
- Data flow: trace at least one concrete path from input to output end to end
- State machines, queues, caches, background workers — describe mechanics

### Build, Test, and Run Commands
- Exact commands from Makefile, justfile, package.json, CI config, scripts
- Note whether they appear to work (obvious issues like missing env vars, hardcoded paths)

### Convention Inventory
- Every consistently appearing pattern, described concretely with 2–3 file:line examples
- Frequency estimate: all files, most files, or a minority
- Patterns to look for:
  - Error handling style
  - Naming conventions (files, types, functions, variables)
  - Comment style and documentation
  - Test organization and helpers
  - Dependency injection approach
  - Logging (library, level, structured vs unstructured)
  - Configuration consumption pattern

### Competing Patterns
- **Every** case where two approaches exist for the same concern
- For each:
  ```
  CONFLICT: <one-line description>
  Pattern A: <describe, file:line example>
  Pattern B: <describe, file:line example>
  Frequency: A appears N times, B appears M times
  Age: check git blame — which appears in newer commits?
  Likely cause: migration in progress / two authors / historical / unknown
  Recommendation: which should win and why — or "needs human decision"
  ```
- Do NOT hide conflicts by picking a winner silently

### Invariants and Implicit Knowledge
- **Read test files** to discover what invariants they protect — each invariant category with multiple test cases is a strong signal
- **Search comments** for `never`, `always`, `critical`, `invariant`, `must not`, `do not`, `important`, `HACK`, `FIXME`, `TODO`
- Document:
  - Load ordering constraints
  - Historical footguns (TODO/FIXME/HACK comments with context)
  - Silent failures (errors swallowed or logged but not propagated)
  - Performance-sensitive paths that look innocuous
  - Security-sensitive paths
  - Concurrency constraints
- If none found, explicitly state "No implicit knowledge identified"

### Open Questions
- Runtime behavior that can't be verified statically
- Configuration whose effect can't be traced
- Ambiguous ownership (files belonging to multiple areas)
- Format: `QUESTION: <question> — <why unanswerable from code>`

### Domain Hints
- Raw observations for the Layer 2 task — do NOT make domain decisions:
  - "This area is entirely self-contained" → candidate for own domain
  - "This area is used by 12 other packages" → cross-cutting, affects boundaries
  - "Two independent sub-areas with no shared code" → may warrant splitting
  - "Shares significant code with [other area]" → overlap to resolve

## Reading Instructions

The task body should instruct the Layer 1 agent:

- Read complete files, not snippets. For large areas:
  1. Start with directory structure (one level deep)
  2. Read all build/config files completely
  3. Read all interface/type definition files completely
  4. Read at least 3 representative implementation files completely
  5. Read all test helper/setup files completely
  6. Skim the rest for deviations — read any file that differs from the pattern
- Trace at least one call chain from entry point to data store and back
- Do not read only the most recently modified files — old code is what agents encounter most
- Do NOT write domain knowledge files or make domain decisions
- Do NOT summarize away conflicts — every hidden conflict becomes a bug downstream
