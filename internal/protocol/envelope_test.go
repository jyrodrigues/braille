package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestOKEnvelopeWireShape asserts a successful envelope marshals to the exact bytes
// the Python server emits: keys in {ok, result, warnings, error} order, "error"
// present as null, "warnings" as an array.
func TestOKEnvelopeWireShape(t *testing.T) {
	env := OK(map[string]any{"root": "/p"}, WarnSelectionExceedsWindow)
	got, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	const golden = `{"ok":true,"result":{"root":"/p"},"warnings":["selection_exceeds_window"],"error":null}`
	if string(got) != golden {
		t.Fatalf("wire shape mismatch\n got: %s\nwant: %s", got, golden)
	}
}

// TestOKEnvelopeNoWarningsIsEmptyArray proves warnings serialize as [] (never null)
// when there are none — a load-bearing wire guarantee from PROTOCOL.md §5.1.
func TestOKEnvelopeNoWarningsIsEmptyArray(t *testing.T) {
	got, err := json.Marshal(OK("hi"))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	const golden = `{"ok":true,"result":"hi","warnings":[],"error":null}`
	if string(got) != golden {
		t.Fatalf("wire shape mismatch\n got: %s\nwant: %s", got, golden)
	}
}

// TestErrEnvelopeWireShape asserts a failed envelope: ok:false, result:null,
// warnings:[], and the fatal code in "error".
func TestErrEnvelopeWireShape(t *testing.T) {
	got, err := json.Marshal(Err(CodeNoActiveInstance))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	const golden = `{"ok":false,"result":null,"warnings":[],"error":"no_active_instance"}`
	if string(got) != golden {
		t.Fatalf("wire shape mismatch\n got: %s\nwant: %s", got, golden)
	}
}

// TestZeroValueWarningsCoerced proves the MarshalJSON guarantee holds even for a
// hand-built envelope with a nil Warnings slice (e.g. a decode passthrough), not
// only for envelopes built via the constructors.
func TestZeroValueWarningsCoerced(t *testing.T) {
	got, err := json.Marshal(Envelope{OK: true, Result: nil})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	const golden = `{"ok":true,"result":null,"warnings":[],"error":null}`
	if string(got) != golden {
		t.Fatalf("wire shape mismatch\n got: %s\nwant: %s", got, golden)
	}
}

// TestEnvelopeRoundTrip decodes the canonical golden envelope and re-encodes it,
// asserting byte-for-byte stability — the server passes plugin envelopes through
// verbatim, so decode→encode must not alter the wire shape.
func TestEnvelopeRoundTrip(t *testing.T) {
	const golden = `{"ok":true,"result":{"root":"/p"},"warnings":["selection_exceeds_window"],"error":null}`
	var env Envelope
	if err := json.Unmarshal([]byte(golden), &env); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if env.Error != nil {
		t.Fatalf("error should decode to nil, got %q", *env.Error)
	}
	if !reflect.DeepEqual(env.Warnings, []string{WarnSelectionExceedsWindow}) {
		t.Fatalf("warnings decoded wrong: %#v", env.Warnings)
	}
	got, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("re-marshal: %v", err)
	}
	if string(got) != golden {
		t.Fatalf("round-trip mismatch\n got: %s\nwant: %s", got, golden)
	}
}
