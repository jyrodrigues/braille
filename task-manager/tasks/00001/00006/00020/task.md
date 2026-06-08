---
id: "00020"
title: 'Fix TESTING.md setup tools example: tools={reload=false}, not nested {enabled=false}'
description: TESTING.md ~line 110 shows `tools = { reload = { enabled = false } }` but plugin apply_config/set_enabled treat a table value as truthy (enabled ~= false), so it is a no-op. Real format is `tools = { reload = false }` — see plugin/lua/braille/tools.lua:98 (apply_config) and plugin/test/ui_spec.lua:108. README.md and plugin/README.md already use the correct form.
state: done
priority: 0
parent: "00006"
files:
    - TESTING.md
history:
    - at: 2026-06-07T23:49:02.489851979-03:00
      commit: d11bc23
      change:
        - created
      editor: 9346fe48-7abe-457f-878f-3d61432f83ca
    - at: 2026-06-07T23:49:15.914912082-03:00
      commit: 9b99596
      change:
        - description
      editor: 9346fe48-7abe-457f-878f-3d61432f83ca
    - at: 2026-06-08T00:06:36.731054328-03:00
      commit: 12428d7
      change:
        - state:ready
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-08T00:06:36.844840305-03:00
      commit: cafe08b
      change:
        - claimed
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-08T00:06:56.639520596-03:00
      commit: 49f04ae
      change:
        - state:done
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
completion-summary: Changed TESTING.md:110 setup example from nested 'tools = { reload = { enabled = false } }' (a silent no-op, since apply_config treats any table value as truthy) to the flat boolean form 'tools = { reload = false }'. Verified against plugin/lua/braille/tools.lua apply_config docstring and plugin/README.md, which already use the flat form. No divergence from task body.
---
