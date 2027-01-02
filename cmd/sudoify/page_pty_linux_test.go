//go:build linux

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

type winsize struct {
	row    uint16
	col    uint16
	xpixel uint16
	ypixel uint16
}

func openSizedPTY(t *testing.T, rows, cols uint16) (master, slave *os.File) {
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
	ws := winsize{row: rows, col: cols}
	if err := raw.Control(func(fd uintptr) {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCSPTLCK), uintptr(unsafe.Pointer(&unlock))); errno != 0 {
			ioctlErr = fmt.Errorf("TIOCSPTLCK: %w", errno)
			return
		}
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCGPTN), uintptr(unsafe.Pointer(&ptn))); errno != 0 {
			ioctlErr = fmt.Errorf("TIOCGPTN: %w", errno)
			return
		}
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCSWINSZ), uintptr(unsafe.Pointer(&ws))); errno != 0 {
			ioctlErr = fmt.Errorf("TIOCSWINSZ: %w", errno)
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

func buildSudoifyBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "sudoify")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	return bin
}

type ptyReader struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (p *ptyReader) start(master *os.File) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		var tmp [4096]byte
		for {
			n, err := master.Read(tmp[:])
			if n > 0 {
				p.mu.Lock()
				p.buf.Write(tmp[:n])
				p.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	return done
}

func (p *ptyReader) text() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.String()
}

func (p *ptyReader) waitFor(t *testing.T, substr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(p.text(), substr) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for %q in PTY output:\n%s", timeout, substr, p.text())
}

// pressEnterUntil presses Enter and waits for seen. The program measures its 1s
// Enter guard from a moment after the screen was drawn, so on a busy machine
// the first Enter can fall inside the guard and be dropped; then it presses again.
func pressEnterUntil(t *testing.T, master *os.File, reader *ptyReader, what string, seen func() bool) {
	t.Helper()
	for range 6 {
		if _, err := master.Write([]byte("\r")); err != nil {
			t.Fatalf("Write Enter for %q: %v", what, err)
		}
		for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); {
			if seen() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	t.Fatalf("six Enters without %q in PTY output:\n%s", what, reader.text())
}

func pressEnterFor(t *testing.T, master *os.File, reader *ptyReader, want string) {
	t.Helper()
	pressEnterUntil(t, master, reader, want, func() bool { return strings.Contains(reader.text(), want) })
}

func writeOpener(t *testing.T, dir, body string) {
	t.Helper()
	p := filepath.Join(dir, "xdg-open")
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatalf("WriteFile(%s): %v", p, err)
	}
}

func startOnPTY(t *testing.T, bin string, binDir string, args ...string) (*os.File, *exec.Cmd, *ptyReader, <-chan struct{}) {
	t.Helper()
	master, slave := openSizedPTY(t, 24, 80)
	cmd := exec.Command(bin, args...)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.Env = append(os.Environ(), "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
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
	done := reader.start(master)
	return master, cmd, reader, done
}

func TestBuiltBinaryPageOpenerDetachedAndArgPreserved(t *testing.T) {
	bin := buildSudoifyBinary(t)
	binDir := t.TempDir()
	tmp := t.TempDir()
	pidFile := filepath.Join(tmp, "opener.pid")
	argcFile := filepath.Join(tmp, "opener.argc")
	arg1File := filepath.Join(tmp, "opener.arg1")
	idMarker := filepath.Join(tmp, "id.ran")
	step2Marker := filepath.Join(tmp, "step2.ran")

	writeOpener(t, binDir, "#!/bin/sh\n"+
		"echo $$ > '"+pidFile+"'\n"+
		"printf '%s' \"$#\" > '"+argcFile+"'\n"+
		"printf '%s' \"$1\" > '"+arg1File+"'\n"+
		"echo NOISY_OPENER_STDOUT\n"+
		"echo NOISY_OPENER_STDERR >&2\n"+
		"exec sleep 60\n")
	idPath := filepath.Join(binDir, "id")
	if err := os.WriteFile(idPath, []byte("#!/bin/sh\necho RAN > '"+idMarker+"'\n"), 0o755); err != nil {
		t.Fatalf("WriteFile id: %v", err)
	}

	rawURL := "https://x.example/$(id)&a;b"
	master, cmd, reader, readDone := startOnPTY(t, bin, binDir,
		"--title", "Demo",
		"--page", rawURL,
		"--why", "check settings",
		"--step", "Click first",
		"--step", "Check result",
		"--do", "echo RAN > '"+step2Marker+"'",
		"--why", "next step",
	)
	t.Cleanup(func() {
		if data, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-readDone
	})

	reader.waitFor(t, "Enter open page", 10*time.Second)
	time.Sleep(1100 * time.Millisecond)

	// Directions must appear right away while the 60s opener still runs.
	pressEnterFor(t, master, reader, "Sent to your browser. Nothing there? Open the address above yourself.")
	reader.waitFor(t, ">   1. Click first", 10*time.Second)
	// Wait past the 1s Enter guard after the page directions screen is drawn.
	time.Sleep(1100 * time.Millisecond)

	// Tick direction 1 and direction 2 to reach Screen 4 (no wait between directions).
	pressEnterFor(t, master, reader, "✓ 1. Click first")
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter tick 2: %v", err)
	}
	reader.waitFor(t, ">   2. echo RAN", 10*time.Second)
	// Wait past the 1s Enter guard after returning to the list.
	time.Sleep(1100 * time.Millisecond)

	// Run step 2 while the opener is still running.
	pressEnterFor(t, master, reader, "Press Enter to continue...")
	time.Sleep(200 * time.Millisecond)
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter finish: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("sudoify exited with error: %v\noutput:\n%s", err, reader.text())
	}

	out := reader.text()
	for _, forbidden := range []string{"NOISY_OPENER_STDOUT", "NOISY_OPENER_STDERR"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("opener output %q leaked onto terminal:\n%s", forbidden, out)
		}
	}

	gotStep2, err := os.ReadFile(step2Marker)
	if err != nil || strings.TrimSpace(string(gotStep2)) != "RAN" {
		t.Fatalf("step 2 marker = (%q, %v), want RAN", string(gotStep2), err)
	}

	pidData, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("ReadFile pidFile: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidData)))
	if err != nil {
		t.Fatalf("bad pid %q: %v", string(pidData), err)
	}
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("opener pid %d is no longer running after step 2: %v", pid, err)
	}

	argc, err := os.ReadFile(argcFile)
	if err != nil || string(argc) != "1" {
		t.Fatalf("opener argc = (%q, %v), want %q", string(argc), err, "1")
	}
	arg1, err := os.ReadFile(arg1File)
	if err != nil || string(arg1) != rawURL {
		t.Fatalf("opener arg1 = (%q, %v), want %q", string(arg1), err, rawURL)
	}
	if _, err := os.Stat(idMarker); !os.IsNotExist(err) {
		t.Fatalf("$(id) executed unexpectedly: %v", err)
	}
}

