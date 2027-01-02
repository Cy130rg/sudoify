// Package check validates a core.List before it is printed, kept, or shown
// in the picker.
//
// Purpose: reject any list that could hide, pad, or spoof what runs or opens,
// including invalid --page URLs, missing or unsafe --step directions, and
// combining --page with --host, failing closed so unvalidated input is never
// displayed, opened, or executed.
//
// Must never: perform I/O, access the filesystem, run subprocesses, or accept
// an unvalidated list.
//
// How to test: pure table-driven tests with go test ./internal/check.
package check
