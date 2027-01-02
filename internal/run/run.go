package run

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"sudoify/internal/core"
	"sudoify/internal/term"
)

const defaultOpenWatch = 2 * time.Second

// Runner executes one approved command, opens an approved web page, and
// manages sudo credentials.
//
// Contract:
//   - Run executes /bin/bash -p -c CMD locally, or ssh -t HOST -- CMD when host
//     is non-empty, attached to the real terminal.
//   - Open starts xdg-open (Linux) or /usr/bin/open (macOS) with rawURL as one
//     argument, never through a shell, in its own session with stdin, stdout,
//     and stderr on /dev/null, without waiting for it to finish.
//   - Auth runs sudo -v.
//   - Deauth runs sudo -k.
//   - Exec.Run and Exec.Auth hold SIGINT with term.HoldInterrupt so Ctrl-C
//     ends the child command instead of sudoify and Deauth still runs at the
//     end.
//   - sudoify never reads, asks for, or sees a password.
type Runner interface {
	// Run executes item on the local machine when host is empty, or over ssh
	// when host is non-empty.
	Run(ctx context.Context, item core.Item, host string) error
	// Open launches the platform opener for rawURL detached from the terminal.
	// If starting fails immediately, it returns (nil, err). Otherwise it
	// returns a channel that receives one error if the opener exits non-zero
	// within the watch window (2 seconds by default), and is then closed.
	Open(rawURL string) (<-chan error, error)
	// Auth refreshes sudo credentials via sudo -v.
	Auth(ctx context.Context) error
	// Deauth drops cached sudo credentials via sudo -k.
	Deauth(ctx context.Context) error
}

// Exec implements Runner using local subprocesses connected to the real
// terminal streams.
type Exec struct {
	// In is attached to subprocess stdin.
	In io.Reader
	// Out is attached to subprocess stdout.
	Out io.Writer
	// Err is attached to subprocess stderr.
	Err io.Writer
	// OpenWatch overrides how long Open watches the opener for an early
	// non-zero exit. When zero or negative, 2 seconds is used.
	OpenWatch time.Duration
}

var _ Runner = (*Exec)(nil)

// Run executes item as /bin/bash -p -c CMD locally, or ssh -t HOST -- CMD when
// host is non-empty, attached to the real terminal. It holds SIGINT with
// term.HoldInterrupt so Ctrl-C ends the command instead of sudoify and Deauth
// still runs at the end.
func (e *Exec) Run(ctx context.Context, item core.Item, host string) error {
	release := term.HoldInterrupt()
	defer release()

	var cmd *exec.Cmd
	if host == "" {
		cmd = exec.CommandContext(ctx, "/bin/bash", "-p", "-c", item.Do)
	} else {
		cmd = exec.CommandContext(ctx, "ssh", "-t", host, "--", item.Do)
	}
	cmd.Stdin = e.In
	cmd.Stdout = e.Out
	cmd.Stderr = e.Err

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run command: %w", err)
	}
	return nil
}

// Open starts the platform opener with rawURL as one argument (never through a
// shell), in its own session, with stdin, stdout, and stderr connected to
// /dev/null. It never waits for the opener to finish. If starting fails
// immediately, Open returns (nil, err). Otherwise it returns a channel that
// receives one error if the opener exits with an error within OpenWatch (2
// seconds by default), and closes when done.
func (e *Exec) Open(rawURL string) (<-chan error, error) {
	devNullIn, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	defer func() { _ = devNullIn.Close() }()

	devNullOut, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	defer func() { _ = devNullOut.Close() }()

	cmd := openerCmd(rawURL)
	cmd.Stdin = devNullIn
	cmd.Stdout = devNullOut
	cmd.Stderr = devNullOut
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("open page: %w", err)
	}

	watch := e.OpenWatch
	if watch <= 0 {
		watch = defaultOpenWatch
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	errCh := make(chan error, 1)
	go func() {
		defer close(errCh)
		timer := time.NewTimer(watch)
		defer timer.Stop()
		select {
		case waitErr := <-waitCh:
			if waitErr != nil {
				errCh <- fmt.Errorf("open page: %w", waitErr)
			}
		case <-timer.C:
		}
	}()

	return errCh, nil
}

// Auth runs sudo -v so the machine's own sudo handles prompting. It holds
// SIGINT with term.HoldInterrupt so Ctrl-C ends sudo instead of sudoify and
// Deauth still runs at the end.
func (e *Exec) Auth(ctx context.Context) error {
	release := term.HoldInterrupt()
	defer release()

	cmd := exec.CommandContext(ctx, "sudo", "-v")
	cmd.Stdin = e.In
	cmd.Stdout = e.Out
	cmd.Stderr = e.Err

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sudo auth: %w", err)
	}
	return nil
}

// Deauth runs sudo -k to drop cached credentials.
func (e *Exec) Deauth(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "sudo", "-k")
	cmd.Stdin = e.In
	cmd.Stdout = e.Out
	cmd.Stderr = e.Err

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sudo deauth: %w", err)
	}
	return nil
}
