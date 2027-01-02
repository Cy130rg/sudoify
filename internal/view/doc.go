// Package view formats a picker screen for a given terminal size without
// touching the terminal.
//
// Purpose: compute the exact lines to draw for both the list screen (Rows) and
// the web-page directions screen (PageRows), and report whether the place, the
// chosen step, its reason, and any page directions fit whole on screen (the
// title and note are cut to one line).
//
// Must never: perform I/O, access a terminal, execute commands, or silently
// truncate the chosen command, page address, reason, or directions (if they
// do not fit whole, Fits is false).
//
// How to test: pure table-driven tests across terminal sizes, wide runes,
// long commands, long reasons, and wrapped page directions with
// go test ./internal/view.
package view
