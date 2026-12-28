package fake

import (
	"bytes"
	"io"
	"sync"

	"sudoify/internal/term"
)

// Terminal is an in-memory term.Terminal for tests.
type Terminal struct {
	// Keys are returned one per call to Key until exhausted, after which io.EOF
	// is returned.
	Keys []term.Key
	// Rows and Cols are returned by Size.
	Rows int
	Cols int
	// Edits are returned one per call to Edit. When exhausted or empty, Edit
	// returns the original text unchanged.
	Edits []string
	// Out captures all bytes written through Write.
	Out bytes.Buffer

	// Call counters recorded for assertions.
	RawCalls   int
	Restores   int
	DrainCalls int

	// Optional error hooks.
	RawErr   error
	SizeErr  error
	KeyErr   error
	DrainErr error
	EditErr  error
}

var _ term.Terminal = (*Terminal)(nil)

// New returns a fake Terminal with the given dimensions and scripted keys.
func New(rows, cols int, keys ...term.Key) *Terminal {
	copied := make([]term.Key, len(keys))
	copy(copied, keys)
	return &Terminal{
		Rows: rows,
		Cols: cols,
		Keys: copied,
	}
}

// Write appends p to Out.
func (t *Terminal) Write(p []byte) (int, error) {
	return t.Out.Write(p)
}

// String returns everything written to Out.
func (t *Terminal) String() string {
	return t.Out.String()
}

// Raw records the call and returns an idempotent restore function that
// increments Restores at most once.
func (t *Terminal) Raw() (func(), error) {
	t.RawCalls++
	var once sync.Once
	restore := func() {
		once.Do(func() {
			t.Restores++
		})
	}
	if t.RawErr != nil {
		return restore, t.RawErr
	}
	return restore, nil
}

// Size returns Rows and Cols, or SizeErr if set.
func (t *Terminal) Size() (int, int, error) {
	if t.SizeErr != nil {
		return 0, 0, t.SizeErr
	}
	return t.Rows, t.Cols, nil
}

// Key pops and returns the next scripted key, or KeyNone and io.EOF when none
// remain.
func (t *Terminal) Key() (term.Key, error) {
	if t.KeyErr != nil {
		return term.KeyNone, t.KeyErr
	}
	if len(t.Keys) == 0 {
		return term.KeyNone, io.EOF
	}
	k := t.Keys[0]
	t.Keys = t.Keys[1:]
	return k, nil
}

// Drain increments DrainCalls and returns DrainErr if set.
func (t *Terminal) Drain() error {
	t.DrainCalls++
	return t.DrainErr
}

// Edit pops the next scripted edit response, returning text unchanged when no
// edits remain or when the scripted edit is empty.
func (t *Terminal) Edit(prompt, text string) (string, error) {
	_ = prompt
	if t.EditErr != nil {
		return "", t.EditErr
	}
	if len(t.Edits) == 0 {
		return text, nil
	}
	next := t.Edits[0]
	t.Edits = t.Edits[1:]
	if next == "" {
		return text, nil
	}
	return next, nil
}
