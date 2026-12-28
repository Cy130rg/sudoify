// Package fake provides an in-memory implementation of term.Terminal for
// testing callers without a real terminal.
//
// Purpose: supply scripted keys, screen dimensions, edit responses, and an
// output buffer.
//
// Must never: import os/exec or touch a real terminal device.
//
// How to test: go test ./internal/term/fake.
package fake
