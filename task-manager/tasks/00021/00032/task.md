---
id: "00032"
title: Fix stale README 'highlight' tool-table row (says 'temporary flash, auto-clears ~1.5s'; highlight is now persistent per PROTOCOL §6.4)
state: done
priority: 0
parent: "00021"
files:
    - README.md
history:
    - at: 2026-06-10T03:38:03.554549302-03:00
      commit: 3dd643b
      change:
        - created
      editor: be61d2fd-01ec-429b-8ae0-89ab5a5eea00
    - at: 2026-06-10T11:13:51.262085238-03:00
      commit: ac4e699
      change:
        - state:ready
      editor: 15a8dfaf-282d-4633-981d-e1404854554e
    - at: 2026-06-10T11:13:51.394218402-03:00
      commit: 6ab523b
      change:
        - claimed
      editor: 15a8dfaf-282d-4633-981d-e1404854554e
    - at: 2026-06-10T11:16:54.281832927-03:00
      commit: 0c7b0a6
      change:
        - state:done
      editor: 15a8dfaf-282d-4633-981d-e1404854554e
completion-summary: 'Fixed the stale README tool-table ''highlight'' row: replaced ''**Temporary** flash, auto-clearing after ~1.5s'' with ''**Persistent** highlight via extmarks; no auto-clear timer; does not move the cursor; cleared by clear/next highlight|select/<C-l>'', matching PROTOCOL §6.4. Diverged slightly from the title''s narrow scope: also fixed the adjacent ''clear'' row, which still said ''leaves an in-flight flash alone'' — a direct consequence of the same stale flash assumption that would have made the table self-contradictory; it now reads ''Clear all persistent braille highlights (the BrailleSelect extmarks set by highlight/select)'', matching §6.6. Left the ''select'' row''s pre-existing ''next select'' wording (should be ''next highlight/select'') untouched as out of scope. Only README.md changed; committed as 0c7b0a6.'
---
