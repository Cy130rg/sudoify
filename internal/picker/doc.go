// Package picker runs the interactive draw, key-read, and action loop.
//
// Purpose: present a validated list in a terminal, let the person move with
// arrow keys or j/k, and run one command per explicit key press.
//
// Must never: reach into check, view, term, or run internals (use only their
// exported APIs); run a command that does not fit whole on screen; run a
// command, auth, or line editor while raw mode or wrap-off is active; skip
// Drain after running a command; or skip Deauth on exit when Auth ran.
//
// How to test: run go test ./internal/picker using internal/term/fake and
// internal/run/fake.
package picker
