package term

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseKey(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  Key
	}{
		{name: "up CSI", input: "\x1b[A", want: KeyUp},
		{name: "up SS3", input: "\x1bOA", want: KeyUp},
		{name: "up k", input: "k", want: KeyUp},
		{name: "up K", input: "K", want: KeyUp},
		{name: "down CSI", input: "\x1b[B", want: KeyDown},
		{name: "down SS3", input: "\x1bOB", want: KeyDown},
		{name: "down j", input: "j", want: KeyDown},
		{name: "down J", input: "J", want: KeyDown},
		{name: "enter CR", input: "\r", want: KeyEnter},
		{name: "enter LF", input: "\n", want: KeyEnter},
		{name: "lone esc", input: "\x1b", want: KeyEsc},
		{name: "ctrl-c", input: "\x03", want: KeyQuit},
		{name: "quit lower", input: "q", want: KeyQuit},
		{name: "quit upper", input: "Q", want: KeyQuit},
		{name: "rerun", input: "r", want: KeyRerun},
		{name: "skip", input: "s", want: KeySkip},
		{name: "edit", input: "e", want: KeyEdit},
		{name: "removed auth key", input: "a", want: KeyNone},
		{name: "removed auth key upper", input: "A", want: KeyNone},
		{name: "empty", input: "", want: KeyNone},
		{name: "two CRs", input: "\r\r", want: KeyNone},
		{name: "two LFs", input: "\n\n", want: KeyNone},
		{name: "CRLF", input: "\r\n", want: KeyNone},
		{name: "pasted text with enter", input: "echo hi\r", want: KeyNone},
		{name: "pasted word", input: "hello", want: KeyNone},
		{name: "half arrow CSI", input: "\x1b[", want: KeyNone},
		{name: "half arrow SS3", input: "\x1bO", want: KeyNone},
		{name: "partial arrow", input: "\x1b[1", want: KeyNone},
		{name: "arrow plus enter", input: "\x1b[A\r", want: KeyNone},
		{name: "unknown single", input: "x", want: KeyNone},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseKey([]byte(tc.input)); got != tc.want {
				t.Fatalf("ParseKey(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestKeyString(t *testing.T) {
	if got := KeyUp.String(); got != "up" {
		t.Fatalf("KeyUp.String() = %q, want %q", got, "up")
	}
	if got := Key(99).String(); got != "unknown" {
		t.Fatalf("Key(99).String() = %q, want %q", got, "unknown")
	}
}

func TestTTYKeyRejectsMultiAndPartialReads(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      Key
		wantDrain bool
	}{
		{name: "two enters CR", input: "\r\r", want: KeyNone, wantDrain: true},
		{name: "two enters LF", input: "\n\n", want: KeyNone, wantDrain: true},
		{name: "short paste with LF", input: "echo\n", want: KeyNone, wantDrain: true},
		{name: "short paste with CR", input: "ls -la\r", want: KeyNone, wantDrain: true},
		{name: "exact 8 bytes plus CR", input: "12345678\r", want: KeyNone, wantDrain: true},
		{name: "5000 bytes plus CR", input: strings.Repeat("a", 5000) + "\r", want: KeyNone, wantDrain: true},
		{name: "pasted text", input: "rm -rf /\n", want: KeyNone, wantDrain: true},
		{name: "half arrow key", input: "\x1b[", want: KeyNone, wantDrain: true},
		{name: "single up arrow", input: "\x1b[A", want: KeyUp, wantDrain: false},
		{name: "single enter", input: "\n", want: KeyEnter, wantDrain: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatalf("os.Pipe: %v", err)
			}
			defer r.Close()

			writeDone := make(chan error, 1)
			go func() {
				_, wErr := w.WriteString(tc.input)
				_ = w.Close()
				writeDone <- wErr
			}()

			var calls [][]string
			tty := New(r, nil)
			tty.runStty = func(args ...string) (string, error) {
				cp := make([]string, len(args))
				copy(cp, args)
				calls = append(calls, cp)
				return "", nil
			}
			got, err := tty.Key()
			if wErr := <-writeDone; wErr != nil {
				t.Fatalf("WriteString: %v", wErr)
			}
			if err != nil {
				t.Fatalf("tty.Key() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("tty.Key() = %v, want %v", got, tc.want)
			}
			if tc.wantDrain {
				if len(calls) != 2 {
					t.Fatalf("drain stty calls = %v, want 2 calls", calls)
				}
				next, nextErr := tty.Key()
				if !errors.Is(nextErr, io.EOF) || next != KeyNone {
					t.Fatalf("second tty.Key() = (%v, %v), want (KeyNone, io.EOF)", next, nextErr)
				}
			} else if len(calls) != 0 {
				t.Fatalf("unexpected stty calls for single key: %v", calls)
			}
		})
	}

	t.Run("EOF", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		_ = w.Close()
		defer r.Close()

		tty := New(r, nil)
		got, err := tty.Key()
		if !errors.Is(err, io.EOF) {
			t.Fatalf("tty.Key() error = %v, want io.EOF", err)
		}
		if got != KeyNone {
			t.Fatalf("tty.Key() = %v, want KeyNone", got)
		}
	})
}

