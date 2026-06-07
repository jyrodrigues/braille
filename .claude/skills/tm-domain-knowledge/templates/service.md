---
description: Research brief for creating Layer 3 task bodies for service domains (email-service, media-pipeline, notification-service, search-service, etc.). The Layer 2 agent reads this to know what to include in the task body.
---

# Service Domain — Task Body Brief

This template is consumed by the **Layer 2 Domain Architecture agent** when creating Layer 3 tasks for service domains. It defines what the task body should instruct the Layer 3 agent to research and document.

A service domain covers one bounded service or subsystem with its own data model, external contracts, and operational characteristics. It differs from an architecture domain: it covers one specific deployable unit, not a cross-cutting concern.

The Layer 3 agent writes the domain knowledge file. Its output structure is not prescribed — the agent organizes by what matters most for the specific service. The mandatory sections come from the SKILL.md.

## What the Task Body Must Include

1. The service name and a one-sentence description of its responsibility
2. Which survey artifacts to read (task IDs)
3. The domain's scope: what the service owns, what it doesn't
4. Conflicts from surveys that this domain file must address
5. The research checklist below (relevant items only)

## Research Checklist

### Service Identity
- Core responsibility (one paragraph)
- Runtime: same process / separate process / separate container / external SaaS
- Stateful or stateless? Persistence mechanism if stateful.
- Code location in the repo

### External Contract — API Surface
- For HTTP services: every endpoint (method, path, request type, response type, description)
- For library/package services: public functions and type signatures
- For queue-based services: message schemas with concrete examples (JSON or struct definitions)
- Which callers are internal to the codebase vs external

### External Contract — Auth and Permissions
- How callers authenticate (API key, JWT, mTLS, internal trust)
- Authorization model and what operations require what permissions

### External Contract — SLAs and Limits
- Throughput limits, latency expectations (p50, p99)
- Retry contract: is the service idempotent? What's safe to retry?

### Dependencies — Upstream Services
- Every service this depends on: name, purpose, failure handling strategy
- Circuit breaker or retry policies

### Dependencies — Infrastructure
- Every database, cache, queue, storage: resource name, usage, key details (schema location, TTL, ordering guarantees)

### Running Locally
- Prerequisites: what must be installed and running
- Exact start command, port/address
- How to verify it's up
- Minimum viable local config (show exact config file content)
- Stub/sandbox modes that prevent real side effects

### Testing
- Unit test commands and what they cover
- Integration test commands and what external deps they need
- Contract tests if the service has a published API contract
- How to exercise the service manually during development (curl examples, test scripts)

### Deployment
- What is deployed (Docker image, binary, Lambda, package)
- Deployment trigger (CI on merge, manual, scheduled)
- Per-environment configuration differences
- Health and readiness endpoints, expected responses
- Startup sequence and expected boot time
- Rollback procedure

### Observability
- Key log events, library, format, production destination
- Key metrics emitted, dashboard location
- Configured alerts and on-call response

### Integration Patterns
- How other parts of the codebase integrate with this service
- A complete, realistic integration example from the actual codebase — not a toy example
- Client instantiation, method calls, error handling, expected error types
- This is often the most referenced section — agents need to know how to call this service correctly

### Competing Patterns
- Services often have "legacy client" and "new client" coexisting
- Old integration patterns that still exist in the codebase
- For each: where the old approach is used, where the new approach is used, migration status

### Implicit Knowledge
- Idempotency gaps (missing deduplication)
- Case sensitivity surprises
- Health endpoint false positives (returns 200 even when upstream is down)
- Timeout mismatches between components
- State that leaks between requests
- Visibility timeout / processing time mismatches in queue-based services

## What the Layer 3 Agent Must Deliver

The task body should remind the Layer 3 agent:

- Read the survey artifacts referenced in this task
- Read the actual API surface (routes, handlers, message schemas) — not just the survey summary
- The domain knowledge file must include: **Scope**, **Conventions** (with evidence and rationale), **Competing Patterns** (mandatory), **Known Pitfalls** (mandatory)
- Optionally include **Foundational Decisions** for service-shaping choices (e.g., "pull-based queue model instead of push-based webhooks" explains the entire processing architecture)
- The integration example must be realistic and complete — it's what agents will copy
- No word limit. Organize by what agents working with this service need most.
- Flag uncertain items with `<!-- REVIEW: description -->`

## Common Blind Spots for Service Domains

- **Integration examples that are too simple**: agents copy examples. If the example skips error handling or uses a simplified client, agents will too.
- **Undocumented error types**: the service returns specific error codes but the domain file only says "returns an error" — agents can't handle errors they don't know about
- **Configuration that differs per environment**: the service works locally but the production config has different behavior (different timeouts, different retry policies, feature flags)
- **Idempotency assumptions**: the service is designed for at-least-once delivery but the domain file doesn't say consumers must be idempotent — agents write non-idempotent consumers
- **Health check semantics**: agents use the health endpoint for deployment verification, but it doesn't actually check downstream dependencies
