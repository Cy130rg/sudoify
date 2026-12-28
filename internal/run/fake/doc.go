// Package fake provides an in-memory recording implementation of run.Runner
// for tests.
//
// Purpose: let tests assert which commands, auth calls, and deauth calls
// happened without executing real processes.
//
// Must never: execute subprocesses or touch the terminal.
//
// How to test: go test ./internal/run/fake.
package fake
