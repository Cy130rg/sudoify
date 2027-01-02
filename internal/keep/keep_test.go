package keep_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"sudoify/internal/core"
	"sudoify/internal/keep"
)

func TestDir(t *testing.T) {
	t.Run("uses absolute XDG_STATE_HOME", func(t *testing.T) {
		got, err := keep.Dir(func(k string) string {
			if k == "XDG_STATE_HOME" {
				return "/tmp/state"
			}
			return ""
		}, "/tmp/home")
		if err != nil {
			t.Fatalf("Dir error = %v", err)
		}
		want := filepath.Join("/tmp/state", "sudoify")
		if got != want {
			t.Fatalf("Dir = %q, want %q", got, want)
		}
	})

	t.Run("falls back to home when unset", func(t *testing.T) {
		got, err := keep.Dir(func(string) string { return "" }, "/tmp/home")
		if err != nil {
			t.Fatalf("Dir error = %v", err)
		}
		want := filepath.Join("/tmp/home", ".local", "state", "sudoify")
		if got != want {
			t.Fatalf("Dir = %q, want %q", got, want)
		}
	})

	for _, rel := range []string{"rel/state", "./state", "../state"} {
		t.Run("ignores relative XDG_STATE_HOME "+rel, func(t *testing.T) {
			got, err := keep.Dir(func(k string) string {
				if k == "XDG_STATE_HOME" {
					return rel
				}
				return ""
			}, "/tmp/home")
			if err != nil {
				t.Fatalf("Dir error = %v", err)
			}
			want := filepath.Join("/tmp/home", ".local", "state", "sudoify")
			if got != want {
				t.Fatalf("Dir = %q, want %q", got, want)
			}
		})
	}

	t.Run("relative XDG_STATE_HOME with empty home fails", func(t *testing.T) {
		if _, err := keep.Dir(func(k string) string {
			if k == "XDG_STATE_HOME" {
				return "rel/state"
			}
			return ""
		}, ""); err == nil {
			t.Fatal("expected error for relative XDG_STATE_HOME and empty home")
		}
	})

	t.Run("DefaultDir ignores relative XDG_STATE_HOME", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_STATE_HOME", "relative/state")
		got, err := keep.DefaultDir()
		if err != nil {
			t.Fatalf("DefaultDir error = %v", err)
		}
		want := filepath.Join(home, ".local", "state", "sudoify")
		if got != want {
			t.Fatalf("DefaultDir = %q, want %q", got, want)
		}
	})
}

func TestRoundTripAndEmpty(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	made := time.Now().UTC().Round(0)
	want := core.List{
		Title: "Mise à jour — 日本語",
		Host:  "user@example.invalid",
		From:  "/srv/app/café",
		Made:  made,
		Items: []core.Item{
			{Do: "echo first", Why: "Vérifier l'état"},
			{Do: "echo second", Why: "確認する"},
		},
	}

	if err := keep.Save(dir, want); err != nil {
		t.Fatalf("Save error = %v", err)
	}

	got, more, ok, err := keep.Next(dir)
	if err != nil {
		t.Fatalf("first Next error = %v", err)
	}
	if !ok {
		t.Fatal("first Next ok = false, want true")
	}
	if more != 0 {
		t.Fatalf("first Next more = %d, want 0", more)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got list %+v, want %+v", got, want)
	}

	got2, more2, ok2, err := keep.Next(dir)
	if err != nil {
		t.Fatalf("second Next error = %v", err)
	}
	if ok2 || more2 != 0 || !reflect.DeepEqual(got2, core.List{}) {
		t.Fatalf("second Next = (%+v, %d, %v), want zero values", got2, more2, ok2)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty dir, found %d entries", len(entries))
	}
}

func TestRoundTripPageAndDo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	made := time.Now().UTC().Round(0)
	want := core.List{
		Title: "Protect main",
		From:  "/srv/app",
		Made:  made,
		Items: []core.Item{
			{
				Page:  "https://example.com/settings",
				Why:   "nobody can delete main",
				Steps: []string{`Click "New ruleset"`, `Check: status is Active`},
			},
			{
				Do:  "git push origin main",
				Why: "send commit",
			},
		},
	}

	saved := core.List{
		Title: want.Title,
		From:  want.From,
		Made:  want.Made,
		Items: []core.Item{
			{
				Page:  want.Items[0].Page,
				Why:   want.Items[0].Why,
				Steps: append([]string(nil), want.Items[0].Steps...),
			},
			want.Items[1],
		},
	}

	if err := keep.Save(dir, saved); err != nil {
		t.Fatalf("Save error = %v", err)
	}

	// Mutating caller slice after Save must not affect stored data.
	saved.Items[0].Steps[0] = "mutated after save"
	saved.Items[0].Steps = append(saved.Items[0].Steps, "extra")

	got, more, ok, err := keep.Next(dir)
	if err != nil {
		t.Fatalf("Next error = %v", err)
	}
	if !ok || more != 0 {
		t.Fatalf("Next = (%v, %d), want (true, 0)", ok, more)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got list %+v, want %+v", got, want)
	}
}

