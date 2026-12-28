// Package core defines the domain types shared by all sudoify packages.
//
// Purpose: provide Item, List and Status so every other package shares one
// small vocabulary.
//
// Must never: import os or os/exec, perform any I/O, or hold mutable
// package-level state.
//
// How to test: go test ./internal/core.
package core
