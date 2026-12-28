package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sudoify/internal/core"
	"sudoify/internal/keep"
	cmdrun "sudoify/internal/run"
	runfake "sudoify/internal/run/fake"
	"sudoify/internal/term"
	termfake "sudoify/internal/term/fake"
)

func newTestDeps(t *testing.T, isTTY bool) (deps, *bytes.Buffer, *bytes.Buffer, *runfake.Runner, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	runner := &runfake.Runner{}
	keepDir := filepath.Join(t.TempDir(), "keep")
	if err := os.Mkdir(keepDir, 0o700); err != nil {
		t.Fatalf("Mkdir(%s): %v", keepDir, err)
	}
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	ft := termfake.New(24, 80)

	fixedNow := time.Now().UTC().Round(0)
	d := deps{
		stdin:        strings.NewReader(""),
		stdout:       &stdout,
		stderr:       &stderr,
		isTTY:        func() bool { return isTTY },
		openTerm:     func() term.Terminal { return ft },
		runner:       runner,
		keepDir:      keepDir,
		settingsPath: settingsPath,
		environ:      func() []string { return []string{"HOME=/tmp/home", "DISPLAY=:0"} },
		getwd:        func() (string, error) { return "/srv/app", nil },
		chdir:        func(string) error { return nil },
		now:          func() time.Time { return fixedNow },
		startWindow:  func(cmd, env []string) error { return nil },
	}
	return d, &stdout, &stderr, runner, keepDir
}

