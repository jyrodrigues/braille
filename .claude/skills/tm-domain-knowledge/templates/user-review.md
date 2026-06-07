---
description: Research brief for creating the backlog user review task body. The Layer 2 agent reads this to write a rich task body. The reviewing agent follows the task body, not this template directly.
---

# User Review — Task Body Brief

This template is consumed by the **Layer 2 Domain Architecture agent** when creating the backlog Summary + Review task. It defines what the task body should instruct the reviewing agent to do.

This is the single user interaction point in the domain knowledge bootstrap workflow. Every other layer runs autonomously. This task exists because some decisions cannot be made from code evidence alone.

## What the Task Body Must Include

1. A list of all domain knowledge files to read
2. References to the Domain Map artifact (Layer 2) and cross-domain analysis artifact (Layer 4)
3. The review methodology below
4. The five categories of review items
5. Conversation pacing guidance

## Review Methodology

The task body should instruct the reviewing agent:

### Preparation
- Read ALL domain knowledge files, the Domain Map, and the cross-domain analysis before presenting anything
- Search for all `<!-- REVIEW: ... -->` comments across domain files
- Build a complete picture before opening the conversation

### Opening Statement
- Summary: N domains defined (by category), N files created, N items needing review
- Do NOT ask the user to read all files first — surface what matters

### Per-Domain Presentation
- For each domain file: one-paragraph summary, then flagged items
- Pause for user input after each domain before moving to the next
- Do NOT dump all flags at once

## Five Categories of Review Items

The task body should describe these categories so the reviewing agent knows how to classify and present issues:

### Category 1: Competing Patterns Requiring Business Context
- Patterns that can't be adjudicated from code alone
- Present both patterns with frequency and evidence
- **Always include a recommendation**: "I recommend X because [reason] — does that match your intent?" not "Which do you prefer?"

### Category 2: Domain Taxonomy Decisions
- Whether the domain breakdown is correct
- Present the current decision, the alternative, and a recommendation with reasoning

### Category 3: Missing Knowledge
- Things that couldn't be determined from static analysis
- Deployment procedures, approval flows, rollback steps, runbooks
- Ask the user to fill in or point to documentation

### Category 4: Correctness Verification
- Areas where the agent wants confirmation its understanding is right
- Present the documented understanding and ask for verification

### Category 5: Stale Knowledge Flags
- Evidence that documented patterns are changing (TODO comments, unused code for new approach)
- Ask whether to document only current state or also cover the planned migration

## Conversation Guidance

The task body should include:

### Pacing
- One domain at a time. Stop and wait after each.

### Handling Corrections
- Restate the correction before editing: "So you're saying [restatement]. I'll update [section] of [file] to say [new text]. Correct?"
- Edit only after confirmation. Show diffs.

### Scope Discipline
- This is a review of domain knowledge files, not a general consulting session
- If the user raises out-of-scope questions, note them and redirect

### After the Conversation
- Apply all agreed edits, verify each with user before saving
- Remove all resolved `<!-- REVIEW: ... -->` comments
- Update `task-manager/domain-knowledge/last-reviewed.txt` to today's date
- Ensure the CLAUDE.md suggestions task is unblocked

### Summary
End with what changed, what remains open, and confirmation that domain knowledge files are ready.

## What This Task Is NOT

Include in the task body:
- Not passive — the agent has opinions from reading the code. State recommendations. The user can override but should not have to do the agent's analysis.
- Not the only chance — domain knowledge files can be updated at any time. This is the bootstrap review, not a permanent lock.
- Not a full codebase review — reviewing domain knowledge files, not the codebase itself.
