// Command sudoify presents a list of proposed commands, each with its reason,
// so a person can inspect and run them one by one.
//
// Purpose: parse command-line arguments, always validate every list through
// check.List first, and dispatch to --print, the interactive picker, keep.Save
// (with optional window_cmd), or waiting-list handling.
//
// Must never: bypass check.List, print refused arguments unquoted, run
// window_cmd through a shell or with the caller's environment, or rely on the
// global flag.CommandLine.
//
// How to test: go test ./cmd/sudoify drives run and parseArgs with
// internal/term/fake, internal/run/fake, and t.TempDir().
package main