func TestParseSize(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantRows int
		wantCols int
		wantErr  bool
	}{
		{name: "valid", input: "24 80\n", wantRows: 24, wantCols: 80},
		{name: "missing col", input: "24\n", wantErr: true},
		{name: "zero row", input: "0 80\n", wantErr: true},
		{name: "negative col", input: "24 -1\n", wantErr: true},
		{name: "non-numeric", input: "rows cols\n", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rows, cols, err := parseSize(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseSize(%q) expected error, got (%d, %d)", tc.input, rows, cols)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseSize(%q) unexpected error: %v", tc.input, err)
			}
			if rows != tc.wantRows || cols != tc.wantCols {
				t.Fatalf("parseSize(%q) = (%d, %d), want (%d, %d)", tc.input, rows, cols, tc.wantRows, tc.wantCols)
			}
		})
	}
}

func TestTTYDrain(t *testing.T) {
	wantStart := []string{"-icanon", "min", "0", "time", "1"}
	wantRestore := []string{"-icanon", "-echo", "-isig", "min", "1", "time", "0"}

	t.Run("drains input and restores raw mode", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		defer r.Close()
		if _, err := w.WriteString("buffered bytes"); err != nil {
			_ = w.Close()
			t.Fatalf("WriteString: %v", err)
		}
		_ = w.Close()

		var calls [][]string
		tty := New(r, nil)
		tty.runStty = func(args ...string) (string, error) {
			cp := make([]string, len(args))
			copy(cp, args)
			calls = append(calls, cp)
			return "", nil
		}
		if err := tty.Drain(); err != nil {
			t.Fatalf("Drain error = %v", err)
		}
		wantCalls := [][]string{wantStart, wantRestore}
		if !reflect.DeepEqual(calls, wantCalls) {
			t.Fatalf("stty calls = %v, want %v", calls, wantCalls)
		}
		var leftover [1]byte
		if n, err := r.Read(leftover[:]); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("expected drained pipe EOF, got n=%d err=%v", n, err)
		}
	})

	t.Run("returns restore error", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		_ = w.Close()
		defer r.Close()

		restoreBoom := errors.New("restore boom")
		callNum := 0
		tty := New(r, nil)
		tty.runStty = func(args ...string) (string, error) {
			callNum++
			if callNum == 2 {
				return "", restoreBoom
			}
			return "", nil
		}
		err = tty.Drain()
		if !errors.Is(err, restoreBoom) {
			t.Fatalf("Drain error = %v, want wrapping %v", err, restoreBoom)
		}
		if !strings.Contains(err.Error(), "drain restore raw mode") {
			t.Fatalf("Drain error = %q, want context %q", err.Error(), "drain restore raw mode")
		}
	})

	t.Run("returns read error and still restores", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		_ = w.Close()
		_ = r.Close()

		var calls [][]string
		tty := New(r, nil)
		tty.runStty = func(args ...string) (string, error) {
			cp := make([]string, len(args))
			copy(cp, args)
			calls = append(calls, cp)
			return "", nil
		}
		err = tty.Drain()
		if !errors.Is(err, os.ErrClosed) {
			t.Fatalf("Drain error = %v, want wrapping os.ErrClosed", err)
		}
		if !strings.Contains(err.Error(), "drain read") {
			t.Fatalf("Drain error = %q, want context %q", err.Error(), "drain read")
		}
		wantCalls := [][]string{wantStart, wantRestore}
		if !reflect.DeepEqual(calls, wantCalls) {
			t.Fatalf("stty calls = %v, want %v", calls, wantCalls)
		}
	})

	t.Run("joins read error and restore error", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		_ = w.Close()
		_ = r.Close()

		restoreBoom := errors.New("restore boom")
		callNum := 0
		tty := New(r, nil)
		tty.runStty = func(args ...string) (string, error) {
			callNum++
			if callNum == 2 {
				return "", restoreBoom
			}
			return "", nil
		}
		err = tty.Drain()
		if !errors.Is(err, os.ErrClosed) || !errors.Is(err, restoreBoom) {
			t.Fatalf("Drain error = %v, want both os.ErrClosed and %v", err, restoreBoom)
		}
	})
}

