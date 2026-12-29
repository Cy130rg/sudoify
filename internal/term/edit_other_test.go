//go:build !darwin

package term

// On macOS the editor is zsh's, which needs a terminal, not a pipe.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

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
