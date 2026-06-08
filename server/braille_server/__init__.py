"""braille-server: thin HTTP router between the VM-side MCP and the active NeoVim instance.

Implements the host side of the wire contract in ../PROTOCOL.md. Owns the active-instance
slot, relays manifest()/dispatch() to the plugin via pynvim, and the daemon lifecycle.
This is a skeleton; the implementation lands in `daemon.py`.
"""

__version__ = "0.1.0"
