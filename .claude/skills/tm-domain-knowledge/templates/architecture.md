---
description: Research brief for creating Layer 3 task bodies for architecture domains (auth, queue-system, data-pipeline, notifications, search, payments, local-first-sync, etc.). The Layer 2 agent reads this to know what to include in the task body.
---

# Architecture Domain — Task Body Brief

This template is consumed by the **Layer 2 Domain Architecture agent** when creating Layer 3 tasks for architecture domains. It defines what the task body should instruct the Layer 3 agent to research and document.

The Layer 3 agent writes the domain knowledge file. Its output structure is not prescribed — the agent organizes by what matters most for the specific concern. The mandatory sections come from the SKILL.md.

## What the Task Body Must Include

1. The concern name and a one-sentence description
2. Which survey artifacts to read (task IDs)
3. The domain's scope: what's in, what's out, what data this system owns
4. Conflicts from surveys that this domain file must address
5. The research checklist below (relevant items only)

## Research Checklist

### System Boundary
- Explicit list of components, packages, services, endpoints that belong to this domain
- Explicit list of adjacent things that are NOT this domain's concern
- Data stores, tables, queues, file paths this system owns
- Data ownership determines who can write to what — make ownership explicit

### Core Design Decisions
- The central design decision that explains everything else
  - "This project uses [approach] for [concern] because [reason]"
  - The primary alternative considered and why it was rejected
- If the decision predates the current codebase or is a deliberate departure from common practice, document the full context
- Agents that don't understand foundational decisions will fight against them

### Component Map
- Every component in this system:
  - Responsibility (one sentence)
  - Interface (actual type signatures, not summaries)
  - Dependencies (what it depends on)
  - Dependents (what depends on it — broad dependents = broad impact)
  - State it owns (in-memory or persistent)

### Data Flow
- End-to-end trace through the system — numbered sequence for the happy path
  - Name specific functions in specific files, not abstract descriptions
- Then trace failure paths:
  - What happens when each step fails?
  - What happens on timeout?
  - What happens on crash between steps?
- Atomicity: what operations are atomic, what aren't, what inconsistent states are possible

### Contracts and Invariants
- Facts that must be true at all times or at all stable points
  - "Every user has exactly one active session token"
  - "Queue messages are FIFO within a partition key"
  - "The audit log is append-only"
- For each invariant: what enforces it (DB constraint, code check, architectural guarantee, convention only)
- **Convention-only invariants are the most dangerous** — flag them explicitly

### Failure Modes
- For each failure mode: what fails, observable symptom, self-recovery vs operator intervention vs data loss, detection method, recovery procedure
- Failure modes to investigate:
  - External service unavailability
  - Database/queue connectivity loss
  - Partial writes (crash between non-atomic steps)
  - Schema migration failures
  - Configuration errors
  - Capacity exhaustion (memory, disk, queue depth, connection pool)
  - Clock skew (time-based logic)
  - Replay and idempotency failures

### Security
- What is authenticated and how
- What is authorized and by what mechanism
- Where secrets are stored and accessed
- What input is untrusted and must be validated/escaped
- What data is PII/sensitive and must not be logged
- What operations must be audited
- Specific anti-patterns ("Do NOT log JWT payloads")

### Operational Constraints
- Rules that prevent production incidents:
  - "Schema migrations must be backward-compatible"
  - "All queue consumers must be idempotent"
  - "Never bypass rate limits by writing directly to the database"
  - "This component holds a connection pool — never create connections per request"

### Configuration
- Every configuration value: name, type, valid values, default, effect, hot-reloadable or requires restart
- Surprising interactions between configuration values

### Extension Points
- How to add new functionality systematically:
  - New event handler / message consumer
  - New auth method / authorization rule
  - New data source / output sink
- The interfaces to implement, registrations to make, configuration to add
- Prevents one-off solutions when a systematic extension point exists

### Competing Patterns
- Architecture domains in legacy codebases almost always have "old way" vs "new way"
- For each: old approach, new approach, which files use which, migration status
- Whether new code should use the new approach and whether existing code should be migrated when touched

### Implicit Knowledge
- Race conditions between components
- Ordering dependencies between startup sequences
- Partial state from non-atomic multi-step operations
- Over-caching with stale data
- Implicit coupling between seemingly independent components

## What the Layer 3 Agent Must Deliver

The task body should remind the Layer 3 agent:

- Read the survey artifacts referenced in this task
- Trace at least one complete data flow end to end through specific files and functions
- The domain knowledge file must include: **Scope**, **Conventions** (with evidence and rationale), **Competing Patterns** (mandatory), **Known Pitfalls** (mandatory)
- **Foundational Decisions** is especially important for architecture domains — the core design decision that shapes everything else often can't be attached to any single convention
- Every component and invariant must reference specific code (file paths, interface definitions)
- The most valuable content is failure modes and operational constraints — agents rarely need help with happy paths
- No word limit. Architecture domains are typically the longest because they capture the most non-obvious knowledge.
- Flag uncertain items with `<!-- REVIEW: description -->`

## Common Blind Spots for Architecture Domains

- **Undocumented invariants**: the code assumes ordering, uniqueness, or atomicity that isn't enforced by types or constraints — agents will violate these silently
- **Partial failure states**: what happens when step 3 of 5 fails? If the answer is "manual cleanup," that needs to be documented
- **Implicit coupling**: component A depends on component B's internal behavior, not just its interface — changing B breaks A in ways the type system won't catch
- **Convention-only guarantees**: "we never do X" but nothing prevents it — the domain file is the only thing that will stop an agent from doing X
- **Extension points that exist but aren't obvious**: agents write one-off solutions because they don't know about the plugin system / handler registry / middleware chain
