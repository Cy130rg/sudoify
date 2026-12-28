package term

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
)

// Key identifies one recognised key press read from the terminal.
type Key int

const (
	// KeyNone means the read did not contain exactly one known key.
	KeyNone Key = iota
	// KeyUp moves the selection up.
	KeyUp
	// KeyDown moves the selection down.
	KeyDown
	// KeyEnter confirms the selected command.
	KeyEnter
	// KeyEsc cancels or backs out.
	KeyEsc
	// KeyQuit exits the picker (Ctrl-C or q).
	KeyQuit
	// KeyRerun runs a finished command again (r).
	KeyRerun
	// KeySkip marks the selected command as skipped (s).
	KeySkip
	// KeyEdit edits the selected command or reason (e).
	KeyEdit
)

// String returns a short human-readable label for the key.
func (k Key) String() string {
	switch k {
	case KeyNone:
		return "none"
	case KeyUp:
		return "up"
	case KeyDown:
		return "down"
	case KeyEnter:
		return "enter"
	case KeyEsc:
		return "esc"
	case KeyQuit:
		return "quit"
	case KeyRerun:
		return "rerun"
	case KeySkip:
		return "skip"
	case KeyEdit:
		return "edit"
	default:
		return "unknown"
	}
}

// ParseKey decodes raw bytes from a single terminal read into a Key.
//
// A read that holds anything other than exactly one known key (for example,
// two Enters, pasted text, a partial arrow sequence, or an arrow sequence with
// trailing bytes) returns KeyNone.
func ParseKey(b []byte) Key {
	switch string(b) {
	case "\x1b[A", "\x1bOA", "k", "K":
		return KeyUp
	case "\x1b[B", "\x1bOB", "j", "J":
		return KeyDown
	case "\r", "\n":
		return KeyEnter
	case "\x1b":
		return KeyEsc
	case "\x03", "q", "Q":
		return KeyQuit
	case "r", "R":
		return KeyRerun
	case "s", "S":
		return KeySkip
	case "e", "E":
		return KeyEdit
	default:
		return KeyNone
	}
}

// Terminal is the terminal boundary used by the picker.
type Terminal interface {
	io.Writer
	// Raw enters raw mode with line wrap disabled and returns an idempotent
	// restore function that must always be called, even after an error.
	Raw() (restore func(), err error)
	// Size returns the current terminal dimensions in rows and columns.
	Size() (rows, cols int, err error)
	// Key reads up to 8 bytes in a single read and returns a Key only if the
	// bytes represent exactly one known key. Otherwise it drains trailing
	// input until quiet for 0.1 s and returns KeyNone.
	Key() (Key, error)
	// Drain discards unread bytes buffered on input until quiet for 0.1 s
	// (stty -icanon min 0 time 1) and restores raw mode.
	Drain() error
	// Edit lets the person edit text with prompt while holding SIGINT so
	// Ctrl-C interrupts the editor instead of sudoify, returning the original
	// text on cancel (Ctrl-C), EOF, or an empty line.
	Edit(prompt, text string) (string, error)
}

// HoldInterrupt catches os.Interrupt (SIGINT) using signal.Notify and drops
// it until the returned release function is called. It never uses
// signal.Ignore, so child processes keep normal SIGINT behavior. The returned
// release function is safe to call more than once.
func HoldInterrupt() (release func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	var once sync.Once
	return func() {
		once.Do(func() {
			signal.Stop(ch)
		})
	}
}

// IsTerminal reports whether f is a real terminal by running stty -g with f
// as its standard input. Unlike a character-device check, this rejects
// /dev/null as well as pipes and regular files.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	cmd := exec.Command("stty", "-g")
	cmd.Stdin = f
	return cmd.Run() == nil
}

const (
	wrapOff    = "\x1b[?7l"
	wrapOn     = "\x1b[?7h"
	editScript = `IFS= read -r -e -i "${1}" -p "${2}" x && printf %s "$x" >&3`
)

// TTY implements Terminal using stty and /bin/bash.
type TTY struct {
	in      *os.File
	out     *os.File
	runStty func(args ...string) (string, error)
}

var _ Terminal = (*TTY)(nil)

// New returns a TTY reading from in and writing to out.
func New(in, out *os.File) *TTY {
	return &TTY{in: in, out: out}
}

// Write writes p to the terminal output.
func (t *TTY) Write(p []byte) (int, error) {
	return t.out.Write(p)
}

