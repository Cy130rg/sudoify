//go:build linux

package tellai

import (
	"bytes"
	"fmt"
	"io"
	"os"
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

func startDrain(master *os.File) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(io.Discard, master)
	}()
	return done
}

func TestOfferAfterWaitAnswers(t *testing.T) {
	t.Cleanup(func() { afterDiscard = nil })

	cases := []struct {
		name        string
		preType     string
		afterInput  string
		closeMaster bool
		wantYes     bool
	}{
		{name: "enter CR", preType: "n\r", afterInput: "\r", wantYes: true},
		{name: "enter LF", preType: "n\r", afterInput: "\n", wantYes: true},
		{name: "lowercase y", preType: "n\r", afterInput: "y\r", wantYes: true},
		{name: "uppercase Y", preType: "n\r", afterInput: "Y\r", wantYes: true},
		{name: "yes", preType: "n\r", afterInput: "yes\r", wantYes: true},
		{name: "n", preType: "\r", afterInput: "n\r", wantYes: false},
		{name: "x", preType: "\r", afterInput: "x\r", wantYes: false},
		{name: "eof ctrl-d", preType: "\r", afterInput: "\x04", wantYes: false},
		{name: "eof closed master", preType: "\r", closeMaster: true, wantYes: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openPTY(t)
			drainDone := startDrain(master)
			t.Cleanup(func() {
				_ = slave.Close()
				_ = master.Close()
				<-drainDone
			})

			home := t.TempDir()
			claudeFile := filepath.Join(home, ".claude", "CLAUDE.md")
			mustMkdirAll(t, filepath.Dir(claudeFile))

			if _, err := master.Write([]byte(tc.preType)); err != nil {
				t.Fatalf("Write preType %q: %v", tc.preType, err)
			}

			var out, errOut bytes.Buffer
			hookCalled := false
			afterDiscard = func() {
				hookCalled = true
				if !strings.Contains(out.String(), "Add it? [Y/n] ") {
					t.Errorf("afterDiscard ran before prompt was printed: out=%q", out.String())
				}
				if tc.closeMaster {
					_ = master.Close()
					return
				}
				if _, err := master.Write([]byte(tc.afterInput)); err != nil {
					t.Errorf("Write afterInput %q: %v", tc.afterInput, err)
				}
			}

			start := time.Now()
			ok := Offer(home, "", slave, &out, &errOut)
			elapsed := time.Since(start)

			if !hookCalled {
				t.Fatal("afterDiscard hook was not called")
			}
			if elapsed < 450*time.Millisecond {
				t.Fatalf("Offer returned too quickly: %v, want >= 450ms", elapsed)
			}
			if !ok || errOut.Len() != 0 {
				t.Fatalf("Offer ok=%v errOut=%q", ok, errOut.String())
			}

			if tc.wantYes {
				if !strings.Contains(out.String(), `Added to "`+claudeFile+`".`) {
					t.Fatalf("want Added line, out=%q", out.String())
				}
				got, err := os.ReadFile(claudeFile)
				if err != nil {
					t.Fatalf("ReadFile(%s): %v", claudeFile, err)
				}
				if !strings.Contains(string(got), "When a step needs `sudo`") {
					t.Fatalf("file missing note: %q", string(got))
				}
			} else {
				if !strings.Contains(out.String(), "Nothing was added.") {
					t.Fatalf("want Nothing was added., out=%q", out.String())
				}
				if _, err := os.Stat(claudeFile); !os.IsNotExist(err) {
					t.Fatalf("file should not exist, err=%v", err)
				}
			}
		})
	}
}
