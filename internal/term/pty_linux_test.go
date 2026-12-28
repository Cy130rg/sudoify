//go:build linux

package term

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}

	raw, err := m.SyscallConn()
	if err != nil {
		_ = m.Close()
		t.Fatalf("SyscallConn: %v", err)
	}

	var unlock int32
	var ptn uint32
	var ioctlErr error
	if err := raw.Control(func(fd uintptr) {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCSPTLCK), uintptr(unsafe.Pointer(&unlock))); errno != 0 {
			ioctlErr = fmt.Errorf("TIOCSPTLCK: %w", errno)
			return
		}
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCGPTN), uintptr(unsafe.Pointer(&ptn))); errno != 0 {
			ioctlErr = fmt.Errorf("TIOCGPTN: %w", errno)
		}
	}); err != nil {
		_ = m.Close()
		t.Fatalf("raw.Control: %v", err)
	}
	if ioctlErr != nil {
		_ = m.Close()
		t.Fatalf("pty ioctl: %v", ioctlErr)
	}

	slavePath := fmt.Sprintf("/dev/pts/%d", ptn)
	s, err := os.OpenFile(slavePath, os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = m.Close()
		t.Fatalf("open %s: %v", slavePath, err)
	}

	t.Cleanup(func() {
		_ = s.Close()
		_ = m.Close()
	})
	return m, s
}

func TestIsTerminalPTY(t *testing.T) {
	_, slave := openPTY(t)
	if !IsTerminal(slave) {
		t.Fatal("IsTerminal(pty slave) = false, want true")
	}

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	defer devNull.Close()
	if IsTerminal(devNull) {
		t.Fatalf("IsTerminal(%s) = true, want false", os.DevNull)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()
	if IsTerminal(r) {
		t.Fatal("IsTerminal(pipe) = true, want false")
	}
}

func TestTTYKeyPTYRejectsPastedEnter(t *testing.T) {
	master, slave := openPTY(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(io.Discard, master)
	}()
	t.Cleanup(func() {
		_ = slave.Close()
		_ = master.Close()
		<-done
	})

	tty := New(slave, slave)
	restore, err := tty.Raw()
	defer restore()
	if err != nil {
		t.Fatalf("tty.Raw() error = %v", err)
	}

	pasteCases := []struct {
		name  string
		input string
	}{
		{name: "8 bytes plus CR", input: "12345678\r"},
		{name: "5000 bytes plus CR", input: strings.Repeat("a", 5000) + "\r"},
		{name: "two CRs", input: "\r\r"},
		{name: "short paste with LF", input: "echo\n"},
		{name: "half arrow", input: "\x1b["},
	}

	for _, tc := range pasteCases {
		t.Run(tc.name, func(t *testing.T) {
			writeErr := make(chan error, 1)
			go func() {
				_, wErr := master.Write([]byte(tc.input))
				writeErr <- wErr
			}()

			got, err := tty.Key()
			if err != nil {
				t.Fatalf("tty.Key() error = %v", err)
			}
			if got != KeyNone {
				t.Fatalf("tty.Key() = %v, want KeyNone", got)
			}
			if wErr := <-writeErr; wErr != nil {
				t.Fatalf("master.Write error = %v", wErr)
			}

			if _, err := master.Write([]byte("q")); err != nil {
				t.Fatalf("master.Write(q) error = %v", err)
			}
			after, err := tty.Key()
			if err != nil {
				t.Fatalf("follow-up tty.Key() error = %v", err)
			}
			if after != KeyQuit {
				t.Fatalf("follow-up tty.Key() = %v, want KeyQuit (no leaked Enter)", after)
			}
		})
	}

	singleCases := []struct {
		name  string
		input string
		want  Key
	}{
		{name: "up arrow", input: "\x1b[A", want: KeyUp},
		{name: "enter CR", input: "\r", want: KeyEnter},
	}
	for _, tc := range singleCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := master.Write([]byte(tc.input)); err != nil {
				t.Fatalf("master.Write error = %v", err)
			}
			got, err := tty.Key()
			if err != nil {
				t.Fatalf("tty.Key() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("tty.Key() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHelperTTYEditPTYCtrlC(t *testing.T) {
	if os.Getenv("SUDOIFY_TEST_PTY_EDIT_CTRLC") != "1" {
		return
	}
	resultFile := os.Getenv("SUDOIFY_TEST_RESULT_FILE")
	tty := New(os.Stdin, os.Stdout)
	got, err := tty.Edit("cmd> ", "echo original")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Edit error: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile(resultFile, []byte(got), 0o600); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "WriteFile error: %v\n", err)
		os.Exit(3)
	}
	os.Exit(0)
}

func TestTTYEditPTYCtrlCKeepsOldText(t *testing.T) {
	master, slave := openPTY(t)
	resultFile := filepath.Join(t.TempDir(), "result.txt")

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperTTYEditPTYCtrlC$")
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.Env = append(os.Environ(),
		"SUDOIFY_TEST_PTY_EDIT_CTRLC=1",
		"SUDOIFY_TEST_RESULT_FILE="+resultFile,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("cmd.Start() error = %v", err)
	}
	_ = slave.Close()

	promptSeen := make(chan struct{})
	go func() {
		var buf bytes.Buffer
		var tmp [256]byte
		seen := false
		for {
			n, err := master.Read(tmp[:])
			if n > 0 && !seen {
				buf.Write(tmp[:n])
				if bytes.Contains(buf.Bytes(), []byte("cmd> ")) {
					seen = true
					close(promptSeen)
				}
			}
			if err != nil {
				return
			}
		}
	}()

	select {
	case <-promptSeen:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("timed out waiting for bash edit prompt")
	}

	if _, err := master.Write([]byte{0x03}); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("master.Write(Ctrl-C) error = %v", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("helper exited with error after Ctrl-C: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-waitDone
		t.Fatal("timed out waiting for helper to exit after Ctrl-C")
	}

	data, err := os.ReadFile(resultFile)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", resultFile, err)
	}
	if string(data) != "echo original" {
		t.Fatalf("Edit result after Ctrl-C = %q, want %q", string(data), "echo original")
	}
}
