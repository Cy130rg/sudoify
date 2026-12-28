package fake_test

import (
	"errors"
	"io"
	"testing"

	"sudoify/internal/term"
	"sudoify/internal/term/fake"
)

func TestTerminal(t *testing.T) {
	ft := fake.New(24, 80, term.KeyDown, term.KeyEnter)
	ft.Edits = []string{"changed", ""}

	if _, err := io.WriteString(ft, "hello"); err != nil {
		t.Fatalf("Write error = %v", err)
	}
	if got := ft.String(); got != "hello" {
		t.Fatalf("String() = %q, want %q", got, "hello")
	}

	rows, cols, err := ft.Size()
	if err != nil || rows != 24 || cols != 80 {
		t.Fatalf("Size() = (%d, %d, %v), want (24, 80, nil)", rows, cols, err)
	}

	restore, err := ft.Raw()
	if err != nil {
		t.Fatalf("Raw() error = %v", err)
	}
	restore()
	restore()
	if ft.RawCalls != 1 || ft.Restores != 1 {
		t.Fatalf("RawCalls=%d Restores=%d, want 1 and 1", ft.RawCalls, ft.Restores)
	}

	k, err := ft.Key()
	if err != nil || k != term.KeyDown {
		t.Fatalf("Key() = (%v, %v), want (down, nil)", k, err)
	}
	k, err = ft.Key()
	if err != nil || k != term.KeyEnter {
		t.Fatalf("Key() = (%v, %v), want (enter, nil)", k, err)
	}
	k, err = ft.Key()
	if !errors.Is(err, io.EOF) || k != term.KeyNone {
		t.Fatalf("Key() = (%v, %v), want (none, io.EOF)", k, err)
	}

	if err := ft.Drain(); err != nil {
		t.Fatalf("Drain() error = %v", err)
	}
	if ft.DrainCalls != 1 {
		t.Fatalf("DrainCalls = %d, want 1", ft.DrainCalls)
	}

	got, err := ft.Edit("p> ", "orig")
	if err != nil || got != "changed" {
		t.Fatalf("Edit() = (%q, %v), want (changed, nil)", got, err)
	}
	got, err = ft.Edit("p> ", "orig")
	if err != nil || got != "orig" {
		t.Fatalf("Edit() empty = (%q, %v), want (orig, nil)", got, err)
	}
	got, err = ft.Edit("p> ", "orig")
	if err != nil || got != "orig" {
		t.Fatalf("Edit() exhausted = (%q, %v), want (orig, nil)", got, err)
	}
}