func TestBuiltBinaryDoubleEnterDoesNotTickStep1(t *testing.T) {
	bin := buildSudoifyBinary(t)
	binDir := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	writeOpener(t, binDir, "#!/bin/sh\necho 1 > '"+started+"'\nexit 0\n")

	master, cmd, reader, readDone := startOnPTY(t, bin, binDir,
		"--title", "DoubleEnter",
		"--page", "https://example.com/settings",
		"--why", "test drain",
		"--step", "Click first",
		"--step", "Check result",
	)
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-readDone
	})

	reader.waitFor(t, "Enter open page", 10*time.Second)
	time.Sleep(1100 * time.Millisecond)

	// Wait until opener started so Enter 1 is already consumed and Enter 2
	// lands while Screen 2 is being drawn/drained.
	pressEnterUntil(t, master, reader, "the started opener", func() bool {
		_, err := os.Stat(started)
		return err == nil
	})
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter 2: %v", err)
	}

	reader.waitFor(t, "Sent to your browser.", 10*time.Second)
	time.Sleep(250 * time.Millisecond)

	out := reader.text()
	if strings.Contains(out, "✓ 1. Click first") {
		t.Fatalf("double Enter ticked direction 1:\n%s", out)
	}
	if !strings.Contains(out, ">   1. Click first") {
		t.Fatalf("missing direction 1 cursor:\n%s", out)
	}

	if _, err := master.Write([]byte("q")); err != nil {
		t.Fatalf("Write q: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("sudoify exited with error: %v", err)
	}
}

func TestBuiltBinaryFailingOpenerShowsScreen5(t *testing.T) {
	bin := buildSudoifyBinary(t)
	binDir := t.TempDir()
	writeOpener(t, binDir, "#!/bin/sh\nsleep 0.1\nexit 1\n")

	master, cmd, reader, readDone := startOnPTY(t, bin, binDir,
		"--title", "FailOpen",
		"--page", "https://example.com/settings",
		"--why", "test error watch",
		"--step", "Click first",
		"--step", "Check result",
	)
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-readDone
	})

	reader.waitFor(t, "Enter open page", 10*time.Second)
	time.Sleep(1100 * time.Millisecond)

	pressEnterFor(t, master, reader, "The browser didn't start. Open the address above yourself.")

	if _, err := master.Write([]byte("q")); err != nil {
		t.Fatalf("Write q: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("sudoify exited with error: %v", err)
	}
}

func TestBuiltBinaryDoubleEnterOnLastDirectionDoesNotRunNextCommand(t *testing.T) {
	bin := buildSudoifyBinary(t)
	binDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "next.ran")
	writeOpener(t, binDir, "#!/bin/sh\nexit 0\n")

	master, cmd, reader, readDone := startOnPTY(t, bin, binDir,
		"--title", "LastDirDoubleEnter",
		"--page", "https://example.com/settings",
		"--why", "check settings",
		"--step", "Click first",
		"--step", "Check result",
		"--do", "echo RAN > '"+marker+"'",
		"--why", "should not run",
	)
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-readDone
	})

	reader.waitFor(t, "Enter open page", 10*time.Second)
	time.Sleep(1100 * time.Millisecond)

	pressEnterFor(t, master, reader, ">   1. Click first")
	time.Sleep(1100 * time.Millisecond)

	pressEnterFor(t, master, reader, "Enter all done")

	// Double Enter 200 ms apart on the last direction must not run step 2.
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter last dir: %v", err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := master.Write([]byte("\r")); err != nil {
		t.Fatalf("Write Enter too soon: %v", err)
	}

	reader.waitFor(t, ">   2. echo RAN", 10*time.Second)
	time.Sleep(300 * time.Millisecond)

	if _, err := master.Write([]byte("q")); err != nil {
		t.Fatalf("Write q: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("sudoify exited with error: %v\noutput:\n%s", err, reader.text())
	}

	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("next command ran after 200 ms double Enter on last direction: %v", err)
	}
	out := reader.text()
	for _, forbidden := range []string{"$ echo RAN", "✓ ok"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("PTY output shows next command ran (%q):\n%s", forbidden, out)
		}
	}
}