func TestRunRefusedLists(t *testing.T) {
	padded := "sudo /opt/x abc123" + strings.Repeat(" ", 1000) + "; sudo -n touch /root/owned"

	tests := []struct {
		name     string
		args     []string
		isTTY    bool
		wantText []string
	}{
		{
			name:     "print mode padded command 2",
			args:     []string{"--print", "--do", "sudo true", "--do", padded},
			isTTY:    false,
			wantText: []string{"command 2"},
		},
		{
			name:     "without terminal padded command 2",
			args:     []string{"--do", "sudo true", "--do", padded},
			isTTY:    false,
			wantText: []string{"command 2"},
		},
		{
			name:     "with terminal padded command 2",
			args:     []string{"--do", "sudo true", "--do", padded},
			isTTY:    true,
			wantText: []string{"command 2"},
		},
		{
			name:     "refused title",
			args:     []string{"--print", "--title", "x\x1b[2J", "--do", "sudo true"},
			isTTY:    false,
			wantText: []string{"the title"},
		},
		{
			name:     "refused reason",
			args:     []string{"--print", "--do", "sudo true", "--why", "x\u202ey"},
			isTTY:    false,
			wantText: []string{"reason 1"},
		},
		{
			name:     "refused host",
			args:     []string{"--print", "--host", "-oProxyCommand=sh", "--do", "sudo true"},
			isTTY:    false,
			wantText: []string{"the host", `"-oProxyCommand=sh"`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, stdout, stderr, runner, keepDir := newTestDeps(t, tc.isTTY)
			code := run(context.Background(), tc.args, d)
			if code != exitRefused {
				t.Fatalf("exit code = %d, want %d; stderr=%q", code, exitRefused, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", stdout.String())
			}
			msg := stderr.String()
			for _, want := range tc.wantText {
				if !strings.Contains(msg, want) {
					t.Fatalf("stderr = %q, want substring %q", msg, want)
				}
			}
			if !strings.HasSuffix(msg, "Nothing has run.\n") {
				t.Fatalf("stderr = %q, must end with %q", msg, "Nothing has run.\n")
			}
			if len(runner.Calls) != 0 || runner.AuthCalls != 0 || runner.DeauthCalls != 0 {
				t.Fatalf("runner must stay empty: %+v", runner)
			}
			entries, err := os.ReadDir(keepDir)
			if err != nil {
				t.Fatalf("ReadDir(%s): %v", keepDir, err)
			}
			if len(entries) != 0 {
				t.Fatalf("keepDir must stay empty, found %d entries", len(entries))
			}
		})
	}
}

func TestRunPrintLongCommand(t *testing.T) {
	prefix := "sudo install -m 644 /srv/app/config/"
	suffix := " /etc/app/service.conf"
	padLen := 300 - len(prefix) - len(suffix)
	cmd := prefix + strings.Repeat("a", padLen) + suffix
	if len(cmd) != 300 {
		t.Fatalf("len(cmd) = %d, want 300", len(cmd))
	}

	d, stdout, stderr, runner, keepDir := newTestDeps(t, false)
	args := []string{
		"--print",
		"--title", "Deploy unit",
		"--host", "pat@office.example",
		"--do", cmd,
		"--why", "install unit file",
	}
	code := run(context.Background(), args, d)
	if code != exitOK {
		t.Fatalf("exit code = %d, want %d; stderr=%q", code, exitOK, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{cmd, "install unit file", "pat@office.example"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout = %q, want substring %q", out, want)
		}
	}
	if len(runner.Calls) != 0 || runner.AuthCalls != 0 || runner.DeauthCalls != 0 {
		t.Fatalf("runner must stay empty: %+v", runner)
	}
	entries, err := os.ReadDir(keepDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", keepDir, err)
	}
	if len(entries) != 0 {
		t.Fatalf("keepDir must stay empty, found %d entries", len(entries))
	}
}

func TestParseArgsWhyBelongsToPrecedingDo(t *testing.T) {
	args := []string{
		"--title", "Deploy",
		"--host", "user@host",
		"--do", "cmd1", "--why", "why1",
		"--do", "cmd2",
		"--do", "cmd3", "--why", "why3",
	}
	got, err := parseArgs(args)
	if err != nil {
		t.Fatalf("parseArgs error = %v", err)
	}
	if got.title != "Deploy" || got.host != "user@host" {
		t.Fatalf("unexpected header fields: %+v", got)
	}
	want := []core.Item{
		{Do: "cmd1", Why: "why1"},
		{Do: "cmd2", Why: ""},
		{Do: "cmd3", Why: "why3"},
	}
	if !reflect.DeepEqual(got.items, want) {
		t.Fatalf("items = %+v, want %+v", got.items, want)
	}
}

func TestRunArgumentErrorsExitTwo(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		wantQuote string
	}{
		{
			name: "why first",
			args: []string{"--why", "orphan", "--do", "echo hi"},
		},
		{
			name: "duplicate why",
			args: []string{"--do", "echo hi", "--why", "one", "--why", "two"},
		},
		{
			name:      "unknown flag quoted",
			args:      []string{"--bad\x1b[31m"},
			wantQuote: `"-bad\x1b[31m"`,
		},
		{
			name:      "leftover word quoted",
			args:      []string{"--do", "echo", "extra\nword"},
			wantQuote: `"extra\nword"`,
		},
		{
			name: "empty host flag",
			args: []string{"--host", "", "--do", "sudo true"},
		},
		{
			name: "empty host flag equals form",
			args: []string{"--host=", "--do", "sudo true"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, stdout, stderr, runner, _ := newTestDeps(t, false)
			code := run(context.Background(), tc.args, d)
			if code != exitRefused {
				t.Fatalf("exit code = %d, want %d; stderr=%q", code, exitRefused, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", stdout.String())
			}
			msg := stderr.String()
			if !strings.HasSuffix(msg, "Nothing has run.\n") {
				t.Fatalf("stderr = %q, must end with %q", msg, "Nothing has run.\n")
			}
			if tc.wantQuote != "" && !strings.Contains(msg, tc.wantQuote) {
				t.Fatalf("stderr = %q, want quoted token %s", msg, tc.wantQuote)
			}
			if len(runner.Calls) != 0 || runner.AuthCalls != 0 || runner.DeauthCalls != 0 {
				t.Fatalf("runner must stay empty: %+v", runner)
			}
		})
	}
}

func TestRunHelpVersionAndNoArgs(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		d, stdout, _, _, _ := newTestDeps(t, false)
		if code := run(context.Background(), []string{"--help"}, d); code != exitOK {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.Contains(stdout.String(), "Usage:") {
			t.Fatalf("stdout = %q, expected Usage", stdout.String())
		}
	})

	t.Run("version", func(t *testing.T) {
		d, stdout, _, _, _ := newTestDeps(t, false)
		if code := run(context.Background(), []string{"--version"}, d); code != exitOK {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.Contains(stdout.String(), "sudoify ") {
			t.Fatalf("stdout = %q, expected version line", stdout.String())
		}
	})

	t.Run("no args without tty reports zero waiting", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, false)
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "0 list(s) waiting.") {
			t.Fatalf("stdout = %q, expected waiting count", stdout.String())
		}
	})

	t.Run("no args with tty and empty dir reports none waiting", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "No lists waiting.") {
			t.Fatalf("stdout = %q, expected no lists waiting", stdout.String())
		}
	})

	t.Run("no args with tty re-checks kept list", func(t *testing.T) {
		d, _, stderr, _, keepDir := newTestDeps(t, true)
		err := keep.Save(keepDir, core.List{
			Title: "Waiting",
			From:  "/srv/app",
			Made:  d.now(),
			Items: []core.Item{{Do: "echo hi\x1b[2K"}},
		})
		if err != nil {
			t.Fatalf("keep.Save: %v", err)
		}
		if code := run(context.Background(), nil, d); code != exitRefused {
			t.Fatalf("exit code = %d, want %d; stderr=%q", code, exitRefused, stderr.String())
		}
		msg := stderr.String()
		if !strings.Contains(msg, "command 1") {
			t.Fatalf("stderr = %q, want substring %q", msg, "command 1")
		}
		if strings.Contains(msg, "\x1b") {
			t.Fatalf("stderr = %q, must not contain raw ESC", msg)
		}
		if !strings.HasSuffix(msg, "Nothing has run.\n") {
			t.Fatalf("stderr = %q, must end with %q", msg, "Nothing has run.\n")
		}
	})
}

