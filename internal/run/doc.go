// Package run executes one approved command and manages sudo authentication
// and deauthentication.
//
// Purpose: expose the Runner interface and an Exec implementation attached to
// the real terminal, holding SIGINT with term.HoldInterrupt during Run and
// Auth so Ctrl-C ends the child command instead of sudoify.
//
// Must never: read, ask for, or see a password; run a command without the
// person's explicit action; or pass a remote command through a local shell
// instead of ssh.
//
// How to test: run go test ./internal/run with made-up ssh and sudo programs
// placed first in PATH; use internal/run/fake when testing callers.
package run
