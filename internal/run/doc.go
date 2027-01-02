// Package run executes one approved command, opens an approved web page in
// the background, and manages sudo authentication and deauthentication.
//
// Purpose: expose the Runner interface and an Exec implementation attached to
// the real terminal (holding SIGINT with term.HoldInterrupt during Run and
// Auth so Ctrl-C ends the child command instead of sudoify), plus detached
// browser opening with xdg-open (Linux) or /usr/bin/open (macOS) as a single
// argument with /dev/null stdio and a short startup error watch.
//
// Must never: read, ask for, or see a password; run a command or open a page
// without the person's explicit action; pass a remote command through a local
// shell instead of ssh; or pass a URL through a shell.
//
// How to test: run go test ./internal/run with made-up ssh, sudo, and xdg-open
// programs placed first in PATH; use internal/run/fake when testing callers.
package run
