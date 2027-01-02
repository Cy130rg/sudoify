// Package tellai discovers AI instructions files, locates the local guide
// page for sudoify, and appends the setup note on request.
//
// Purpose: offer to tell a person's AI about sudoify on the first interactive
// run when no waiting-list folder exists yet. When input is a terminal, Offer
// waits 0.5 s after printing the prompt and flushes unread terminal input
// before reading the answer.
//
// Must never: touch a real home directory unless passed by the caller, rewrite
// or truncate an existing file, replace a symlink with a regular file, print
// the contents of an instructions file, return a relative guide path, or hold
// mutable package-level state outside the test-only afterDiscard hook.
//
// How to test: go test ./internal/tellai with t.TempDir() and the Linux
// pseudo-terminal tests.
package tellai
