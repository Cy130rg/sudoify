package keep

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"sudoify/internal/core"
)

const (
	maxAge         = 7 * 24 * time.Hour
	maxFileSize    = 1 << 20 // 1 MiB
	nameTimeLayout = "20060102T150405.000000000Z"
	tmpPrefix      = ".tmp-"
)

type storedItem struct {
	Do    string   `json:"do,omitempty"`
	Why   string   `json:"why,omitempty"`
	Page  string   `json:"page,omitempty"`
	Steps []string `json:"steps,omitempty"`
}

type storedList struct {
	Title string       `json:"title,omitempty"`
	Host  string       `json:"host,omitempty"`
	From  string       `json:"from,omitempty"`
	Items []storedItem `json:"items"`
	Made  time.Time    `json:"made"`
}

// Dir computes the waiting-lists directory from getenv and home:
// $XDG_STATE_HOME/sudoify when set to an absolute path, else
// <home>/.local/state/sudoify. A relative XDG_STATE_HOME counts as not set.
func Dir(getenv func(string) string, home string) (string, error) {
	if xdg := getenv("XDG_STATE_HOME"); filepath.IsAbs(xdg) {
		return filepath.Join(xdg, "sudoify"), nil
	}
	if home == "" {
		return "", fmt.Errorf("resolve keep dir: empty home directory")
	}
	return filepath.Join(home, ".local", "state", "sudoify"), nil
}

// DefaultDir returns the default waiting-lists directory for the current user.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		if !filepath.IsAbs(os.Getenv("XDG_STATE_HOME")) {
			return "", fmt.Errorf("resolve keep dir: %w", err)
		}
	}
	return Dir(os.Getenv, home)
}

func checkDirStat(dir string, mode os.FileMode, uid, wantUID uint32) error {
	if mode&os.ModeSymlink != 0 {
		return fmt.Errorf("keep dir %q must not be a symlink", dir)
	}
	if !mode.IsDir() {
		return fmt.Errorf("keep dir %q is not a directory", dir)
	}
	if uid != wantUID {
		return fmt.Errorf("keep dir %q is not owned by current user", dir)
	}
	if mode.Perm()&0o077 != 0 {
		return fmt.Errorf("keep dir %q mode %04o must not be accessible by group or others", dir, mode.Perm())
	}
	return nil
}

func checkDirFileInfo(dir string, fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("keep dir %q: cannot inspect file ownership", dir)
	}
	return checkDirStat(dir, fi.Mode(), st.Uid, uint32(os.Geteuid()))
}

func verifyAndOpenDir(dir string) (*os.File, error) {
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if err := checkDirFileInfo(dir, fi); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open keep dir %q: %w", dir, err)
	}
	ffi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat keep dir %q: %w", dir, err)
	}
	if err := checkDirFileInfo(dir, ffi); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func ensureDir(dir string) error {
	_, err := os.Lstat(dir)
	if err == nil {
		f, err := verifyAndOpenDir(dir)
		if err != nil {
			return err
		}
		return f.Close()
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat keep dir %q: %w", dir, err)
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return fmt.Errorf("create keep parent dir %q: %w", parent, err)
		}
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("create keep dir %q: %w", dir, err)
	}
	f, err := verifyAndOpenDir(dir)
	if err != nil {
		return err
	}
	return f.Close()
}

func parseStoredList(data []byte) (core.List, string, bool) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return core.List{}, "invalid list format", false
	}

	var stored storedList
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&stored); err != nil {
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			return core.List{}, "unknown field", false
		}
		return core.List{}, "invalid list format", false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return core.List{}, "invalid list format", false
	}
	if stored.Made.IsZero() {
		return core.List{}, "invalid list format", false
	}

	var items []core.Item
	if stored.Items != nil {
		items = make([]core.Item, len(stored.Items))
		for i, it := range stored.Items {
			var steps []string
			if it.Steps != nil {
				steps = make([]string, len(it.Steps))
				copy(steps, it.Steps)
			}
			items[i] = core.Item{
				Do:    it.Do,
				Why:   it.Why,
				Page:  it.Page,
				Steps: steps,
			}
		}
	}

	return core.List{
		Title: stored.Title,
		Host:  stored.Host,
		From:  stored.From,
		Items: items,
		Made:  stored.Made,
	}, "", true
}

func randomHex() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate random filename suffix: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

func parseNameTime(name string) (time.Time, bool) {
	if len(name) <= len(nameTimeLayout) || name[len(nameTimeLayout)] != '-' {
		return time.Time{}, false
	}
	ts, err := time.Parse(nameTimeLayout, name[:len(nameTimeLayout)])
	if err != nil {
		return time.Time{}, false
	}
	return ts, true
}

