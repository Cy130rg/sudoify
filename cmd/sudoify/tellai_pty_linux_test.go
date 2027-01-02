//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBuiltBinaryOfferIgnoresEarlyEnters(t *testing.T) {
	bin := buildSudoifyBinary(t)
	home := t.TempDir()
	claudeFile := filepath.Join(home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(claudeFile), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	master, slave := openSizedPTY(t, 24, 80)

	// Enter #1 is already typed before the program starts.
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter 1: %v", err)
	}

	cmd := exec.Command(bin)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.Env = []string{
		"HOME=" + home,
		"PATH=" + os.Getenv("PATH"),
		"TERM=xterm-256color",
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("cmd.Start: %v", err)
	}
	_ = slave.Close()

	reader := &ptyReader{}
	readDone := reader.start(master)

	waitDone := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(waitDone)
	}()

	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-waitDone
		<-readDone
	})

	reader.waitFor(t, "Add it? [Y/n] ", 10*time.Second)

	// Enter #2 comes 0.2 s after the question is on the screen.
	time.Sleep(200 * time.Millisecond)
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter 2: %v", err)
	}

	// Two seconds later the program must still wait and CLAUDE.md must not exist.
	select {
	case <-waitDone:
		t.Fatalf("program exited early (err=%v); output:\n%s", waitErr, reader.text())
	case <-time.After(2 * time.Second):
	}

	if _, err := os.Stat(claudeFile); !os.IsNotExist(err) {
		t.Fatalf("instructions file changed before third Enter: err=%v", err)
	}
	earlyOut := reader.text()
	for _, forbidden := range []string{"Added to", "Nothing was added."} {
		if strings.Contains(earlyOut, forbidden) {
			t.Fatalf("program answered early (%q):\n%s", forbidden, earlyOut)
		}
	}

	// Enter #3 after the wait must be accepted and add the lines.
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter 3: %v", err)
	}

	select {
	case <-waitDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for program to exit after third Enter; output:\n%s", reader.text())
	}
	if waitErr != nil {
		t.Fatalf("sudoify exited with error: %v\noutput:\n%s", waitErr, reader.text())
	}

	got, err := os.ReadFile(claudeFile)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", claudeFile, err)
	}
	if !strings.Contains(string(got), "When a step needs `sudo`") {
		t.Fatalf("instructions file missing sudoify note: %q", string(got))
	}
	if !strings.Contains(reader.text(), "Added to") {
		t.Fatalf("PTY output missing Added to:\n%s", reader.text())
	}
}
