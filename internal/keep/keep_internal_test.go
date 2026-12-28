package keep

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"sudoify/internal/core"
)

func TestExpiryWithClock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keep")
	nowTime := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return nowTime }

	oldList := core.List{
		Title: "eight-days-old",
		From:  "/srv/app",
		Made:  nowTime.Add(-8 * 24 * time.Hour),
		Items: []core.Item{{Do: "echo old"}},
	}
	freshList := core.List{
		Title: "six-days-old",
		From:  "/srv/app",
		Made:  nowTime.Add(-6 * 24 * time.Hour),
		Items: []core.Item{{Do: "echo fresh"}},
	}

	if err := save(dir, oldList, clock); err != nil {
		t.Fatalf("save old: %v", err)
	}
	if err := save(dir, freshList, clock); err != nil {
		t.Fatalf("save fresh: %v", err)
	}

	n, err := count(dir, clock)
	if err != nil {
		t.Fatalf("count error = %v", err)
	}
	if n != 1 {
		t.Fatalf("count = %d, want 1", n)
	}
	entriesBefore, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir before: %v", err)
	}
	if len(entriesBefore) != 2 {
		t.Fatalf("count must delete nothing: got %d files, want 2", len(entriesBefore))
	}

	got, more, ok, err := next(dir, clock)
	if err != nil {
		t.Fatalf("next error = %v", err)
	}
	if !ok || more != 0 || got.Title != freshList.Title {
		t.Fatalf("next = (%q, %d, %v), want (%q, 0, true)", got.Title, more, ok, freshList.Title)
	}
	entriesAfter, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir after: %v", err)
	}
	if len(entriesAfter) != 0 {
		t.Fatalf("expected empty dir after deleting expired and returning fresh, got %d", len(entriesAfter))
	}

	t.Run("expired Made field without timestamp filename", func(t *testing.T) {
		dir2 := filepath.Join(t.TempDir(), "keep")
		if err := os.Mkdir(dir2, 0o700); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		raw := `{"title":"sneaky-old","items":[{"do":"echo old"}],"made":"2026-12-18T12:00:00Z"}`
		if err := os.WriteFile(filepath.Join(dir2, "custom.json"), []byte(raw), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if c, err := count(dir2, clock); err != nil || c != 0 {
			t.Fatalf("count = (%d, %v), want (0, nil)", c, err)
		}
		got, more, ok, err := next(dir2, clock)
		if err != nil || ok || more != 0 {
			t.Fatalf("next = (%+v, %d, %v, %v), want empty", got, more, ok, err)
		}
		entries, err := os.ReadDir(dir2)
		if err != nil || len(entries) != 0 {
			t.Fatalf("expected expired file deleted, entries=%v err=%v", entries, err)
		}
	})
}

func TestNextDeleteFailureReturnsNoList(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keep")
	nowTime := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return nowTime }

	want := core.List{
		Title: "keep-me",
		From:  "/srv/app",
		Made:  nowTime,
		Items: []core.Item{{Do: "echo stay"}},
	}
	if err := save(dir, want, clock); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, more, ok, err := nextWith(dir, clock, func(string) error {
		return os.ErrPermission
	})
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("nextWith error = %v, want wrapping %v", err, os.ErrPermission)
	}
	if ok || more != 0 || !reflect.DeepEqual(got, core.List{}) {
		t.Fatalf("nextWith returned (%+v, %d, %v), want zero values on delete failure", got, more, ok)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected file to remain on disk, entries=%v err=%v", entries, err)
	}
}

func TestCheckDirStatWrongOwner(t *testing.T) {
	err := checkDirStat("/tmp/example", os.ModeDir|0o700, 1001, 1000)
	if err == nil {
		t.Fatal("expected error when directory uid does not match current user")
	}
}
