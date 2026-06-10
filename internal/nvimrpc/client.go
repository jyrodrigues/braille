// Package nvimrpc is Braille's own thin NeoVim msgpack-RPC connector: the
// host-internal hop from braille-server to the active NeoVim instance
// (PROTOCOL.md §2, §5.2). It replaces the Python pynvim bridge
// (server/braille_server/nvim_client.py) with the SAME behavioral contract and
// nothing more — attach to a `v:servername` unix socket, run `exec_lua` and
// decode the result, cache one connection per servername, and on RPC failure
// evict and re-attach exactly once before surfacing the instance as unreachable.
//
// We deliberately do NOT depend on neovim/go-client (owner preference; it is the
// documented fallback only). We own only the RPC framing + lifecycle and lean on
// a vetted msgpack codec (github.com/vmihailenco/msgpack/v5) for the wire format.
// The Python single-thread / main-thread / set_wakeup_fd constraints do not apply
// here (no asyncio); we keep only the behavioral contract: serialized RPC and a
// dead socket -> unreachable.
package nvimrpc

import (
	"errors"
	"fmt"
	"net"
	"sync"
)

// ErrUnreachable mirrors the Python NvimClient's NvimUnreachable: the registered
// socket could not be attached, or an established RPC errored mid-flight. The
// server maps this to no_active_instance and clears the active slot, so Claude
// gets a clean "no instance connected" message instead of a 500 (PROTOCOL.md §8).
// Every transport/codec/RPC error wraps it with %w so callers can
// errors.Is(err, ErrUnreachable).
var ErrUnreachable = errors.New("nvim unreachable")

// Client caches one msgpack-RPC connection per servername and serializes every
// call behind a single mutex — concurrent exec_lua on one NeoVim socket is
// genuinely unsafe, and there is only ever one active instance anyway. Because
// calls are serialized there is at most one in-flight request, so msgid
// correlation is trivial (we still validate the response msgid). The dialer is
// injectable so tests drive a fake msgpack-RPC server over a temp unix socket
// without a real NeoVim.
type Client struct {
	mu    sync.Mutex
	conns map[string]*conn
	dial  func(servername string) (net.Conn, error)
}

// New returns a Client that dials NeoVim sockets over unix domain sockets
// (net.Dial("unix", servername)), mirroring pynvim.attach("socket", path=...).
func New() *Client {
	return &Client{
		conns: make(map[string]*conn),
		dial: func(servername string) (net.Conn, error) {
			return net.Dial("unix", servername)
		},
	}
}

// ExecLua runs `code` (with `args`) on `servername` via nvim_exec_lua and returns
// the decoded result (map[string]any / []any / scalars). It mirrors
// NvimClient.exec_lua: try the cached connection; on a mid-call failure evict it
// and attempt exactly one fresh dial; a second failure -> ErrUnreachable. A dial
// (attach) failure is returned immediately as ErrUnreachable without a retry,
// matching the Python `except NvimUnreachable: raise`.
//
// The two calls the server ever makes (PROTOCOL.md §5.2):
//
//	manifest(): ExecLua(servername, "return require('braille.rpc').manifest()")
//	dispatch(): ExecLua(servername, "return require('braille.rpc').dispatch(...)", tool, args)
func (c *Client) ExecLua(servername, code string, args ...any) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// params mirror pynvim's exec_lua(code, *args) -> nvim_exec_lua(code, [args...]).
	params := []any{code, normalizeArgs(args)}

	// Attempt 1: cached connection (or the first dial).
	cn, err := c.getLocked(servername)
	if err != nil {
		return nil, err // dial failed -> ErrUnreachable, no retry
	}
	res, callErr := cn.call(nvimExecLua, params)
	if callErr == nil {
		return res, nil
	}

	// The connection died mid-call: evict it and re-attach exactly once.
	c.closeLocked(servername)

	cn, err = c.getLocked(servername)
	if err != nil {
		return nil, err // re-dial failed -> ErrUnreachable
	}
	res, callErr = cn.call(nvimExecLua, params)
	if callErr != nil {
		c.closeLocked(servername)
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, callErr)
	}
	return res, nil
}

// getLocked returns the cached connection for servername, dialing a fresh one if
// none is cached. Dial failures are wrapped as ErrUnreachable. Caller holds c.mu.
func (c *Client) getLocked(servername string) (*conn, error) {
	if cn := c.conns[servername]; cn != nil {
		return cn, nil
	}
	nc, err := c.dial(servername)
	if err != nil {
		return nil, fmt.Errorf("%w: attach %q: %v", ErrUnreachable, servername, err)
	}
	cn := newConn(nc)
	c.conns[servername] = cn
	return cn, nil
}

// Close drops and closes the cached connection for servername, if any.
func (c *Client) Close(servername string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked(servername)
}

// CloseAll drops and closes every cached connection.
func (c *Client) CloseAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for servername, cn := range c.conns {
		delete(c.conns, servername)
		_ = cn.close()
	}
}

func (c *Client) closeLocked(servername string) {
	if cn := c.conns[servername]; cn != nil {
		delete(c.conns, servername)
		_ = cn.close()
	}
}

// normalizeArgs guarantees the exec_lua args travel as a msgpack array, never
// nil: pynvim sends nvim_exec_lua(code, [args...]) with a (possibly empty) list,
// so a no-arg manifest() call must encode [] rather than a bare nil.
func normalizeArgs(args []any) []any {
	if args == nil {
		return []any{}
	}
	return args
}
