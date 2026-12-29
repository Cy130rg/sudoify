// Package keep stores and retrieves waiting lists when sudoify is invoked
// without a terminal.
//
// Purpose: persist lists privately in $XDG_STATE_HOME/sudoify (treating a
// relative XDG_STATE_HOME as unset) or ~/.local/state/sudoify, hand out the
// oldest unexpired list exactly once (holding an exclusive flock on the folder
// in Next from reading to removing), discard expired lists (older than 7 days)
// and unreadable files without leaking their contents, and count waiting lists
// without modifying the folder. keep does not call check; callers must validate
// every list with check.List before Save and again after Next.
//
// Must never: create world-readable files or directories, repair an insecure
// directory, follow symlinks, include file contents in error messages, execute
// commands, call check, or open a list older than 7 days.
//
// How to test: go test -race -count=1 ./internal/keep using t.TempDir(), an
// injected clock, and a directory flock check (TestNextWaitsForTheLock).
package keep