// Raw saves the current terminal state via stty -g, switches to raw mode
// (-icanon -echo -isig min 1 time 0), and disables line wrap (ESC[?7l).
//
// The returned restore function restores the saved state and re-enables line
// wrap (ESC[?7h). It is safe to call more than once and should always be
// deferred even when Raw returns an error.
func (t *TTY) Raw() (func(), error) {
	saved, err := t.sttyOutput("-g")
	if err != nil {
		return func() {}, fmt.Errorf("save terminal state: %w", err)
	}
	saved = strings.TrimSpace(saved)
	if saved == "" {
		return func() {}, errors.New("save terminal state: empty stty -g output")
	}

	var once sync.Once
	restore := func() {
		once.Do(func() {
			_, _ = io.WriteString(t.out, wrapOn)
			_ = t.sttyRun(saved)
		})
	}

	if err := t.sttyRun("-icanon", "-echo", "-isig", "min", "1", "time", "0"); err != nil {
		restore()
		return restore, fmt.Errorf("enable raw mode: %w", err)
	}
	if _, err := io.WriteString(t.out, wrapOff); err != nil {
		restore()
		return restore, fmt.Errorf("disable line wrap: %w", err)
	}
	return restore, nil
}

// Size queries the current terminal rows and columns with stty size.
func (t *TTY) Size() (int, int, error) {
	out, err := t.sttyOutput("size")
	if err != nil {
		return 0, 0, fmt.Errorf("query terminal size: %w", err)
	}
	return parseSize(out)
}

func parseSize(s string) (int, int, error) {
	fields := strings.Fields(s)
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("parse terminal size %q: expected two integers", strings.TrimSpace(s))
	}
	rows, err := strconv.Atoi(fields[0])
	if err != nil || rows <= 0 {
		return 0, 0, fmt.Errorf("parse terminal rows %q: expected positive integer", fields[0])
	}
	cols, err := strconv.Atoi(fields[1])
	if err != nil || cols <= 0 {
		return 0, 0, fmt.Errorf("parse terminal cols %q: expected positive integer", fields[1])
	}
	return rows, cols, nil
}

// Key performs one read of up to 8 bytes from input and decodes it via
// ParseKey. If the read is not exactly one known key, it calls Drain to
// discard trailing input until quiet for 0.1 s and returns KeyNone.
func (t *TTY) Key() (Key, error) {
	var buf [8]byte
	n, err := t.in.Read(buf[:])
	if n > 0 {
		if k := ParseKey(buf[:n]); k != KeyNone {
			return k, nil
		}
		if drainErr := t.Drain(); drainErr != nil {
			return KeyNone, drainErr
		}
		return KeyNone, nil
	}
	if err != nil {
		return KeyNone, fmt.Errorf("read key: %w", err)
	}
	return KeyNone, nil
}

// Drain discards buffered unread input by temporarily setting stty -icanon
// min 0 time 1 (returning once input has been quiet for 0.1 s), reading until
// empty, and switching back to raw mode.
func (t *TTY) Drain() (retErr error) {
	if err := t.sttyRun("-icanon", "min", "0", "time", "1"); err != nil {
		return fmt.Errorf("drain start: %w", err)
	}
	defer func() {
		if err := t.sttyRun("-icanon", "-echo", "-isig", "min", "1", "time", "0"); err != nil {
			restoreErr := fmt.Errorf("drain restore raw mode: %w", err)
			if retErr != nil {
				retErr = errors.Join(retErr, restoreErr)
			} else {
				retErr = restoreErr
			}
		}
	}()

	var buf [256]byte
	for {
		n, err := t.in.Read(buf[:])
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("drain read: %w", err)
		}
		if n == 0 {
			break
		}
	}
	return nil
}

// Edit runs bash readline with text and prompt passed as positional arguments
// (never interpolated into the script) and reads the result from file
// descriptor 3. It holds SIGINT via HoldInterrupt while bash runs so Ctrl-C
// interrupts the editor and returns text unchanged instead of killing sudoify.
// EOF or an empty line also returns text unchanged.
func (t *TTY) Edit(prompt, text string) (string, error) {
	release := HoldInterrupt()
	defer release()

	pr, pw, err := os.Pipe()
	if err != nil {
		return "", fmt.Errorf("create edit pipe: %w", err)
	}

	cmd := exec.Command("/bin/bash", "--norc", "-p", "-c", editScript, "sudoify", text, prompt)
	cmd.Stdin = t.in
	cmd.Stdout = t.out
	cmd.Stderr = t.out
	cmd.ExtraFiles = []*os.File{pw}

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return "", fmt.Errorf("start line editor: %w", err)
	}
	_ = pw.Close()

	edited, readErr := io.ReadAll(pr)
	_ = pr.Close()

	waitErr := cmd.Wait()
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			return text, nil
		}
		return "", fmt.Errorf("wait line editor: %w", waitErr)
	}
	if readErr != nil {
		return "", fmt.Errorf("read edited line: %w", readErr)
	}
	if len(edited) == 0 {
		return text, nil
	}
	return string(edited), nil
}

func (t *TTY) sttyOutput(args ...string) (string, error) {
	if t.runStty != nil {
		return t.runStty(args...)
	}
	cmd := exec.Command("stty", args...)
	cmd.Stdin = t.in
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("stty %s: %s: %w", strings.Join(args, " "), msg, err)
		}
		return "", fmt.Errorf("stty %s: %w", strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}

func (t *TTY) sttyRun(args ...string) error {
	_, err := t.sttyOutput(args...)
	return err
}
