package run

import (
	"context"
	"fmt"
	"io"
	"os/exec"

	"sudoify/internal/core"
	"sudoify/internal/term"
)

// Runner executes one approved command and manages sudo credentials.
//
// Contract:
//   - Run executes /bin/bash -p -c CMD locally, or ssh -t HOST -- CMD when host
//     is non-empty, attached to the real terminal.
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
