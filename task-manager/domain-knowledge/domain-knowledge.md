---
description: Rules for when and how domain knowledge files should be attached to tasks
---
# Domain Knowledge

## Scope

Governs all modifications to files in `task-manager/domain-knowledge/` and domain entries in `task-manager/config.yaml`. Any task that creates, updates, or deletes domain knowledge files or domain registry entries must carry the `domain-knowledge` domain.

## Rules

- **When removing a domain**, explain what depends on it (tasks carrying that domain) and get explicit approval before deleting the file and removing the config entry.
- **When updating `last-reviewed.txt`**, no user approval is needed — it's just a timestamp.
- Flag uncertain patterns with `<!-- REVIEW: brief description -->` HTML comments.

## Boundaries

- Never remove domains without asking — domains may be referenced by existing tasks.