func TestHoldInterrupt(t *testing.T) {
	release := HoldInterrupt()
	release()
	release()
}

func TestIsTerminal(t *testing.T) {
	if IsTerminal(nil) {
		t.Fatal("IsTerminal(nil) = true, want false")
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

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("os.Open(%s): %v", os.DevNull, err)
	}
	defer devNull.Close()

	if IsTerminal(devNull) {
		t.Fatalf("IsTerminal(%s) = true, want false", os.DevNull)
	}
}

func TestTTYEdit(t *testing.T) {
	newPipePair := func(t *testing.T, input string) (*TTY, func()) {
		t.Helper()
		inR, inW, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe(in): %v", err)
		}
		outR, outW, err := os.Pipe()
		if err != nil {
			_ = inR.Close()
			_ = inW.Close()
			t.Fatalf("os.Pipe(out): %v", err)
		}
		if input != "" {
			if _, err := inW.WriteString(input); err != nil {
				_ = inR.Close()
				_ = inW.Close()
				_ = outR.Close()
				_ = outW.Close()
				t.Fatalf("WriteString: %v", err)
			}
		}
		_ = inW.Close()
		outDone := make(chan struct{})
		go func() {
			defer close(outDone)
			_, _ = io.Copy(io.Discard, outR)
		}()
		cleanup := func() {
			_ = inR.Close()
			_ = outW.Close()
			<-outDone
			_ = outR.Close()
		}
		return New(inR, outW), cleanup
	}

	t.Run("returns edited text", func(t *testing.T) {
		tty, cleanup := newPipePair(t, "echo updated\n")
		defer cleanup()

		got, err := tty.Edit("cmd> ", "echo original")
		if err != nil {
			t.Fatalf("Edit error = %v", err)
		}
		if got != "echo updated" {
			t.Fatalf("Edit = %q, want %q", got, "echo updated")
		}
	})

	t.Run("empty line keeps old text", func(t *testing.T) {
		tty, cleanup := newPipePair(t, "\n")
		defer cleanup()

		got, err := tty.Edit("cmd> ", "echo original")
		if err != nil {
			t.Fatalf("Edit error = %v", err)
		}
		if got != "echo original" {
			t.Fatalf("Edit = %q, want %q", got, "echo original")
		}
	})

	t.Run("EOF keeps old text and does not evaluate shell syntax", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "ran")
		original := "$(touch " + marker + ")"

		tty, cleanup := newPipePair(t, "")
		defer cleanup()

		got, err := tty.Edit("$(touch "+marker+")> ", original)
		if err != nil {
			t.Fatalf("Edit error = %v", err)
		}
		if got != original {
			t.Fatalf("Edit = %q, want %q", got, original)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("shell metacharacter was evaluated: marker stat err = %v", err)
		}
	})
}
