// Package term provides the minimal terminal interface used by the picker
// and its implementation backed by stty and /bin/bash.
//
// Purpose: check for a real terminal with stty -g, switch raw mode safely with
// idempotent restore, query screen size, decode strictly one key per read
// (draining trailing pasted input until quiet for 0.1 s via min 0 time 1),
// hold SIGINT via signal.Notify while children run, and edit a single line
// without interpolating user text into a shell script.
//
// Must never: depend on a third-party terminal library, return a key from
// multi-key or pasted input, use signal.Ignore (children must keep Ctrl-C),
// interpolate edited text into a shell command, or leave raw mode unrestored.
//
// How to test: go test ./internal/term for key decoding, size parsing, drain
// error handling, pipe-based checks, and Linux pseudo-terminal tests; use
// internal/term/fake when testing callers.
package term
