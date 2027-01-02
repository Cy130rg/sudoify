// Package picker runs the interactive draw, key-read, and action loop.
//
// Purpose: present a validated list in a terminal, let the person move with
// arrow keys or j/k, run one command per explicit key press, and open web page
// steps detached in the browser with one-by-one direction ticking.
//
// Must never: reach into check, view, term, or run internals (use only their
// exported APIs); run a command or open a page that does not fit whole on
// screen; tick a direction while the directions screen does not fit whole; run
// a command, auth, or line editor while raw mode or wrap-off is active; skip
// Drain after running a command, drawing the page directions screen, or
// returning to the list from a page step; or skip Deauth on exit when Auth ran.
//
// How to test: run go test ./internal/picker using internal/term/fake and
// internal/run/fake.
package picker
