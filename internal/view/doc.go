// Package view formats a picker screen for a given terminal size without
// touching the terminal.
//
// Purpose: compute the exact lines to draw and report whether the place, the
// chosen command, and its reason fit whole on screen (the title and note are
// cut to one line).
//
// Must never: perform I/O, access a terminal, execute commands, or silently
// truncate the chosen command or its reason (if they do not fit whole, Fits is
// false).
//
// How to test: pure table-driven tests across terminal sizes, wide runes,
// long commands, and long reasons with go test ./internal/view.
package view