// Save stores list as a 0600 JSON file inside dir (created with mode 0700).
// If dir already exists and is not a real directory owned by the current user
// with no group or other permissions, Save returns an error without repairing
// it. Files are written to a temporary sibling file and renamed into place.
// The file name starts with the UTC time the list was made and ends with a
// random suffix so concurrent saves at the same instant both remain.
//
// keep does not call check: the caller must validate list with check.List
// before calling Save.
func Save(dir string, list core.List) error {
	return save(dir, list, time.Now)
}

func save(dir string, list core.List, now func() time.Time) error {
	if dir == "" {
		return errors.New("save waiting list: empty keep dir")
	}
	dir = filepath.Clean(dir)
	if err := ensureDir(dir); err != nil {
		return err
	}

	made := list.Made
	if made.IsZero() {
		made = now().UTC()
	} else {
		made = made.UTC()
	}

	var items []storedItem
	if list.Items != nil {
		items = make([]storedItem, len(list.Items))
		for i, it := range list.Items {
			var steps []string
			if it.Steps != nil {
				steps = make([]string, len(it.Steps))
				copy(steps, it.Steps)
			}
			items[i] = storedItem{
				Do:    it.Do,
				Why:   it.Why,
				Page:  it.Page,
				Steps: steps,
			}
		}
	}

	data, err := json.Marshal(storedList{
		Title: list.Title,
		Host:  list.Host,
		From:  list.From,
		Items: items,
		Made:  made,
	})
	if err != nil {
		return fmt.Errorf("encode waiting list: %w", err)
	}
	if len(data) > maxFileSize {
		return fmt.Errorf("encode waiting list: size %d exceeds %d byte limit", len(data), maxFileSize)
	}

	suffix, err := randomHex()
	if err != nil {
		return err
	}
	tmpSuffix, err := randomHex()
	if err != nil {
		return err
	}
	finalName := made.Format(nameTimeLayout) + "-" + suffix + ".json"
	tmpPath := filepath.Join(dir, tmpPrefix+tmpSuffix)
	finalPath := filepath.Join(dir, finalName)

	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create temp waiting list file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write waiting list file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("sync waiting list file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close waiting list file: %w", err)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename waiting list file: %w", err)
	}
	return nil
}

// Next retrieves and removes the oldest unexpired waiting list from dir.
// It deletes the chosen file before returning the list; if deletion fails, it
// returns the error and no list. If another sudoify process deletes the file
// first, Next moves on to the next oldest list. Lists older than 7 days are
// deleted without being opened or returned. A file that cannot be read as a
// valid list (broken JSON, unknown field, over 1 MiB, symlink, or non-regular
// file) is deleted and reported in a single-line error without its contents.
//
// more reports how many additional unexpired lists remain waiting.
//
// keep does not call check: the caller must validate the returned list with
// check.List before showing or running it.
func Next(dir string) (list core.List, more int, ok bool, err error) {
	return next(dir, time.Now)
}

func next(dir string, now func() time.Time) (core.List, int, bool, error) {
	return nextWith(dir, now, os.Remove)
}

