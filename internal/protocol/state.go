package protocol

// State is the §6.0 state object: the canonical snapshot of what the user currently
// sees in the controlled NeoVim. It is returned by get_state and as the result of
// every other successful tool call, so this struct is primarily a DECODE TARGET for
// dispatch results passing back up the chain. The three nullable fields use pointers
// so they round-trip as JSON null.
type State struct {
	Root         string        `json:"root"`          // active instance's absolute cwd
	File         *string       `json:"file"`          // current buffer's root-relative path, or null
	AbsoluteFile *string       `json:"absolute_file"` // current buffer's absolute path, or null
	Cursor       Cursor        `json:"cursor"`        // 1-based line, 0-based byte col
	VisibleRange [2]int        `json:"visible_range"` // [top, bottom] visible lines, inclusive (1-based)
	LineCount    int           `json:"line_count"`    // total lines in the current buffer
	Modified     bool          `json:"modified"`      // whether the current buffer has unsaved changes
	UnsavedDiff  *string       `json:"unsaved_diff"`  // unified buffer-vs-disk diff, or null if clean
	Buffers      []BufferEntry `json:"buffers"`       // listed buffers
}

// Cursor is the §6.0 cursor position: a 1-based line and a 0-based byte column,
// matching NeoVim's nvim_win_get_cursor convention.
type Cursor struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// BufferEntry is one listed buffer in §6.0 buffers[].
type BufferEntry struct {
	File     string `json:"file"`     // root-relative path
	Modified bool   `json:"modified"` // whether the buffer has unsaved changes
}
