package nvimrpc

import (
	"fmt"
	"net"

	"github.com/vmihailenco/msgpack/v5"
)

// msgpack-RPC message-type tags (the spec at github.com/msgpack-rpc/msgpack-rpc;
// PROTOCOL.md §2). We only ever originate requests and read the matching
// responses; notifications are never sent and are ignored if received.
const (
	typeRequest      = 0 // [0, msgid, method, params]
	typeResponse     = 1 // [1, msgid, error, result]
	typeNotification = 2 // [2, method, params]
)

// nvimExecLua is the single NeoVim RPC method this connector ever calls. Its
// params are [code, args] — mirroring pynvim's exec_lua(code, *args), which maps
// to nvim_exec_lua(code, [args...]).
const nvimExecLua = "nvim_exec_lua"

// conn is one attached msgpack-RPC connection to a NeoVim socket: the net.Conn
// plus a streaming encoder/decoder and a monotonic msgid. Its methods are NOT
// internally locked — Client serializes all calls (concurrent exec_lua on a
// single socket is unsafe), so at most one request is ever in flight here.
type conn struct {
	nc     net.Conn
	enc    *msgpack.Encoder
	dec    *msgpack.Decoder
	nextID uint32
}

func newConn(nc net.Conn) *conn {
	dec := msgpack.NewDecoder(nc)
	// Decode RPC results into plain Go shapes all the way down: msgpack maps ->
	// map[string]any (string keys), arrays -> []any, ints -> int64, floats ->
	// float64, str/bin -> string. The manifest is an array of descriptor maps; a
	// dispatch result is the {ok,result,warnings,error} envelope map. The flag
	// makes nested values loose; we also read the top frame via
	// DecodeInterfaceLoose so the whole tree is consistent.
	dec.UseLooseInterfaceDecoding(true)
	return &conn{
		nc:  nc,
		enc: msgpack.NewEncoder(nc),
		dec: dec,
	}
}

// call sends one request and returns the decoded result. Any framing, transport,
// codec, or RPC-level error is returned as-is; Client maps it to ErrUnreachable.
func (c *conn) call(method string, params []any) (any, error) {
	id := c.nextID
	c.nextID++

	if err := c.enc.Encode([]any{typeRequest, id, method, params}); err != nil {
		return nil, fmt.Errorf("write request: %w", err)
	}

	// Calls are serialized, so exactly one response is outstanding. Still, skip
	// any stray notification/request frame and validate the msgid on the response.
	for {
		v, err := c.dec.DecodeInterfaceLoose()
		if err != nil {
			return nil, fmt.Errorf("read response: %w", err)
		}
		msg, ok := v.([]any)
		if !ok || len(msg) == 0 {
			return nil, fmt.Errorf("malformed RPC message: %T", v)
		}
		mtype, ok := asInt64(msg[0])
		if !ok {
			return nil, fmt.Errorf("malformed RPC message type: %T", msg[0])
		}
		switch mtype {
		case typeResponse:
			if len(msg) != 4 {
				return nil, fmt.Errorf("malformed response: want 4 elements, got %d", len(msg))
			}
			rid, ok := asInt64(msg[1])
			if !ok || uint32(rid) != id {
				return nil, fmt.Errorf("response msgid mismatch: want %d, got %v", id, msg[1])
			}
			if rpcErr := msg[2]; rpcErr != nil {
				return nil, fmt.Errorf("rpc error: %v", rpcErr)
			}
			return msg[3], nil
		case typeNotification, typeRequest:
			// Not expected for our single-method client; ignore and read on.
			continue
		default:
			return nil, fmt.Errorf("unknown RPC message type %d", mtype)
		}
	}
}

func (c *conn) close() error {
	return c.nc.Close()
}

// asInt64 normalizes the small integer fields of an RPC frame (the type tag and
// msgid) to int64. Loose decoding yields int64/uint64; we accept the narrower
// integer types too in case the decoder's options ever change.
func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case uint64:
		return int64(n), true
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case uint:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	default:
		return 0, false
	}
}
