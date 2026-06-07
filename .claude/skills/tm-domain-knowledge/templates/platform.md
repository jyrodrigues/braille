---
description: Research brief for creating Layer 3 task bodies for platform domains (backend, frontend-web, frontend-ios, cli, data-pipeline, etc.). The Layer 2 agent reads this to know what to include in the task body.
---

# Platform Domain — Task Body Brief

This template is consumed by the **Layer 2 Domain Architecture agent** when creating Layer 3 tasks for platform domains. It defines what the task body should instruct the Layer 3 agent to research and document.

The Layer 3 agent writes the domain knowledge file. Its output structure is not prescribed — the agent organizes by what matters most for the specific platform. The mandatory sections come from the SKILL.md.

## What the Task Body Must Include

1. The platform name and what deployment surface it covers
2. Which survey artifacts to read (task IDs)
3. The domain's scope and explicit exclusions (from the Domain Map)
4. Conflicts from surveys that this domain file must address
5. The research checklist below (relevant items only)

## Research Checklist

### Repository Location and Entry Points
- Which directories contain this platform's code
- The primary entry point (main.go, src/main.tsx, AppDelegate.swift, etc.)
- How this platform relates to other platforms in the repo (shared code, monorepo boundaries)

### Prerequisites
- Every tool that must be installed, with version constraints and verification commands
- Environment variables required for the build
- External services that must be running
- Generated code that must exist before building
- Be precise: "Go 1.23.0 or later" not "Install Go"

### Build Commands
- Exact commands in execution order
- Output location (bin/, dist/, .build/)
- Dev build vs release build commands
- Fast rebuild path if one exists
- Commands that must NOT be run and why
- Build-time embedding or asset compilation steps

### Development Loop
- Exact command to start a dev server, what port it listens on
- Companion processes needed (API server for frontend dev, etc.)
- HMR/live reload behavior
- Frontend-to-backend proxy configuration
- URLs to open in browser
- Minimum viable local configuration (show exact config, not just "create a config file")

### Environment Setup
- Config files to create locally with required fields
- .env.example location or explicit env var list
- Database setup, seed data
- How to get dev credentials for external services
- Stub/sandbox modes that prevent side effects

### Development Feedback Loop
- For each change type: what command, how fast, where to see the result
  - Source code change → ...
  - Config change → ...
  - Schema/migration change → ...
  - Generated code change → ...

### Testing
- Exact commands: full suite, single test, coverage
- What requires running services (integration) vs nothing (unit)
- Test database setup (own DB? fixtures? in-memory?)
- External service mocking strategy
- Test helpers and fixture locations
- CI configuration: where, what it runs, differences from local

### Deployment
- Environments (local, staging, production) and config differences
- Exact deployment commands or CI trigger description
- Configuration management (env vars, secrets manager, feature flags)
- How to add a new configuration value (trace code change → deployed config)
- Health check endpoint and expected response
- Rollback procedure

### Observability
- Logging: library, format, levels, production destination, required fields per log line
- Metrics: what's emitted, dashboard location
- Distributed tracing configuration
- Alerting: configured alerts, their meaning, on-call response

### Competing Patterns
- Every case where operational procedures have two approaches
  - Two ways to run migrations
  - Two test database setup patterns
  - Two ways to configure env vars
  - Old deploy scripts vs new deploy scripts
- Competing patterns in operations are more dangerous than in code — agents run the wrong command

### Implicit Knowledge
- Commands that appear to succeed but have silent failures
- Environment-specific behavior that confuses people
- Dependency version conflicts
- State that persists across test runs
- Port conflicts and how to change defaults
- Startup ordering constraints

## What the Layer 3 Agent Must Deliver

The task body should remind the Layer 3 agent:

- Read the survey artifacts referenced in this task
- Do additional investigation of build files, CI config, Makefiles, Dockerfiles, deploy scripts
- The domain knowledge file must include: **Scope**, **Conventions** (with evidence and rationale), **Competing Patterns** (mandatory), **Known Pitfalls** (mandatory)
- Optionally include **Foundational Decisions** for platform-shaping choices (e.g., "frontend is embedded in the Go binary" explains the entire build and dev workflow)
- Every command must be exact and verified as working. Every config reference must name the file and field.
- No word limit. Platform domains with deployment, testing, and observability coverage will be longer than simple platforms with just build-and-run.
- Flag uncertain items with `<!-- REVIEW: description -->`

## Common Blind Spots for Platform Domains

- **Missing dev setup steps**: agents try to build and get cryptic errors because a prerequisite wasn't mentioned
- **Config that only exists in CI**: env vars set in CI but not documented anywhere in the repo
- **Silent build failures**: the build "succeeds" but produces an incomplete artifact (e.g., missing embedded assets)
- **Port/address assumptions**: hardcoded ports that conflict with other services in the same repo
- **Migration ordering**: database migrations that must run before the service starts, with no automated check
- **Generated code freshness**: generated files that are committed but stale, causing confusing behavior when agents make changes to the source of truth