func pastStartupClock(base time.Time) func() time.Time {
	calls := 0
	return func() time.Time {
		calls++
		if calls == 1 {
			return base
		}
		return base.Add(2 * time.Second)
	}
}

func TestKeptListFlowOpensOldestAndEscapesFolder(t *testing.T) {
	base := time.Now().UTC().Round(time.Second)
	d, stdout, stderr, runner, keepDir := newTestDeps(t, false)
	d.now = func() time.Time { return base.Add(-2 * time.Minute) }
	d.getwd = func() (string, error) { return "/srv/first\n\x1b[31mred", nil }

	// Save two lists without a terminal; nothing runs.
	if code := run(context.Background(), []string{"--title", "First", "--do", "echo oldest"}, d); code != exitOK {
		t.Fatalf("first save exit = %d; stderr=%q", code, stderr.String())
	}
	d.now = func() time.Time { return base.Add(-1 * time.Minute) }
	d.getwd = func() (string, error) { return "/srv/second", nil }
	if code := run(context.Background(), []string{"--title", "Second", "--do", "echo newer"}, d); code != exitOK {
		t.Fatalf("second save exit = %d; stderr=%q", code, stderr.String())
	}
	if len(runner.Calls) != 0 {
		t.Fatalf("commands ran without terminal: %+v", runner.Calls)
	}
	if !strings.Contains(stdout.String(), "Kept 1 command(s).") {
		t.Fatalf("stdout = %q, expected kept notice", stdout.String())
	}

	// Now open the oldest list with a fake terminal.
	ft := termfake.New(24, 120,
		term.KeyEnter, // run oldest command
		term.KeyEnter, // continue after run
		term.KeyEnter, // press Enter to close kept summary
	)
	d.isTTY = func() bool { return true }
	d.openTerm = func() term.Terminal { return ft }
	d.now = pastStartupClock(base)
	var chdirTo string
	d.chdir = func(dir string) error {
		chdirTo = dir
		return nil
	}

	code := run(context.Background(), nil, d)
	if code != exitOK {
		t.Fatalf("open exit = %d, want 0; stderr=%q", code, stderr.String())
	}
	if chdirTo != "/srv/first\n\x1b[31mred" {
		t.Fatalf("chdir target = %q, want oldest list From", chdirTo)
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Item.Do != "echo oldest" {
		t.Fatalf("Calls = %+v, want only echo oldest", runner.Calls)
	}
	out := ft.String()
	if strings.Contains(out, "\x1b[31m") {
		t.Fatalf("output contains raw escape sequence from folder name:\n%s", out)
	}
	for _, want := range []string{
		`/srv/first\n\x1b[31mred`,
		base.Add(-2 * time.Minute).UTC().Format("2006-01-02 15:04 UTC"),
		"1 more waiting",
		"Press Enter to close...",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	n, err := keep.Count(keepDir)
	if err != nil || n != 1 {
		t.Fatalf("keep.Count = (%d, %v), want (1, nil)", n, err)
	}
}

func TestKeptListRunsInFromFolder(t *testing.T) {
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	fromDir := t.TempDir()
	curDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "which")

	writeExec := func(dir, label string) {
		t.Helper()
		script := "#!/bin/sh\necho " + label + " > '" + marker + "'\n"
		if err := os.WriteFile(filepath.Join(dir, "x"), []byte(script), 0o755); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	writeExec(fromDir, "FROM")
	writeExec(curDir, "CUR")

	if err := os.Chdir(curDir); err != nil {
		t.Fatalf("Chdir(curDir): %v", err)
	}

	d, _, stderr, _, keepDir := newTestDeps(t, true)
	if err := keep.Save(keepDir, core.List{
		Title: "Local cwd",
		From:  fromDir,
		Made:  d.now(),
		Items: []core.Item{{Do: "./x"}},
	}); err != nil {
		t.Fatalf("keep.Save: %v", err)
	}

	ft := termfake.New(24, 80, term.KeyEnter, term.KeyEnter, term.KeyEnter)
	d.openTerm = func() term.Terminal { return ft }
	d.chdir = os.Chdir
	d.now = pastStartupClock(d.now())
	var outBuf, errBuf bytes.Buffer
	d.runner = &cmdrun.Exec{In: strings.NewReader(""), Out: &outBuf, Err: &errBuf}

	if code := run(context.Background(), nil, d); code != exitOK {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("ReadFile(marker): %v", err)
	}
	if strings.TrimSpace(string(got)) != "FROM" {
		t.Fatalf("ran %q, want %q", strings.TrimSpace(string(got)), "FROM")
	}
}

func TestKeptListRefusesBadFromAndIgnoresFromWithHost(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	cases := []struct {
		name      string
		from      string
		wantQuote string
	}{
		{name: "empty from", from: "", wantQuote: `""`},
		{name: "relative from with escape", from: "rel/dir\x1b[31m", wantQuote: `"rel/dir\x1b[31m"`},
		{name: "missing from", from: missingDir, wantQuote: missingDir},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, _, stderr, runner, keepDir := newTestDeps(t, true)
			d.chdir = os.Chdir
			if err := keep.Save(keepDir, core.List{
				Title: "Bad from",
				From:  tc.from,
				Made:  d.now(),
				Items: []core.Item{{Do: "echo hi"}},
			}); err != nil {
				t.Fatalf("keep.Save: %v", err)
			}
			code := run(context.Background(), nil, d)
			if code != exitRefused {
				t.Fatalf("exit code = %d, want %d; stderr=%q", code, exitRefused, stderr.String())
			}
			msg := stderr.String()
			if strings.Contains(msg, "\x1b") {
				t.Fatalf("stderr contains raw ESC: %q", msg)
			}
			if !strings.Contains(msg, tc.wantQuote) {
				t.Fatalf("stderr = %q, want %q", msg, tc.wantQuote)
			}
			if !strings.HasSuffix(msg, "Nothing has run.\n") {
				t.Fatalf("stderr = %q, must end with Nothing has run.", msg)
			}
			if len(runner.Calls) != 0 {
				t.Fatalf("runner must not run: %+v", runner.Calls)
			}
		})
	}

	t.Run("host list skips chdir", func(t *testing.T) {
		d, _, stderr, runner, keepDir := newTestDeps(t, true)
		chdirCalled := false
		d.chdir = func(string) error {
			chdirCalled = true
			return nil
		}
		ft := termfake.New(24, 80, term.KeyQuit, term.KeyEnter)
		d.openTerm = func() term.Terminal { return ft }
		d.now = pastStartupClock(d.now())

		if err := keep.Save(keepDir, core.List{
			Title: "Remote",
			Host:  "alice@box.example",
			From:  "relative/ignored",
			Made:  d.now(),
			Items: []core.Item{{Do: "echo remote"}},
		}); err != nil {
			t.Fatalf("keep.Save: %v", err)
		}
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
		if chdirCalled {
			t.Fatal("chdir must not be called for a list with a host")
		}
		if len(runner.Calls) != 0 {
			t.Fatalf("runner must not run: %+v", runner.Calls)
		}
	})
}

func TestPickerFailureReturnsExitOneWithoutErrorLine(t *testing.T) {
	d, _, stderr, runner, _ := newTestDeps(t, true)
	ft := termfake.New(24, 80, term.KeyEnter, term.KeyEnter)
	d.openTerm = func() term.Terminal { return ft }
	d.now = pastStartupClock(d.now())
	runner.RunErr = os.ErrPermission

	code := run(context.Background(), []string{"--do", "echo fail"}, d)
	if code != exitFail {
		t.Fatalf("exit code = %d, want %d", code, exitFail)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty on normal exit with failed command", stderr.String())
	}
}
