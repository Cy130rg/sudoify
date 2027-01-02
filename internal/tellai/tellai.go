package tellai

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sudoify/internal/term"
)

const (
	baseText   = "When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title \"...\" --do \"COMMAND\" --why \"REASON\"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal."
	addedMsg   = "A new session knows about sudoify from now on; one that is open now does not."
	promptWait = 500 * time.Millisecond
)

type target struct {
	dirRel  []string
	fileRel []string
}

func targetSpecs() []target {
	return []target{
		{dirRel: []string{".claude"}, fileRel: []string{".claude", "CLAUDE.md"}},
		{dirRel: []string{".gemini", "antigravity-cli"}, fileRel: []string{".gemini", "GEMINI.md"}},
		{dirRel: []string{".grok"}, fileRel: []string{".grok", "AGENTS.md"}},
	}
}

// ProgramPath resolves the path of the running program from argv0 and pathEnv
// without following symlinks in PATH. A relative result is returned as-is so
// Guide can reject it.
func ProgramPath(argv0, pathEnv string) string {
	if argv0 == "" {
		return ""
	}
	if strings.ContainsRune(argv0, os.PathSeparator) {
		if !filepath.IsAbs(argv0) {
			return argv0
		}
		return filepath.Clean(argv0)
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		isRel := dir == "" || !filepath.IsAbs(dir)
		if dir == "" {
			dir = "."
		}
		cand := filepath.Join(dir, argv0)
		fi, err := os.Stat(cand)
		if err == nil && !fi.IsDir() && fi.Mode().Perm()&0o111 != 0 {
			if isRel {
				return cand
			}
			return filepath.Clean(cand)
		}
	}
	return ""
}

// Files returns the AI instructions files under home that should receive the
// sudoify note. A file is included only when its AI directory exists and the
// file does not already contain the word "sudoify" (case-insensitive).
func Files(home string) []string {
	if home == "" {
		return nil
	}
	var out []string
	for _, t := range targetSpecs() {
		dir := filepath.Join(append([]string{home}, t.dirRel...)...)
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			continue
		}
		file := filepath.Join(append([]string{home}, t.fileRel...)...)
		ffi, err := os.Stat(file)
		if err == nil && ffi.Mode().IsRegular() {
			data, readErr := os.ReadFile(file)
			if readErr == nil && bytes.Contains(bytes.ToLower(data), []byte("sudoify")) {
				continue
			}
		}
		out = append(out, file)
	}
	return out
}

// Guide returns an absolute path to docs/for-your-ai.md for the running
// program, or "" when none is found or progPath is not absolute.
//
// It checks docs/for-your-ai.md in the program's version folder (returning
// <home>/.local/lib/sudoify/docs/for-your-ai.md when it refers to the same
// file), then ../share/sudoify/docs/for-your-ai.md relative to progPath's
// directory so Homebrew links survive upgrades.
func Guide(home, progPath string) string {
	if progPath == "" || !filepath.IsAbs(progPath) {
		return ""
	}
	if realExe, err := filepath.EvalSymlinks(progPath); err == nil {
		inVersion := filepath.Join(filepath.Dir(realExe), "docs", "for-your-ai.md")
		if fiVer, err := os.Stat(inVersion); err == nil && fiVer.Mode().IsRegular() {
			if home != "" && filepath.IsAbs(home) {
				stable := filepath.Join(home, ".local", "lib", "sudoify", "docs", "for-your-ai.md")
				if fiStable, err := os.Stat(stable); err == nil && fiStable.Mode().IsRegular() && os.SameFile(fiVer, fiStable) {
					return stable
				}
			}
			if filepath.IsAbs(inVersion) {
				return inVersion
			}
		}
	}
	inShare := filepath.Clean(filepath.Join(filepath.Dir(progPath), "..", "share", "sudoify", "docs", "for-your-ai.md"))
	if filepath.IsAbs(inShare) {
		if fi, err := os.Stat(inShare); err == nil && fi.Mode().IsRegular() {
			return inShare
		}
	}
	return ""
}

