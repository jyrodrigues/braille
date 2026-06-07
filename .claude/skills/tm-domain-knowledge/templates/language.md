---
description: Research brief for creating Layer 3 task bodies for language domains (go, python, swift, typescript, rust, elm, kotlin, etc.). The Layer 2 agent reads this to know what to include in the task body. The Layer 3 agent follows the task body, not this template directly.
---

# Language Domain — Task Body Brief

This template is consumed by the **Layer 2 Domain Architecture agent** when creating Layer 3 tasks for language domains. It defines what the task body should instruct the Layer 3 agent to research and document.

The Layer 3 agent writes the domain knowledge file. Its output structure is not prescribed here — the agent organizes the file by what matters most for the specific language and codebase. The mandatory sections (Scope, Conventions, Competing Patterns, Known Pitfalls) come from the SKILL.md, not from this template.

## What the Task Body Must Include

When creating a Layer 3 task for a language domain, the task body must contain:

1. The language name and version
2. Which survey artifacts to read (task IDs)
3. The domain's scope and explicit exclusions (from the Domain Map)
4. Conflicts from surveys that this domain file must address
5. The research checklist below (relevant items only — omit items that don't apply)

## Research Checklist

The Layer 2 agent should include relevant items from this checklist in the task body. Not all items apply to every language.

### Module and Package Organization
- Module/package manifest (go.mod, pyproject.toml, Package.swift, Cargo.toml, package.json) — name, version, key settings
- All binaries or executables produced and their entry points
- Import hierarchy: which packages may import which, any circular dependency guards or layering rules
- Package naming convention and file naming convention
- Internal vs public package boundaries

### Build System
- Exact build commands and which tool runs them (just, make, cargo, swift build, npm)
- Whether bare compiler invocations are forbidden in the repo root and why
- Build variants (debug, release, mock, production) and what controls them
- Build-time code generation steps and their ordering
- Build tags, feature flags, or conditional compilation and what each gates

### Testing
- Exact test commands: full suite, single test, coverage
- Where tests live relative to source
- Test naming convention
- Test fixtures, golden files, snapshot tests — locations and update procedures
- Test helpers — names, locations, what they do
- Build tags or env vars that control test behavior
- Mocking strategy and any mock generation tools

### Naming Conventions
- File naming (with evidence: cite files that demonstrate the pattern)
- Type/class naming, interface naming if different
- Function/method naming: exported vs unexported, constructor/predicate/conversion patterns
- Constant and enum naming, prefix patterns
- Test helper naming

### Error Handling
- How errors are wrapped (exact format string convention, custom types, Result type, exceptions)
- Sentinel errors — name them
- Custom error types — when used vs plain errors
- Error message formatting for human display
- Where fatal errors get handled (entry point? command handlers?)
- Panic/recover or equivalent — usage rules

### Dependency Injection and Modularity
- How dependencies are wired (interface injection, constructors, globals, DI container, ambient context)
- Provider/interface pattern if one exists
- Which packages define interfaces vs provide implementations

### Concurrency
- Primitives used (goroutines/channels, async/await, actors, threads)
- Pattern for protecting shared state
- Types or packages that are not thread-safe
- Background task lifecycle (start, cancel, cleanup)

### Linting and Static Analysis
- Exact lint command
- Active linters or rule sets
- Intentionally disabled rules and why
- Additional static analysis tools

### Key Dependencies
- Significant runtime dependencies that affect how agents write code
- Project-specific usage patterns that differ from library documentation

### Competing Patterns
- Every case where two approaches exist for the same concern
- For each: frequency, file examples, git-blame age, which appears in newer commits
- Whether the older pattern is a migration target or intentionally preserved

### Implicit Knowledge
- Invariants the code assumes but doesn't enforce with types
- Things revealed by reading tests that aren't obvious from production code
- Comments containing "never", "always", "critical", "must not"
- Historical footguns (TODO/FIXME/HACK comments)
- Performance-sensitive paths
- Security-sensitive patterns

## What the Layer 3 Agent Must Deliver

The task body should remind the Layer 3 agent:

- Read the survey artifacts referenced in this task for initial findings
- Do additional deep reading where the surveys are thin
- The domain knowledge file must include: **Scope**, **Conventions** (with file path evidence and inline `*Why:*` rationale), **Competing Patterns** (mandatory even if empty), **Known Pitfalls** (mandatory even if empty)
- Optionally include a **Foundational Decisions** section for decisions that shape the entire language usage pattern and can't be captured under any single convention
- Every convention must cite at least one file path. No evidence = mark `<!-- REVIEW -->`
- No word limit — write what's needed. Organize by importance to agents, not by this checklist's ordering
- Flag uncertain patterns with `<!-- REVIEW: description -->`

## Common Blind Spots for Language Domains

These are the things agents most often miss when writing language domain files:

- **Test patterns differ from production patterns**: different error handling, different naming, different helpers. If unmentioned, agents will use production patterns in tests.
- **Build tags that gate behavior**: agents that don't know about `//go:build mock` will be confused by files that seem to conflict.
- **Project idioms that contradict community idioms**: the project may intentionally deviate from standard language conventions. Without documentation, agents will "fix" these back to standard.
- **Dependency injection wiring**: how dependencies flow is often the hardest thing for an agent to learn from scattered source files. The domain file should make this explicit.
- **Error format strings**: agents default to generic error messages. If the project has a specific error wrapping convention, it must be stated explicitly.
