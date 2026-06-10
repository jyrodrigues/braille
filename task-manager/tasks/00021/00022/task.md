---
id: "00022"
title: Expose a stable MCP tool list; annotate disabled tools instead of dropping them
state: done
priority: 2
parent: "00021"
domains:
    - braille-architecture
files:
    - mcp/braille_mcp/server.py
    - mcp/tests/test_shim.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T01:12:55.471269894-03:00
      commit: 1bf3b42
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T02:37:05.407481762-03:00
      commit: 12d1568
      change:
        - claimed
      editor: db0d25ef-4175-4bbc-9f3a-4ac032a974c9
    - at: 2026-06-10T02:38:59.198715912-03:00
      commit: "5816088"
      change:
        - state:done
      editor: db0d25ef-4175-4bbc-9f3a-4ac032a974c9
completion-summary: 'Made the MCP tool list stable: fetch_tools now builds a types.Tool for EVERY tool in the manifest (enabled or not) instead of dropping disabled ones. A disabled tool (enabled is False) keeps its name and input_schema unchanged and only gets a DISABLED_MARKER suffix appended to its description (''Currently DISABLED by the user in NeoVim — calling it will return tool_disabled until they re-enable it.''). Connection-state handling is untouched: unreachable / no-instance still swaps the whole list for the single braille_status diagnostic, and an empty manifest still falls back to the diagnostic. Updated the module + fetch_tools docstrings to state the stable-list policy and its rationale (prompt-cache stability + no tool flapping). PROTOCOL.md §4.4 reworded from ''The MCP decides whether to surface disabled tools'' to the concrete policy (exposes ALL tools in full, marks disabled ones via description). Tests: replaced test_list_tools_returns_enabled_only with test_list_tools_exposes_full_catalog_including_disabled (asserts reload is present), added test_disabled_tool_is_present_with_marker and test_tool_name_set_is_stable_across_toggle (name set identical with all-enabled vs one-toggled-off); all 18 pass via uv run pytest. tool_disabled call prose is unchanged (existing test_tool_disabled_message still passes). FALLBACK (tools/list_changed): NOT implemented — the stable list makes it unnecessary, since the set of tool names no longer changes on toggle or on the enabled flip. Residual behavior to note: a client that connected while the server was down still sees only braille_status until the harness next calls list_tools; once it re-lists post-connect, the full real tool name set is present (verified by tests). Note: to-do-enhancements.md referenced in the task body does not exist in the repo, so nothing to edit there; diagnose()/braille_status still lists only enabled tools in its prose, which remains accurate and was out of scope.'
---
# Expose a STABLE MCP tool list; annotate disabled tools instead of dropping them

## Problem
`fetch_tools` in `mcp/braille_mcp/server.py` filters disabled tools out of the list it
returns to the MCP client:

```python
for desc in manifest.get("tools", []):
    if not desc.get("enabled", True):
        continue  # disabled tools are hidden; a stale call still yields tool_disabled
    ...
```

Because the shim re-fetches the manifest on **every** `list_tools`, the tool list the
model sees *changes* whenever:
- the user toggles a tool in `:BrailleTools` (enabled flips), or
- the connection flips from unavailable (only `braille_status` surfaced) to connected
  (7 tools), or vice-versa.

Two concrete harms:
1. **Prompt-cache busting.** Any change to the tools array sent to the model invalidates
   the LLM prompt cache on the next request — measurably more cost/latency.
2. **Tool "flapping."** Tools appear/disappear under the model between turns, which is
   confusing and, in practice, forced a manual `/mcp` reconnect twice during our session
   (the unavailable→connected transition never propagated without it).

## Goal
Make the exposed tool list **stable**: always expose the full catalog (all real tools),
and communicate disabled-ness via the tool *description* rather than by removing the tool.
A call to a disabled tool already returns a clean `tool_disabled` (see below), so this is
graceful.

This task ALSO subsumes the separate "emit `tools/list_changed`" idea (note #1 in
`to-do-enhancements.md`): with a stable list there is rarely anything to notify about.
Keep `tools/list_changed` only as a documented FALLBACK if, after this change, a real
need remains (see Acceptance/Fallback).

## What already supports this (do not rebuild)
- The Lua manifest already carries the `enabled` flag for every tool, **including disabled
  ones** — see `plugin/lua/braille/tools.lua` `manifest()` and PROTOCOL.md §4.4 ("`tools`
  reflects every tool the plugin advertises, including disabled ones").
- The dispatch path already rejects a disabled/stale call with `tool_disabled` — see
  `plugin/lua/braille/rpc.lua` `dispatch()` (`if not spec.enabled then ... 'tool_disabled'`)
  and the comment at `mcp/braille_mcp/server.py:140`.
- The shim already maps `tool_disabled` → clear Claude-facing prose in
  `ERROR_TEXT["tool_disabled"]`.

## Changes
In `mcp/braille_mcp/server.py`, `fetch_tools`:
1. Stop `continue`-ing on disabled tools. Build a `types.Tool` for EVERY tool in the
   manifest.
2. When a tool is disabled (`desc.get("enabled") is False`), append a marker to its
   description, e.g.:
   `description + "\n\n(Currently DISABLED by the user in NeoVim — calling it will return tool_disabled until they re-enable it.)"`
   Keep the enabled-tool description unchanged.
3. Keep the existing connection-state handling: if the server is unreachable or there is
   no active instance, still surface the single `braille_status` diagnostic tool (that
   path is unchanged — only the per-tool filtering changes).
4. Update the docstring of `fetch_tools` / the module to describe the stable-list policy.

Update PROTOCOL.md §4.4 wording so it's explicit that the MCP exposes ALL tools and marks
disabled ones in their description (today the doc says "The MCP decides whether to surface
disabled tools to Claude" — make the decision concrete).

## Acceptance criteria
- With all tools enabled vs. one toggled off in `:BrailleTools`, the set of tool NAMES
  returned by `list_tools` is identical; only the disabled tool's description differs.
- Calling a disabled tool returns the existing `tool_disabled` prose (unchanged).
- The unavailable→connected transition no longer requires a manual client reconnect to
  reach the real tools (verify the names are present once connected; note: the harness may
  still cache the very first list — document the residual behavior if so).
- `mcp/tests/test_shim.py` updated/extended: a test asserting disabled tools are present
  (not dropped) and carry the disabled marker; existing tests still pass.
- PROTOCOL.md §4.4 updated.

### Fallback (only if still needed)
If, after the stable-list change, the initial connect-time snapshot still strands a client
that connected while the server was down, additionally implement an MCP
`notifications/tools/list_changed` emitted when a probe observes the connection flip
down→up. Document why it was still necessary. Otherwise explicitly note in the completion
summary that the stable list made `list_changed` unnecessary.

## Test
Run the shim unit tests: `cd mcp && uv run pytest` (or the repo's documented runner; see
`mcp/README.md`).
