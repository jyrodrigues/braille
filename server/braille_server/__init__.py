"""braille-server: thin HTTP router between the VM-side MCP and the active NeoVim instance.

Implements the host side of the wire contract in ../PROTOCOL.md. Owns the active-instance
slot (`state.py`), relays manifest()/dispatch() to the plugin via pynvim (`nvim_client.py`),
and routes the five HTTP endpoints (`app.py`). The daemon lifecycle — detached
single-instance startup, idle self-termination, and the `braille-server` entry point —
lands in `daemon.py`.
"""

__version__ = "0.1.0"
