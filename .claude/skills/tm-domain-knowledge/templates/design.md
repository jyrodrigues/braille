---
description: Research brief for creating Layer 3 task bodies for design domains (design-web, design-ios, design-android, design-desktop, etc.). The Layer 2 agent reads this to know what to include in the task body.
---

# Design Domain — Task Body Brief

This template is consumed by the **Layer 2 Domain Architecture agent** when creating Layer 3 tasks for design domains. It defines what the task body should instruct the Layer 3 agent to research and document.

A design domain covers the visual system, component library, interaction conventions, and accessibility requirements for one platform surface. Language and framework conventions belong in the language/platform domain — this domain covers the design layer only.

The Layer 3 agent writes the domain knowledge file. Its output structure is not prescribed — the agent organizes by what matters most for the specific platform's design system. The mandatory sections come from the SKILL.md.

## What the Task Body Must Include

1. The platform name (web, iOS, Android, etc.)
2. Which survey artifacts to read (task IDs)
3. The domain's scope and explicit exclusions
4. Conflicts from surveys that this domain file must address
5. The research checklist below (relevant items only — omit items for which the project has no established system)

## Research Checklist

### Token System
- How design values are abstracted (CSS custom properties, design tokens JSON, SwiftUI environment values, etc.)
- The full token hierarchy — name every token and its semantic meaning
- Exact usage rules for each token (which token for which purpose)
- Token naming convention

### Theme Architecture
- Number of themes (dark/light, brand variants)
- Where theme files live
- What selector or mechanism scopes a theme
- How the active theme is persisted
- Flash-of-unstyled-content prevention

### CSS Framework / Styling Integration
- Framework name and version (Tailwind, styled-components, CSS modules, SwiftUI modifiers, etc.)
- Configuration approach
- How design tokens are bridged into the framework
- Custom utilities or plugins
- Naming conventions for utility composition or style classes

### Typography
- Font family conventions (system stack, custom fonts, fallbacks)
- Type scale: size/weight combinations for headings, body, captions, code
- Line height and letter spacing rules

### Spacing System
- Spacing scale and base unit
- Spacing conventions for common patterns (card padding, list gaps, form fields, modal padding)
- When to use gap vs margin vs padding

### Elevation and Shadow
- Shadow tokens defined
- Elevation-to-component mapping
- Z-index scale for layered components

### Component Inventory
- Every reusable component: name, file location, variants, usage rules
- Anti-patterns per component ("Do NOT use primary for navigation links")
- Accessibility requirements per component ("Icon-only buttons must have aria-label")

### UI Patterns
- Empty states: what the UI shows, which component
- Loading states: skeleton, spinner, blur, optimistic UI — when to use each
- Error states: toast, inline, error boundary, banner — when to use each
- Confirmation dialogs: when required, what they look like
- Forms: standard layout, validation error display (on submit or blur)
- Data tables: column config, sorting, filtering, pagination conventions

### Animation and Motion
- Every animation used with timing values (durations, easing functions)
- prefers-reduced-motion handling
- Which elements animate and which don't

### Focus Management
- Focus ring style (color, width, offset)
- Modal focus: where focus goes on open, returns on close
- Tab order conventions for complex components

### Keyboard Navigation
- Per-component keyboard interactions
- Arrow key navigation in lists/trees
- Escape to dismiss modals/dropdowns
- Roving tabindex patterns

### Touch and Pointer
- Minimum touch target size
- Hover state suppression on touch devices
- Supported gestures (swipe, long press, pinch)

### Responsive Design
- Exact breakpoints and what changes at each
- Mobile-first vs desktop-first approach
- Precise layout change descriptions (not "sidebar collapses" but exact width/transition behavior)

### Accessibility
- Target standard (WCAG 2.1 AA, etc.)
- Implemented ARIA patterns with exact implementation details (not just attribute names but expected values and management)
- Accessibility anti-patterns specific to this codebase
- Contrast requirements and which tokens/classes fail them

### Visual QA
- Storybook or component explorer: how to run
- Screenshot testing tool and commands
- Design reference source (Figma, Zeplin, tokens JSON)
- Manual review checklist: dark/light mode, mobile viewport, reduced motion, keyboard, screen reader

### Competing Patterns
- Components refactored but old versions still in use
- Different screens built at different times with different conventions
- Third-party components that use different token names
- Multiple spacing or typography approaches

### Implicit Knowledge
- Token naming gotchas (opacity syntax, missing wrappers)
- Framework version-specific behavior
- Animation classes that use arbitrary values vs static classes
- Components that look similar but have different APIs
- Accessibility gaps that need fixing vs intentional choices

## What the Layer 3 Agent Must Deliver

The task body should remind the Layer 3 agent:

- Read the survey artifacts and inspect actual component code, theme files, and CSS/style definitions
- The domain knowledge file must include: **Scope**, **Conventions** (with evidence and rationale), **Competing Patterns** (mandatory), **Known Pitfalls** (mandatory)
- Optionally include **Foundational Decisions** for system-shaping choices (e.g., "all styling via Tailwind utilities + CSS custom properties — no CSS modules, no styled-components" explains the entire styling approach)
- Every token, component, and pattern must reference the actual file where it's defined
- Accessibility requirements are not optional — every component description must address accessibility
- No word limit. Organize by what agents building UI need most.
- Flag uncertain items with `<!-- REVIEW: description -->`

## Common Blind Spots for Design Domains

- **Token misuse**: agents use `text-muted` for readable text because nothing told them it's decorative-only — contrast fails
- **Missing animation specs**: agents either skip animation or invent their own timings, creating visual inconsistency
- **Accessibility after-the-fact**: agents build the component, then try to add ARIA attributes. The domain file should present accessibility as integral, not bolt-on.
- **Responsive behavior gaps**: agents build for desktop and the mobile layout is broken because they didn't know about the breakpoint behavior
- **Component variant confusion**: two buttons that look similar but have different APIs, and agents use the wrong one
- **Theme-breaking changes**: agents add a color that works in light mode but is invisible in dark mode because they didn't test both themes
