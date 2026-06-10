package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

// sampleState is the §6.0 state object exactly as documented in PROTOCOL.md.
const sampleState = `{
  "root": "/home/me/projects/braille",
  "file": "src/main.py",
  "absolute_file": "/home/me/projects/braille/src/main.py",
  "cursor": { "line": 42, "col": 0 },
  "visible_range": [33, 80],
  "line_count": 412,
  "modified": false,
  "unsaved_diff": null,
  "buffers": [
    { "file": "src/main.py", "modified": false },
    { "file": "README.md", "modified": true }
  ]
}`

// TestStateDecode decodes the §6.0 sample and checks every field, including the
// nullable pointers (file/absolute_file set, unsaved_diff null).
func TestStateDecode(t *testing.T) {
	var s State
	if err := json.Unmarshal([]byte(sampleState), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if s.Root != "/home/me/projects/braille" {
		t.Errorf("root = %q", s.Root)
	}
	if s.File == nil || *s.File != "src/main.py" {
		t.Errorf("file = %v", s.File)
	}
	if s.AbsoluteFile == nil || *s.AbsoluteFile != "/home/me/projects/braille/src/main.py" {
		t.Errorf("absolute_file = %v", s.AbsoluteFile)
	}
	if s.Cursor != (Cursor{Line: 42, Col: 0}) {
		t.Errorf("cursor = %+v", s.Cursor)
	}
	if s.VisibleRange != [2]int{33, 80} {
		t.Errorf("visible_range = %v", s.VisibleRange)
	}
	if s.LineCount != 412 {
		t.Errorf("line_count = %d", s.LineCount)
	}
	if s.Modified {
		t.Errorf("modified should be false")
	}
	if s.UnsavedDiff != nil {
		t.Errorf("unsaved_diff should be null, got %q", *s.UnsavedDiff)
	}
	want := []BufferEntry{
		{File: "src/main.py", Modified: false},
		{File: "README.md", Modified: true},
	}
	if !reflect.DeepEqual(s.Buffers, want) {
		t.Errorf("buffers = %#v", s.Buffers)
	}
}

// TestStateDecodeLossless proves no field is dropped: decode the §6.0 sample into
// State, re-encode, and compare against the sample decoded into a generic map. Equal
// maps mean the struct captured every documented field with the right JSON tags.
func TestStateDecodeLossless(t *testing.T) {
	var s State
	if err := json.Unmarshal([]byte(sampleState), &s); err != nil {
		t.Fatalf("unmarshal struct: %v", err)
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal struct: %v", err)
	}

	var fromStruct, fromSample map[string]any
	if err := json.Unmarshal(encoded, &fromStruct); err != nil {
		t.Fatalf("unmarshal re-encoded: %v", err)
	}
	if err := json.Unmarshal([]byte(sampleState), &fromSample); err != nil {
		t.Fatalf("unmarshal sample: %v", err)
	}
	if !reflect.DeepEqual(fromStruct, fromSample) {
		t.Fatalf("lossy round-trip\n struct: %#v\n sample: %#v", fromStruct, fromSample)
	}
}