func nextWith(dir string, now func() time.Time, remove func(string) error) (core.List, int, bool, error) {
	if dir == "" {
		return core.List{}, 0, false, errors.New("next waiting list: empty keep dir")
	}
	dir = filepath.Clean(dir)

	d, err := verifyAndOpenDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.List{}, 0, false, nil
		}
		return core.List{}, 0, false, err
	}
	defer func() { _ = d.Close() }()

	// One caller at a time: on macOS several processes can remove the same file
	// and each is told that it worked. Closing d gives the lock back.
	if err := syscall.Flock(int(d.Fd()), syscall.LOCK_EX); err != nil {
		return core.List{}, 0, false, fmt.Errorf("lock keep dir %q: %w", dir, err)
	}

	entries, err := d.ReadDir(-1)
	if err != nil {
		return core.List{}, 0, false, fmt.Errorf("read keep dir %q: %w", dir, err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	nowTime := now().UTC()
	for i, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, tmpPrefix) {
			continue
		}
		path := filepath.Join(dir, name)

		discardInvalid := func(reason string) (bool, error) {
			err := remove(path)
			if errors.Is(err, os.ErrNotExist) {
				return true, nil
			}
			if err != nil {
				return false, fmt.Errorf("remove waiting list %q: %w", name, err)
			}
			return false, fmt.Errorf("discarded invalid waiting list %q: %s", name, reason)
		}

		fi, err := os.Lstat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return core.List{}, 0, false, fmt.Errorf("stat waiting list %q: %w", name, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			cont, err := discardInvalid("symlink")
			if cont {
				continue
			}
			return core.List{}, 0, false, err
		}
		if !fi.Mode().IsRegular() {
			cont, err := discardInvalid("not a regular file")
			if cont {
				continue
			}
			return core.List{}, 0, false, err
		}
		if fi.Size() > maxFileSize {
			cont, err := discardInvalid("exceeds 1 MiB limit")
			if cont {
				continue
			}
			return core.List{}, 0, false, err
		}

		if ts, ok := parseNameTime(name); ok && nowTime.Sub(ts) > maxAge {
			if err := remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return core.List{}, 0, false, fmt.Errorf("remove expired waiting list %q: %w", name, err)
			}
			continue
		}

		f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if errors.Is(err, syscall.ELOOP) {
				cont, err := discardInvalid("symlink")
				if cont {
					continue
				}
				return core.List{}, 0, false, err
			}
			return core.List{}, 0, false, fmt.Errorf("open waiting list %q: %w", name, err)
		}
		ffi, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return core.List{}, 0, false, fmt.Errorf("stat waiting list %q: %w", name, statErr)
		}
		if !ffi.Mode().IsRegular() {
			_ = f.Close()
			cont, err := discardInvalid("not a regular file")
			if cont {
				continue
			}
			return core.List{}, 0, false, err
		}
		if ffi.Size() > maxFileSize {
			_ = f.Close()
			cont, err := discardInvalid("exceeds 1 MiB limit")
			if cont {
				continue
			}
			return core.List{}, 0, false, err
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxFileSize+1))
		_ = f.Close()
		if readErr != nil {
			return core.List{}, 0, false, fmt.Errorf("read waiting list %q: %w", name, readErr)
		}
		if len(data) > maxFileSize {
			cont, err := discardInvalid("exceeds 1 MiB limit")
			if cont {
				continue
			}
			return core.List{}, 0, false, err
		}

		list, reason, valid := parseStoredList(data)
		if !valid {
			cont, err := discardInvalid(reason)
			if cont {
				continue
			}
			return core.List{}, 0, false, err
		}

		if nowTime.Sub(list.Made) > maxAge {
			if err := remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return core.List{}, 0, false, fmt.Errorf("remove expired waiting list %q: %w", name, err)
			}
			continue
		}

		if err := remove(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return core.List{}, 0, false, fmt.Errorf("remove waiting list %q: %w", name, err)
		}

		more := 0
		for _, rest := range entries[i+1:] {
			if strings.HasPrefix(rest.Name(), tmpPrefix) {
				continue
			}
			if isCountableList(dir, rest.Name(), nowTime) {
				more++
			}
		}
		return list, more, true, nil
	}

	return core.List{}, 0, false, nil
}

func isCountableList(dir, name string, nowTime time.Time) bool {
	path := filepath.Join(dir, name)
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Size() > maxFileSize {
		return false
	}
	if ts, ok := parseNameTime(name); ok && nowTime.Sub(ts) > maxAge {
		return false
	}

	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	ffi, statErr := f.Stat()
	if statErr != nil || !ffi.Mode().IsRegular() || ffi.Size() > maxFileSize {
		_ = f.Close()
		return false
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	_ = f.Close()
	if readErr != nil || len(data) > maxFileSize {
		return false
	}

	list, _, valid := parseStoredList(data)
	if !valid {
		return false
	}
	return nowTime.Sub(list.Made) <= maxAge
}

// Count returns how many valid, unexpired lists Next would still return from
// dir. Count deletes nothing.
//
// keep does not call check: lists counted here are validated by the caller
// with check.List after Next returns them.
func Count(dir string) (int, error) {
	return count(dir, time.Now)
}

func count(dir string, now func() time.Time) (int, error) {
	if dir == "" {
		return 0, errors.New("count waiting lists: empty keep dir")
	}
	dir = filepath.Clean(dir)

	d, err := verifyAndOpenDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	defer func() { _ = d.Close() }()

	entries, err := d.ReadDir(-1)
	if err != nil {
		return 0, fmt.Errorf("read keep dir %q: %w", dir, err)
	}

	nowTime := now().UTC()
	n := 0
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, tmpPrefix) {
			continue
		}
		if isCountableList(dir, name, nowTime) {
			n++
		}
	}
	return n, nil
}