func TestModesUnderUmask(t *testing.T) {
	for _, mask := range []int{0o000, 0o077} {
		t.Run(string(rune('0'+mask>>6))+string(rune('0'+(mask>>3)&7))+string(rune('0'+mask&7)), func(t *testing.T) {
			old := syscall.Umask(mask)
			t.Cleanup(func() { syscall.Umask(old) })

			dir := filepath.Join(t.TempDir(), "nested", "sudoify")
			list := core.List{
				Title: "Mode check",
				From:  "/srv/app",
				Made:  time.Now().UTC(),
				Items: []core.Item{{Do: "echo ok"}},
			}
			if err := keep.Save(dir, list); err != nil {
				t.Fatalf("Save error = %v", err)
			}

			di, err := os.Lstat(dir)
			if err != nil {
				t.Fatalf("Lstat dir: %v", err)
			}
			if di.Mode().Perm() != 0o700 {
				t.Fatalf("dir mode = %04o, want 0700 under umask %03o", di.Mode().Perm(), mask)
			}

			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("ReadDir: %v", err)
			}
			if len(entries) != 1 {
				t.Fatalf("len(entries) = %d, want 1", len(entries))
			}
			fi, err := os.Lstat(filepath.Join(dir, entries[0].Name()))
			if err != nil {
				t.Fatalf("Lstat file: %v", err)
			}
			if fi.Mode().Perm() != 0o600 {
				t.Fatalf("file mode = %04o, want 0600 under umask %03o", fi.Mode().Perm(), mask)
			}
		})
	}
}

func TestRefusesInsecureDir(t *testing.T) {
	sample := core.List{
		Title: "Refused",
		From:  "/srv/app",
		Made:  time.Now().UTC(),
		Items: []core.Item{{Do: "echo no"}},
	}

	for _, perm := range []os.FileMode{0o755, 0o750, 0o701} {
		t.Run("open mode "+perm.String(), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "open")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatalf("Mkdir: %v", err)
			}
			if err := os.Chmod(dir, perm); err != nil {
				t.Fatalf("Chmod: %v", err)
			}

			if err := keep.Save(dir, sample); err == nil {
				t.Fatalf("Save accepted dir mode %04o", perm)
			}
			if _, _, _, err := keep.Next(dir); err == nil {
				t.Fatalf("Next accepted dir mode %04o", perm)
			}
			if _, err := keep.Count(dir); err == nil {
				t.Fatalf("Count accepted dir mode %04o", perm)
			}

			fi, err := os.Lstat(dir)
			if err != nil {
				t.Fatalf("Lstat: %v", err)
			}
			if fi.Mode().Perm() != perm {
				t.Fatalf("dir mode was repaired to %04o, want unchanged %04o", fi.Mode().Perm(), perm)
			}
		})
	}

	t.Run("symlink to valid dir", func(t *testing.T) {
		base := t.TempDir()
		realDir := filepath.Join(base, "real")
		if err := os.Mkdir(realDir, 0o700); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		link := filepath.Join(base, "link")
		if err := os.Symlink(realDir, link); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		if err := keep.Save(link, sample); err == nil {
			t.Fatal("Save accepted symlink dir")
		}
		if _, _, _, err := keep.Next(link); err == nil {
			t.Fatal("Next accepted symlink dir")
		}
		if _, err := keep.Count(link); err == nil {
			t.Fatal("Count accepted symlink dir")
		}
	})

	t.Run("dangling symlink", func(t *testing.T) {
		base := t.TempDir()
		link := filepath.Join(base, "dangling")
		if err := os.Symlink(filepath.Join(base, "missing"), link); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		if err := keep.Save(link, sample); err == nil {
			t.Fatal("Save accepted dangling symlink")
		}
		if _, _, _, err := keep.Next(link); err == nil {
			t.Fatal("Next accepted dangling symlink")
		}
		if _, err := keep.Count(link); err == nil {
			t.Fatal("Count accepted dangling symlink")
		}
	})

	t.Run("regular file in place of dir", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		if err := keep.Save(path, sample); err == nil {
			t.Fatal("Save accepted regular file")
		}
		if _, _, _, err := keep.Next(path); err == nil {
			t.Fatal("Next accepted regular file")
		}
		if _, err := keep.Count(path); err == nil {
			t.Fatal("Count accepted regular file")
		}
	})
}

func TestMissingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")

	n, err := keep.Count(dir)
	if err != nil || n != 0 {
		t.Fatalf("Count(absent) = (%d, %v), want (0, nil)", n, err)
	}
	list, more, ok, err := keep.Next(dir)
	if err != nil || ok || more != 0 || !reflect.DeepEqual(list, core.List{}) {
		t.Fatalf("Next(absent) = (%+v, %d, %v, %v), want zero values", list, more, ok, err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected absent dir not to be created, stat err = %v", err)
	}
}

func TestOrderingAndSameTimestamp(t *testing.T) {
	t.Run("three lists oldest first", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "keep")
		base := time.Now().UTC().Add(-time.Hour)
		t1 := base
		t2 := base.Add(10 * time.Minute)
		t3 := base.Add(20 * time.Minute)

		if err := keep.Save(dir, core.List{Title: "second", Made: t2, Items: []core.Item{{Do: "echo 2"}}}); err != nil {
			t.Fatalf("Save 2: %v", err)
		}
		if err := keep.Save(dir, core.List{Title: "third", Made: t3, Items: []core.Item{{Do: "echo 3"}}}); err != nil {
			t.Fatalf("Save 3: %v", err)
		}
		if err := keep.Save(dir, core.List{Title: "first", Made: t1, Items: []core.Item{{Do: "echo 1"}}}); err != nil {
			t.Fatalf("Save 1: %v", err)
		}

		want := []struct {
			title string
			more  int
		}{
			{title: "first", more: 2},
			{title: "second", more: 1},
			{title: "third", more: 0},
		}
		for _, w := range want {
			got, more, ok, err := keep.Next(dir)
			if err != nil {
				t.Fatalf("Next(%s) error = %v", w.title, err)
			}
			if !ok || got.Title != w.title || more != w.more {
				t.Fatalf("Next = (%q, %d, %v), want (%q, %d, true)", got.Title, more, ok, w.title, w.more)
			}
		}
	})

	t.Run("two lists with same timestamp both remain", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "keep")
		same := time.Now().UTC().Add(-time.Minute)

		if err := keep.Save(dir, core.List{Title: "alpha", Made: same, Items: []core.Item{{Do: "echo a"}}}); err != nil {
			t.Fatalf("Save alpha: %v", err)
		}
		if err := keep.Save(dir, core.List{Title: "beta", Made: same, Items: []core.Item{{Do: "echo b"}}}); err != nil {
			t.Fatalf("Save beta: %v", err)
		}

		n, err := keep.Count(dir)
		if err != nil || n != 2 {
			t.Fatalf("Count = (%d, %v), want (2, nil)", n, err)
		}

		seen := map[string]bool{}
		for range 2 {
			got, _, ok, err := keep.Next(dir)
			if err != nil || !ok {
				t.Fatalf("Next = (%+v, %v, %v), want ok", got, ok, err)
			}
			seen[got.Title] = true
		}
		if !seen["alpha"] || !seen["beta"] {
			t.Fatalf("seen titles = %v, want alpha and beta", seen)
		}
	})
}

func TestUnreadableFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keep")
	targetDir := t.TempDir()
	targetPath := filepath.Join(targetDir, "target.txt")
	targetSecret := "SECRET-TARGET-CONTENT"
	if err := os.WriteFile(targetPath, []byte(targetSecret), 0o600); err != nil {
		t.Fatalf("WriteFile target: %v", err)
	}

	good := core.List{
		Title: "Good list",
		From:  "/srv/app",
		Made:  time.Now().UTC(),
		Items: []core.Item{{Do: "echo good"}},
	}
	if err := keep.Save(dir, good); err != nil {
		t.Fatalf("Save good: %v", err)
	}

	brokenName := "0001-broken.json"
	unknownName := "0002-unknown.json"
	unknownItemName := "0003-unknown-item.json"
	bigName := "0004-big.json"
	linkName := "0005-link.json"

	brokenSecret := "SECRET-BROKEN-PAYLOAD"
	unknownFieldSecret := "secret_extra_field"
	unknownItemSecret := "secret_item_field"
	recentMade := time.Now().UTC().Format(time.RFC3339)
	bigPayload := append([]byte(`{"title":"SECRET-BIG-PAYLOAD","items":[],"made":"`+recentMade+`","pad":"`), bytes.Repeat([]byte{'a'}, 1<<20)...)
	bigPayload = append(bigPayload, []byte(`"}`)...)

	if err := os.WriteFile(filepath.Join(dir, brokenName), []byte("{"+brokenSecret), 0o600); err != nil {
		t.Fatalf("WriteFile broken: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, unknownName), []byte(`{"title":"ok","`+unknownFieldSecret+`":"SECRET-VAL","items":[],"made":"`+recentMade+`"}`), 0o600); err != nil {
		t.Fatalf("WriteFile unknown: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, unknownItemName), []byte(`{"items":[{"do":"echo hi","`+unknownItemSecret+`":"SECRET-ITEM-VAL"}],"made":"`+recentMade+`"}`), 0o600); err != nil {
		t.Fatalf("WriteFile unknown item: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, bigName), bigPayload, 0o600); err != nil {
		t.Fatalf("WriteFile big: %v", err)
	}
	if err := os.Symlink(targetPath, filepath.Join(dir, linkName)); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	n, err := keep.Count(dir)
	if err != nil {
		t.Fatalf("Count error = %v", err)
	}
	if n != 1 {
		t.Fatalf("Count = %d, want 1", n)
	}
	entriesBefore, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir before: %v", err)
	}
	if len(entriesBefore) != 6 {
		t.Fatalf("Count must not delete files: got %d entries, want 6", len(entriesBefore))
	}

	badNames := []string{brokenName, unknownName, unknownItemName, bigName, linkName}
	forbidden := []string{
		brokenSecret,
		unknownFieldSecret,
		"SECRET-VAL",
		unknownItemSecret,
		"SECRET-ITEM-VAL",
		"SECRET-BIG-PAYLOAD",
		targetSecret,
		targetPath,
	}

	for _, name := range badNames {
		_, _, ok, err := keep.Next(dir)
		if err == nil {
			t.Fatalf("Next for %s expected error, got nil", name)
		}
		if ok {
			t.Fatalf("Next for %s returned ok = true", name)
		}
		msg := err.Error()
		if strings.ContainsAny(msg, "\r\n") {
			t.Fatalf("Next error for %s must be one line: %q", name, msg)
		}
		for _, secret := range forbidden {
			if strings.Contains(msg, secret) {
				t.Fatalf("Next error for %s leaked %q: %q", name, secret, msg)
			}
		}
		if _, statErr := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(statErr) {
			t.Fatalf("bad file %s still exists after Next: %v", name, statErr)
		}
	}

	gotTarget, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("ReadFile target: %v", err)
	}
	if string(gotTarget) != targetSecret {
		t.Fatalf("symlink target was modified: %q", string(gotTarget))
	}

	got, more, ok, err := keep.Next(dir)
	if err != nil {
		t.Fatalf("Next good error = %v", err)
	}
	if !ok || more != 0 || got.Title != good.Title {
		t.Fatalf("Next good = (%+v, %d, %v), want %q", got, more, ok, good.Title)
	}
	entriesAfter, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir after: %v", err)
	}
	if len(entriesAfter) != 0 {
		t.Fatalf("expected empty dir, found %d entries", len(entriesAfter))
	}
}

func TestConcurrentNext(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keep")
	base := time.Now().UTC().Add(-time.Hour)
	want := make(map[string]bool, 5)
	for i := range 5 {
		title := "list-" + string(rune('1'+i))
		want[title] = true
		err := keep.Save(dir, core.List{
			Title: title,
			From:  "/srv/app",
			Made:  base.Add(time.Duration(i) * time.Minute),
			Items: []core.Item{{Do: "echo " + title}},
		})
		if err != nil {
			t.Fatalf("Save %s: %v", title, err)
		}
	}

	type result struct {
		title string
		ok    bool
		err   error
	}

	start := make(chan struct{})
	results := make(chan result, 10)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			list, _, ok, err := keep.Next(dir)
			results <- result{title: list.Title, ok: ok, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	gotCount := map[string]int{}
	okCount := 0
	emptyCount := 0
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent Next error = %v", res.err)
		}
		if res.ok {
			okCount++
			gotCount[res.title]++
		} else {
			emptyCount++
		}
	}
	if okCount != 5 || emptyCount != 5 {
		t.Fatalf("okCount=%d emptyCount=%d, want 5 and 5", okCount, emptyCount)
	}
	for title := range want {
		if gotCount[title] != 1 {
			t.Fatalf("list %q returned %d times, want 1", title, gotCount[title])
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty dir, found %d entries", len(entries))
	}
}

// Next must hold the folder's lock from reading to removing: on macOS several
// processes can remove the same file and each is told that it worked.
func TestNextWaitsForTheLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keep")
	if err := keep.Save(dir, core.List{Title: "one", From: "/srv/app", Items: []core.Item{{Do: "echo one"}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	other, err := os.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = other.Close() }()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatalf("Flock: %v", err)
	}
	got := make(chan bool, 1)
	go func() {
		_, _, ok, err := keep.Next(dir)
		got <- ok && err == nil
	}()
	select {
	case <-got:
		t.Fatal("Next returned while another process held the lock")
	case <-time.After(100 * time.Millisecond):
	}
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatalf("Flock unlock: %v", err)
	}
	if !<-got {
		t.Fatal("Next did not return the list once the lock was free")
	}
}