// Text returns the instructions snippet to append to each AI file. When guide
// is empty, the trailing sentence referencing the guide path is omitted.
func Text(guide string) string {
	if guide == "" {
		return baseText
	}
	return baseText + " How to use it well: `" + guide + "`."
}

// Append appends text as a line of its own to path without rewriting existing
// bytes. Symlinks are followed to their target, non-regular files are refused,
// and a newly created file receives mode 0600.
func Append(path, text string) error {
	fi, err := os.Stat(path)
	if err == nil && !fi.Mode().IsRegular() {
		if fi.IsDir() {
			return errors.New("is a directory")
		}
		return errors.New("not a regular file")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("append %q: %w", path, err)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("append %q: %w", path, err)
	}
	ffi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("append %q: %w", path, err)
	}
	if !ffi.Mode().IsRegular() {
		_ = f.Close()
		if ffi.IsDir() {
			return errors.New("is a directory")
		}
		return errors.New("not a regular file")
	}

	needLeadingNewline := false
	if ffi.Size() > 0 {
		rf, rerr := os.Open(path)
		if rerr == nil {
			var last [1]byte
			_, rerr = rf.ReadAt(last[:], ffi.Size()-1)
			_ = rf.Close()
			if rerr != nil || last[0] != '\n' {
				needLeadingNewline = true
			}
		} else {
			needLeadingNewline = true
		}
	}

	payload := text + "\n"
	if needLeadingNewline {
		payload = "\n" + payload
	}
	if _, err := io.WriteString(f, payload); err != nil {
		_ = f.Close()
		return fmt.Errorf("append %q: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("append %q: %w", path, err)
	}
	return nil
}

// Offer prompts the user to add the sudoify note to any unconfigured AI
// instructions files under home, reads the reply from in, and appends on Enter,
// y, or yes (case-insensitive). It returns false if appending to any file
// failed.
func Offer(home, progPath string, in io.Reader, out, errOut io.Writer) bool {
	files := Files(home)
	if len(files) == 0 {
		return true
	}
	text := Text(Guide(home, progPath))
	_, _ = fmt.Fprintf(out, "\nOne step is left: tell your AI about sudoify, or it won't use it. This is the text:\n\n%s\n\nsudoify can add it at the end of:\n", text)
	for _, f := range files {
		_, _ = fmt.Fprintf(out, "- %q\n", f)
	}
	_, _ = fmt.Fprint(out, "Add it? [Y/n] ")
	discardAhead(in)

	if !accepted(in) {
		_, _ = fmt.Fprintln(out, "Nothing was added.")
		return true
	}

	ok := true
	added := 0
	for _, f := range files {
		if err := Append(f, text); err != nil {
			_, _ = fmt.Fprintf(errOut, "Couldn't add to %q: %s. Put the text there yourself.\n", f, reason(err))
			ok = false
			continue
		}
		_, _ = fmt.Fprintf(out, "Added to %q.\n", f)
		added++
	}
	if added > 0 {
		_, _ = fmt.Fprintln(out, addedMsg)
	}
	return ok
}

// afterDiscard, if non-nil, runs immediately after the prompt wait and
// terminal input flush so tests on a pseudo-terminal can send input without
// sleeping. It is always nil in the program.
var afterDiscard func()

func discardAhead(in io.Reader) {
	f, ok := in.(*os.File)
	if !ok || !term.IsTerminal(f) {
		return
	}
	time.Sleep(promptWait)
	_ = flushInput(f)
	if afterDiscard != nil {
		afterDiscard()
	}
}

func accepted(in io.Reader) bool {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return false
	}
	hasNewline := strings.HasSuffix(line, "\n")
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "" {
		return hasNewline
	}
	return ans == "y" || ans == "yes"
}

func reason(err error) string {
	msg := err.Error()
	var pathErr *os.PathError
	if errors.As(err, &pathErr) && pathErr.Err != nil {
		msg = pathErr.Err.Error()
	}
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	return msg
}
