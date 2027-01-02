package main

import (
	"bytes"
	"context"
	"flag"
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
	"sudoify/internal/tellai"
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
		homeDir:      t.TempDir(),
		progPath:     "",
		euid:         1000,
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
		if stdout.String() != expectedHelpText {
			t.Fatalf("stdout =\n%q\nwant:\n%q", stdout.String(), expectedHelpText)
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
		if stdout.String() != expectedNoListsLine {
			t.Fatalf("stdout = %q, want %q", stdout.String(), expectedNoListsLine)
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
		return base.Add(time.Duration(calls-1) * 2 * time.Second)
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

func TestParseArgsPageAndDoMixed(t *testing.T) {
	args := []string{
		"--title", "Mixed",
		"--do", "echo first", "--why", "why first",
		"--page", "https://example.com/settings",
		"--why", "why page",
		"--step", `Click "Save"`,
		"--step", "Check: saved",
		"--do", "echo last",
	}
	got, err := parseArgs(args)
	if err != nil {
		t.Fatalf("parseArgs error = %v", err)
	}
	want := []core.Item{
		{Do: "echo first", Why: "why first"},
		{Page: "https://example.com/settings", Why: "why page", Steps: []string{`Click "Save"`, "Check: saved"}},
		{Do: "echo last"},
	}
	if !reflect.DeepEqual(got.items, want) {
		t.Fatalf("items = %+v, want %+v", got.items, want)
	}

	// --why after --step still attaches to the current page item.
	args2 := []string{
		"--page", "https://example.com/settings",
		"--step", "Click",
		"--why", "why after step",
	}
	got2, err := parseArgs(args2)
	if err != nil {
		t.Fatalf("parseArgs(why after step) error = %v", err)
	}
	want2 := []core.Item{
		{Page: "https://example.com/settings", Why: "why after step", Steps: []string{"Click"}},
	}
	if !reflect.DeepEqual(got2.items, want2) {
		t.Fatalf("items2 = %+v, want %+v", got2.items, want2)
	}
}

func TestRunPageRefusalsAndPrintAndHelp(t *testing.T) {
	refusals := []struct {
		name     string
		args     []string
		wantText string
	}{
		{
			name:     "step before page",
			args:     []string{"--step", "Click", "--page", "https://example.com/settings"},
			wantText: "--step requires a preceding --page",
		},
		{
			name:     "step after do",
			args:     []string{"--do", "echo hi", "--step", "Click"},
			wantText: "--step requires a preceding --page",
		},
		{
			name:     "page without step",
			args:     []string{"--page", "https://example.com/settings", "--why", "no steps"},
			wantText: "page 1: it has no steps",
		},
		{
			name:     "page with host before page",
			args:     []string{"--host", "pat@office.example", "--page", "https://example.com/settings", "--step", "Click"},
			wantText: "--page cannot be used with --host",
		},
		{
			name:     "page with host after page",
			args:     []string{"--page", "https://example.com/settings", "--step", "Click", "--host", "pat@office.example"},
			wantText: "--page cannot be used with --host",
		},
		{
			name:     "empty page",
			args:     []string{"--page", "", "--step", "Click"},
			wantText: "--page must not be empty",
		},
		{
			name:     "duplicate why on page",
			args:     []string{"--page", "https://example.com/settings", "--why", "a", "--why", "b", "--step", "Click"},
			wantText: "duplicate --why for the same step",
		},
		{
			name:     "no host",
			args:     []string{"--page", "https:///path", "--step", "Click"},
			wantText: "page 1: address has no host",
		},
		{
			name:     "name before host",
			args:     []string{"--page", "https://github.com@evil.example", "--step", "Click"},
			wantText: "page 1: address must not have a name before the host",
		},
		{
			name:     "http scheme",
			args:     []string{"--page", "http://example.com/settings", "--step", "Click"},
			wantText: `page 1: address must start with "https://"`,
		},
		{
			name:     "backslash in url",
			args:     []string{"--page", `https://example.com/a\b`, "--step", "Click"},
			wantText: `refused character '\\'`,
		},
		{
			name:     "single quote in url",
			args:     []string{"--page", "https://example.com/a'b", "--step", "Click"},
			wantText: `refused character '\''`,
		},
		{
			name:     "double quote in url",
			args:     []string{"--page", `https://example.com/a"b`, "--step", "Click"},
			wantText: `refused character '"'`,
		},
		{
			name:     "backtick in url",
			args:     []string{"--page", "https://example.com/a`b", "--step", "Click"},
			wantText: "refused character '`'",
		},
		{
			name:     "less than in url",
			args:     []string{"--page", "https://example.com/a<b", "--step", "Click"},
			wantText: `refused character '<'`,
		},
		{
			name:     "greater than in url",
			args:     []string{"--page", "https://example.com/a>b", "--step", "Click"},
			wantText: `refused character '>'`,
		},
		{
			name:     "space in url",
			args:     []string{"--page", "https://example.com/a b", "--step", "Click"},
			wantText: "page 1: address has a space",
		},
		{
			name:     "url over 2000 chars",
			args:     []string{"--page", "https://example.com/" + strings.Repeat("a", 2000), "--step", "Click"},
			wantText: "longer than 2000 characters",
		},
	}

	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			d, stdout, stderr, runner, keepDir := newTestDeps(t, false)
			code := run(context.Background(), tc.args, d)
			if code != exitRefused {
				t.Fatalf("exit code = %d, want %d; stderr=%q", code, exitRefused, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", stdout.String())
			}
			msg := stderr.String()
			if !strings.Contains(msg, tc.wantText) {
				t.Fatalf("stderr = %q, want %q", msg, tc.wantText)
			}
			if !strings.HasSuffix(msg, "Nothing has run.\n") || strings.Count(msg, "\n") != 2 {
				t.Fatalf("stderr = %q, want one refusal line plus Nothing has run.", msg)
			}
			if len(runner.Calls) != 0 || len(runner.OpenCalls) != 0 {
				t.Fatalf("runner must stay empty: Calls=%+v OpenCalls=%+v", runner.Calls, runner.OpenCalls)
			}
			entries, err := os.ReadDir(keepDir)
			if err != nil {
				t.Fatalf("ReadDir: %v", err)
			}
			if len(entries) != 0 {
				t.Fatalf("keepDir must stay empty, got %d entries", len(entries))
			}
		})
	}

	t.Run("print shows address reason and numbered directions", func(t *testing.T) {
		d, stdout, stderr, runner, keepDir := newTestDeps(t, false)
		args := []string{
			"--print",
			"--title", "Protect main",
			"--page", "https://example.com/settings",
			"--why", "nobody can delete main",
			"--step", `Click "New ruleset"`,
			"--step", `Check: main is Active`,
			"--do", "git push origin main",
			"--why", "send commit",
		}
		if code := run(context.Background(), args, d); code != exitOK {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{
			"Protect main",
			"1. web page: https://example.com/settings",
			"   nobody can delete main",
			`   1. Click "New ruleset"`,
			"   2. Check: main is Active",
			"2. git push origin main",
			"   send commit",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("print output missing %q:\n%s", want, out)
			}
		}
		if len(runner.Calls) != 0 || len(runner.OpenCalls) != 0 {
			t.Fatalf("runner must stay empty")
		}
		entries, err := os.ReadDir(keepDir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("keepDir must stay empty: len=%d err=%v", len(entries), err)
		}
	})

	t.Run("help mentions page and step", func(t *testing.T) {
		d, stdout, _, _, _ := newTestDeps(t, false)
		if code := run(context.Background(), []string{"--help"}, d); code != exitOK {
			t.Fatalf("exit code = %d, want 0", code)
		}
		out := stdout.String()
		for _, want := range []string{"--page", "--step"} {
			if !strings.Contains(out, want) {
				t.Fatalf("--help missing %q:\n%s", want, out)
			}
		}
	})
}

func TestKeptListPageRoundTripAndTamperedURLRefused(t *testing.T) {
	t.Run("kept page list shows the same and completes", func(t *testing.T) {
		base := time.Now().UTC().Round(time.Second)
		d, _, stderr, runner, _ := newTestDeps(t, false)
		d.now = func() time.Time { return base }
		d.getwd = func() (string, error) { return "/srv/guides", nil }

		args := []string{
			"--title", "Guides: protect main",
			"--page", "https://example.com/settings",
			"--why", "nobody can delete main",
			"--step", `Click "Save"`,
			"--step", "Check: saved",
			"--do", "git push origin main",
		}
		if code := run(context.Background(), args, d); code != exitOK {
			t.Fatalf("save exit = %d; stderr=%q", code, stderr.String())
		}
		if len(runner.OpenCalls) != 0 || len(runner.Calls) != 0 {
			t.Fatalf("nothing may open or run without TTY")
		}

		ft := termfake.New(24, 80,
			term.KeyEnter, // open page
			term.KeyEnter, // tick step 1
			term.KeyEnter, // tick step 2 -> straight to list, step 2 selected
			term.KeyEnter, // run git push
			term.KeyEnter, // continue after run
			term.KeyEnter, // close kept summary
		)
		d.isTTY = func() bool { return true }
		d.openTerm = func() term.Terminal { return ft }
		d.now = pastStartupClock(base)
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("open exit = %d; stderr=%q", code, stderr.String())
		}
		if len(runner.OpenCalls) != 1 || runner.OpenCalls[0] != "https://example.com/settings" {
			t.Fatalf("OpenCalls = %+v", runner.OpenCalls)
		}
		if len(runner.Calls) != 1 || runner.Calls[0].Item.Do != "git push origin main" {
			t.Fatalf("Calls = %+v", runner.Calls)
		}
		out := ft.String()
		for _, want := range []string{
			"Kept ",
			"1. web page: https://example.com/settings",
			"Why: nobody can delete main",
			"On the page:",
			`Click "Save"`,
			"Check: saved",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("kept page output missing %q:\n%s", want, out)
			}
		}
	})

	for _, tc := range []struct {
		name    string
		badURL  string
		wantErr string
	}{
		{
			name:    "tampered to http",
			badURL:  "http://example.com/settings",
			wantErr: `page 1: address must start with "https://"`,
		},
		{
			name:    "tampered to userinfo before host",
			badURL:  "https://github.com@evil.example",
			wantErr: "page 1: address must not have a name before the host",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _, stderr, runner, keepDir := newTestDeps(t, false)
			if code := run(context.Background(), []string{
				"--title", "Tamper",
				"--page", "https://example.com/settings",
				"--step", "Click",
			}, d); code != exitOK {
				t.Fatalf("save exit = %d; stderr=%q", code, stderr.String())
			}

			entries, err := os.ReadDir(keepDir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("ReadDir = (%d, %v), want 1 file", len(entries), err)
			}
			path := filepath.Join(keepDir, entries[0].Name())
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile: %v", err)
			}
			tampered := strings.Replace(string(data), "https://example.com/settings", tc.badURL, 1)
			if tampered == string(data) {
				t.Fatal("failed to tamper kept JSON file")
			}
			if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
				t.Fatalf("WriteFile tampered: %v", err)
			}

			d.isTTY = func() bool { return true }
			code := run(context.Background(), nil, d)
			if code != exitRefused {
				t.Fatalf("exit code = %d, want %d; stderr=%q", code, exitRefused, stderr.String())
			}
			msg := stderr.String()
			if !strings.Contains(msg, tc.wantErr) {
				t.Fatalf("stderr = %q, want %q", msg, tc.wantErr)
			}
			if !strings.HasSuffix(msg, "Nothing has run.\n") {
				t.Fatalf("stderr = %q, must end with Nothing has run.", msg)
			}
			if len(runner.OpenCalls) != 0 || len(runner.Calls) != 0 {
				t.Fatalf("tampered kept file opened or ran something: OpenCalls=%+v Calls=%+v", runner.OpenCalls, runner.Calls)
			}
		})
	}
}

const (
	expectedNoListsLine = "No lists waiting. Your AI makes them; to try one yourself: sudoify --help\n"
	expectedHelpText    = `sudoify hands you your AI's commands as a list, each with its reason.
Nothing runs until you press Enter on it.

  sudoify                       open the next list that waits for you
  sudoify --do CMD --why TEXT   make a list; from an AI it is kept for you
  sudoify --version             print the version

To make a list:
  --title TEXT   a title for the list
  --do CMD       a command, one --do for each
  --page URL     a web page to open instead of a command (https only)
  --step TEXT    what to do on that page, one --step for each thing
  --why TEXT     the reason, after its --do or --page
  --host HOST    run the whole list on that machine over ssh; not with --page
  --print        show the list and run nothing

Try it, this changes nothing:

  sudoify --title "Try sudoify" \
    --do "date" --why "shows the time" \
    --do "df -h ~" --why "shows how much room is left" \
    --page "https://example.com" --why "a step can be a web page" \
    --step "Look at the page" \
    --step "Come back here and press Enter"
`
)

func parseExampleCommand(t *testing.T, helpText string) []string {
	t.Helper()
	_, after, ok := strings.Cut(helpText, "Try it, this changes nothing:\n")
	if !ok {
		t.Fatalf("help text missing example section:\n%s", helpText)
	}
	cmdLine := strings.ReplaceAll(after, "\\\n", " ")
	var tokens []string
	var cur strings.Builder
	inQuote := false
	inToken := false
	for i := 0; i < len(cmdLine); i++ {
		c := cmdLine[i]
		if inQuote {
			if c == '"' {
				inQuote = false
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		switch c {
		case '"':
			inQuote = true
			inToken = true
		case ' ', '\t', '\n', '\r':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteByte(c)
			inToken = true
		}
	}
	if inQuote {
		t.Fatalf("unterminated quote in help example:\n%s", after)
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func TestHelpExactAndAllFlags(t *testing.T) {
	d, stdout, stderr, _, _ := newTestDeps(t, false)
	if code := run(context.Background(), []string{"--help"}, d); code != exitOK {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	out := stdout.String()
	if out != expectedHelpText {
		t.Fatalf("help text mismatch:\ngot:\n%q\nwant:\n%q", out, expectedHelpText)
	}

	var parsed parsedArgs
	var listFlagSeen bool
	fs := newFlagSet(&parsed, &listFlagSeen)
	count := 0
	fs.VisitAll(func(f *flag.Flag) {
		count++
		needle := "--" + f.Name
		if !strings.Contains(out, needle) {
			t.Errorf("help text missing flag %q", needle)
		}
	})
	if count == 0 {
		t.Fatal("expected flags in FlagSet")
	}
}

func TestHelpExamplePassesPrint(t *testing.T) {
	dHelp, helpOut, helpErr, _, _ := newTestDeps(t, false)
	if code := run(context.Background(), []string{"--help"}, dHelp); code != exitOK {
		t.Fatalf("--help exit = %d; stderr=%q", code, helpErr.String())
	}
	tokens := parseExampleCommand(t, helpOut.String())
	if len(tokens) < 2 || tokens[0] != "sudoify" {
		t.Fatalf("unexpected example tokens: %#v", tokens)
	}
	args := append(tokens[1:], "--print")

	d, stdout, stderr, runner, keepDir := newTestDeps(t, false)
	if code := run(context.Background(), args, d); code != exitOK {
		t.Fatalf("example --print exit = %d, want 0; stderr=%q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
	if len(runner.Calls) != 0 || len(runner.OpenCalls) != 0 {
		t.Fatalf("example --print ran something: Calls=%+v OpenCalls=%+v", runner.Calls, runner.OpenCalls)
	}
	if entries, err := os.ReadDir(keepDir); err != nil || len(entries) != 0 {
		t.Fatalf("example --print wrote keepDir: len=%d err=%v", len(entries), err)
	}
	out := stdout.String()
	for _, want := range []string{
		"Try sudoify",
		"1. date",
		"   shows the time",
		"2. df -h ~",
		"   shows how much room is left",
		"3. web page: https://example.com",
		"   a step can be a web page",
		"   1. Look at the page",
		"   2. Come back here and press Enter",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("print output missing %q:\n%s", want, out)
		}
	}
}

func TestTellAIEnterAddsToAllThreeAndSecondRunListsNothing(t *testing.T) {
	d, stdout, stderr, _, _ := newTestDeps(t, true)
	d.keepDir = filepath.Join(t.TempDir(), "never-created")
	d.stdin = strings.NewReader("\n")

	claudeDir := filepath.Join(d.homeDir, ".claude")
	geminiDir := filepath.Join(d.homeDir, ".gemini", "antigravity-cli")
	grokDir := filepath.Join(d.homeDir, ".grok")
	for _, dir := range []string{claudeDir, geminiDir, grokDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%s): %v", dir, err)
		}
	}

	claudeFile := filepath.Join(claudeDir, "CLAUDE.md")
	geminiFile := filepath.Join(d.homeDir, ".gemini", "GEMINI.md")
	grokFile := filepath.Join(grokDir, "AGENTS.md")

	claudeBefore := "# Claude\r\nexisting line\n"
	geminiBefore := "# Gemini\nno newline at end"
	if err := os.WriteFile(claudeFile, []byte(claudeBefore), 0o644); err != nil {
		t.Fatalf("WriteFile claude: %v", err)
	}
	if err := os.WriteFile(geminiFile, []byte(geminiBefore), 0o644); err != nil {
		t.Fatalf("WriteFile gemini: %v", err)
	}

	if code := run(context.Background(), nil, d); code != exitOK {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}

	wantText := "When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title \"...\" --do \"COMMAND\" --why \"REASON\"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal."
	wantOut := expectedNoListsLine +
		"\nOne step is left: tell your AI about sudoify, or it won't use it. This is the text:\n\n" +
		wantText + "\n\n" +
		"sudoify can add it at the end of:\n" +
		"- \"" + claudeFile + "\"\n" +
		"- \"" + geminiFile + "\"\n" +
		"- \"" + grokFile + "\"\n" +
		"Add it? [Y/n] " +
		"Added to \"" + claudeFile + "\".\n" +
		"Added to \"" + geminiFile + "\".\n" +
		"Added to \"" + grokFile + "\".\n" +
		"A new session knows about sudoify from now on; one that is open now does not.\n"
	if stdout.String() != wantOut {
		t.Fatalf("stdout =\n%q\nwant:\n%q", stdout.String(), wantOut)
	}

	for _, tc := range []struct {
		path string
		want string
	}{
		{claudeFile, claudeBefore + wantText + "\n"},
		{geminiFile, geminiBefore + "\n" + wantText + "\n"},
		{grokFile, wantText + "\n"},
	} {
		got, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", tc.path, err)
		}
		if string(got) != tc.want {
			t.Fatalf("%s content =\n%q\nwant:\n%q", tc.path, string(got), tc.want)
		}
	}
	fi, err := os.Stat(grokFile)
	if err != nil {
		t.Fatalf("Stat(%s): %v", grokFile, err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("new file mode = %04o, want 0600", fi.Mode().Perm())
	}

	// Second run must list nothing and print only the empty-waiting line.
	stdout.Reset()
	stderr.Reset()
	d.stdin = strings.NewReader("\n")
	if code := run(context.Background(), nil, d); code != exitOK {
		t.Fatalf("second run exit = %d, want 0; stderr=%q", code, stderr.String())
	}
	if stdout.String() != expectedNoListsLine {
		t.Fatalf("second run stdout = %q, want %q", stdout.String(), expectedNoListsLine)
	}
}

func TestTellAIDeclineAndSkipConditions(t *testing.T) {
	setupClaude := func(t *testing.T, home string) string {
		t.Helper()
		file := filepath.Join(home, ".claude", "CLAUDE.md")
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		return file
	}

	t.Run("n writes nothing", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		file := setupClaude(t, d.homeDir)
		d.stdin = strings.NewReader("n\n")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Nothing was added.") {
			t.Fatalf("stdout = %q, want Nothing was added.", stdout.String())
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("file should not be created: err=%v", err)
		}
	})

	t.Run("ended input writes nothing", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		file := setupClaude(t, d.homeDir)
		d.stdin = strings.NewReader("")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Nothing was added.") {
			t.Fatalf("stdout = %q, want Nothing was added.", stdout.String())
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("file should not be created: err=%v", err)
		}
	})

	t.Run("no terminal shows waiting count without question", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, false)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		setupClaude(t, d.homeDir)
		d.stdin = strings.NewReader("\n")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if stdout.String() != "0 list(s) waiting.\n" {
			t.Fatalf("stdout = %q, want 0 list(s) waiting.", stdout.String())
		}
	})

	t.Run("waiting list skips question before and after", func(t *testing.T) {
		d, stdout, stderr, _, keepDir := newTestDeps(t, true)
		file := setupClaude(t, d.homeDir)
		d.stdin = strings.NewReader("\n")
		if err := keep.Save(keepDir, core.List{
			Title: "Waiting",
			From:  "/srv/app",
			Made:  d.now(),
			Items: []core.Item{{Do: "echo hi"}},
		}); err != nil {
			t.Fatalf("keep.Save: %v", err)
		}
		ft := termfake.New(24, 80, term.KeyQuit, term.KeyEnter)
		d.openTerm = func() term.Terminal { return ft }
		d.now = pastStartupClock(d.now())
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if strings.Contains(stdout.String(), "One step is left:") || strings.Contains(ft.String(), "One step is left:") {
			t.Fatalf("question appeared with waiting list: stdout=%q tty=%q", stdout.String(), ft.String())
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("file should not be created: err=%v", err)
		}
	})

	t.Run("existing keep dir skips question", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		file := setupClaude(t, d.homeDir)
		d.stdin = strings.NewReader("\n")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if stdout.String() != expectedNoListsLine {
			t.Fatalf("stdout = %q, want %q", stdout.String(), expectedNoListsLine)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("file should not be created: err=%v", err)
		}
	})

	t.Run("home without AI skips question", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("\n")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if stdout.String() != expectedNoListsLine {
			t.Fatalf("stdout = %q, want %q", stdout.String(), expectedNoListsLine)
		}
	})

	t.Run("root skips question and leaves home untouched", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.euid = 0
		file := setupClaude(t, d.homeDir)
		if err := os.WriteFile(file, []byte("keep me"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		d.stdin = strings.NewReader("\n")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if stdout.String() != expectedNoListsLine {
			t.Fatalf("stdout = %q, want %q", stdout.String(), expectedNoListsLine)
		}
		got, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(got) != "keep me" {
			t.Fatalf("file changed as root: %q", string(got))
		}
	})
}

func TestTellAISymlinkAndErrors(t *testing.T) {
	t.Run("symlink is appended to and stays a symlink", func(t *testing.T) {
		d, _, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("\n")

		claudeDir := filepath.Join(d.homeDir, ".claude")
		if err := os.MkdirAll(claudeDir, 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		target := filepath.Join(t.TempDir(), "dotfiles-CLAUDE.md")
		if err := os.WriteFile(target, []byte("dotfiles"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		link := filepath.Join(claudeDir, "CLAUDE.md")
		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d, want 0; stderr=%q", code, stderr.String())
		}
		lfi, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("Lstat: %v", err)
		}
		if lfi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("instructions file stopped being a symlink: %v", lfi.Mode())
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if !strings.HasPrefix(string(got), "dotfiles\nWhen a step needs") {
			t.Fatalf("unexpected target content: %q", string(got))
		}
	})

	t.Run("folder in place exits 1 and still updates other file", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("y\n")

		claudeFile := filepath.Join(d.homeDir, ".claude", "CLAUDE.md")
		grokFile := filepath.Join(d.homeDir, ".grok", "AGENTS.md")
		if err := os.MkdirAll(claudeFile, 0o700); err != nil {
			t.Fatalf("MkdirAll claudeFile: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(grokFile), 0o700); err != nil {
			t.Fatalf("MkdirAll grokDir: %v", err)
		}

		if code := run(context.Background(), nil, d); code != exitFail {
			t.Fatalf("exit = %d, want %d", code, exitFail)
		}
		if !strings.Contains(stderr.String(), `Couldn't add to "`+claudeFile+`": is a directory. Put the text there yourself.`) {
			t.Fatalf("unexpected stderr: %q", stderr.String())
		}
		if !strings.Contains(stdout.String(), `Added to "`+grokFile+`".`) {
			t.Fatalf("unexpected stdout: %q", stdout.String())
		}
		got, err := os.ReadFile(grokFile)
		if err != nil {
			t.Fatalf("ReadFile grokFile: %v", err)
		}
		if !strings.Contains(string(got), "When a step needs") {
			t.Fatalf("grokFile missing text: %q", string(got))
		}
	})

	t.Run("unwritable file exits 1, hides contents, and still updates other file", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("yes\n")

		claudeFile := filepath.Join(d.homeDir, ".claude", "CLAUDE.md")
		grokFile := filepath.Join(d.homeDir, ".grok", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(claudeFile), 0o700); err != nil {
			t.Fatalf("MkdirAll claudeDir: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(grokFile), 0o700); err != nil {
			t.Fatalf("MkdirAll grokDir: %v", err)
		}
		secret := "PRIVATE_INSTRUCTION_CONTENT"
		if err := os.WriteFile(claudeFile, []byte(secret), 0o444); err != nil {
			t.Fatalf("WriteFile claudeFile: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(claudeFile, 0o600) })

		if code := run(context.Background(), nil, d); code != exitFail {
			t.Fatalf("exit = %d, want %d", code, exitFail)
		}
		if strings.Contains(stdout.String(), secret) || strings.Contains(stderr.String(), secret) {
			t.Fatalf("file contents printed: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), `Couldn't add to "`+claudeFile+`": `) || !strings.Contains(stderr.String(), "Put the text there yourself.") {
			t.Fatalf("unexpected stderr: %q", stderr.String())
		}
		if got, err := os.ReadFile(claudeFile); err != nil || string(got) != secret {
			t.Fatalf("read-only file changed: %q err=%v", string(got), err)
		}
		if got, err := os.ReadFile(grokFile); err != nil || !strings.Contains(string(got), "When a step needs") {
			t.Fatalf("grokFile missing text: %q err=%v", string(got), err)
		}
	})
}

func TestTellAIGuideLayoutsAndRelativePath(t *testing.T) {
	setupClaude := func(t *testing.T, home string) string {
		t.Helper()
		file := filepath.Join(home, ".claude", "CLAUDE.md")
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		return file
	}

	t.Run("local lib layout", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("\n")
		file := setupClaude(t, d.homeDir)

		libDir := filepath.Join(d.homeDir, ".local", "lib", "sudoify")
		verDir := filepath.Join(libDir, "v0.5.0")
		if err := os.MkdirAll(filepath.Join(verDir, "docs"), 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(filepath.Join(verDir, "sudoify"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("WriteFile exe: %v", err)
		}
		if err := os.WriteFile(filepath.Join(verDir, "docs", "for-your-ai.md"), []byte("guide"), 0o644); err != nil {
			t.Fatalf("WriteFile guide: %v", err)
		}
		if err := os.Symlink("v0.5.0", filepath.Join(libDir, "current")); err != nil {
			t.Fatalf("Symlink current: %v", err)
		}
		if err := os.Symlink("current/docs", filepath.Join(libDir, "docs")); err != nil {
			t.Fatalf("Symlink docs: %v", err)
		}
		binLink := filepath.Join(d.homeDir, ".local", "bin", "sudoify")
		if err := os.MkdirAll(filepath.Dir(binLink), 0o700); err != nil {
			t.Fatalf("MkdirAll bin: %v", err)
		}
		if err := os.Symlink("../lib/sudoify/current/sudoify", binLink); err != nil {
			t.Fatalf("Symlink bin: %v", err)
		}
		d.progPath = tellai.ProgramPath("sudoify", filepath.Dir(binLink))
		if d.progPath != binLink {
			t.Fatalf("ProgramPath = %q, want %q", d.progPath, binLink)
		}

		wantGuide := filepath.Join(libDir, "docs", "for-your-ai.md")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		wantSuffix := "How to use it well: `" + wantGuide + "`."
		if !strings.Contains(stdout.String(), wantSuffix) {
			t.Fatalf("stdout missing %q:\n%s", wantSuffix, stdout.String())
		}
		got, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(got), wantSuffix) {
			t.Fatalf("file missing %q: %q err=%v", wantSuffix, string(got), err)
		}
	})

	t.Run("homebrew layout with link", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("\n")
		file := setupClaude(t, d.homeDir)

		brew := t.TempDir()
		cellar := filepath.Join(brew, "Cellar", "sudoify", "0.5.0")
		if err := os.MkdirAll(filepath.Join(cellar, "bin"), 0o700); err != nil {
			t.Fatalf("MkdirAll cellar bin: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(cellar, "share", "sudoify", "docs"), 0o700); err != nil {
			t.Fatalf("MkdirAll cellar docs: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cellar, "bin", "sudoify"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("WriteFile exe: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cellar, "share", "sudoify", "docs", "for-your-ai.md"), []byte("guide"), 0o644); err != nil {
			t.Fatalf("WriteFile guide: %v", err)
		}
		binLink := filepath.Join(brew, "bin", "sudoify")
		shareLink := filepath.Join(brew, "share", "sudoify")
		if err := os.MkdirAll(filepath.Dir(binLink), 0o700); err != nil {
			t.Fatalf("MkdirAll brew bin: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(shareLink), 0o700); err != nil {
			t.Fatalf("MkdirAll brew share: %v", err)
		}
		if err := os.Symlink("../Cellar/sudoify/0.5.0/bin/sudoify", binLink); err != nil {
			t.Fatalf("Symlink bin: %v", err)
		}
		if err := os.Symlink("../Cellar/sudoify/0.5.0/share/sudoify", shareLink); err != nil {
			t.Fatalf("Symlink share: %v", err)
		}
		d.progPath = tellai.ProgramPath("sudoify", filepath.Dir(binLink))
		if d.progPath != binLink {
			t.Fatalf("ProgramPath = %q, want %q", d.progPath, binLink)
		}

		wantGuide := filepath.Join(brew, "share", "sudoify", "docs", "for-your-ai.md")
		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		wantSuffix := "How to use it well: `" + wantGuide + "`."
		if !strings.Contains(stdout.String(), wantSuffix) {
			t.Fatalf("stdout missing %q:\n%s", wantSuffix, stdout.String())
		}
		got, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(got), wantSuffix) {
			t.Fatalf("file missing %q: %q err=%v", wantSuffix, string(got), err)
		}
	})

	t.Run("neither layout omits last sentence", func(t *testing.T) {
		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("\n")
		file := setupClaude(t, d.homeDir)
		d.progPath = filepath.Join(t.TempDir(), "sudoify")

		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if strings.Contains(stdout.String(), "How to use it well:") {
			t.Fatalf("stdout should omit guide sentence: %q", stdout.String())
		}
		got, err := os.ReadFile(file)
		if err != nil || strings.Contains(string(got), "How to use it well:") {
			t.Fatalf("file should omit guide sentence: %q err=%v", string(got), err)
		}
	})

	t.Run("relative argv0 omits last sentence", func(t *testing.T) {
		origDir, err := os.Getwd()
		if err != nil {
			t.Fatalf("Getwd: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(origDir) })

		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "sudoify"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("WriteFile rel exe: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
			t.Fatalf("MkdirAll docs: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, "docs", "for-your-ai.md"), []byte("guide"), 0o644); err != nil {
			t.Fatalf("WriteFile guide: %v", err)
		}
		absRoot := t.TempDir()
		absBin := filepath.Join(absRoot, "bin")
		if err := os.MkdirAll(absBin, 0o700); err != nil {
			t.Fatalf("MkdirAll absBin: %v", err)
		}
		if err := os.WriteFile(filepath.Join(absBin, "sudoify"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("WriteFile abs exe: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(absRoot, "share", "sudoify", "docs"), 0o700); err != nil {
			t.Fatalf("MkdirAll abs docs: %v", err)
		}
		if err := os.WriteFile(filepath.Join(absRoot, "share", "sudoify", "docs", "for-your-ai.md"), []byte("guide"), 0o644); err != nil {
			t.Fatalf("WriteFile abs guide: %v", err)
		}
		if err := os.Chdir(root); err != nil {
			t.Fatalf("Chdir: %v", err)
		}

		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("\n")
		file := setupClaude(t, d.homeDir)
		d.progPath = tellai.ProgramPath("."+string(os.PathSeparator)+"sudoify", absBin)

		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if strings.Contains(stdout.String(), "How to use it well:") {
			t.Fatalf("stdout should omit guide sentence for relative argv0: %q", stdout.String())
		}
		got, err := os.ReadFile(file)
		if err != nil || strings.Contains(string(got), "How to use it well:") {
			t.Fatalf("file should omit guide sentence for relative argv0: %q err=%v", string(got), err)
		}
	})

	t.Run("relative PATH entry omits last sentence", func(t *testing.T) {
		origDir, err := os.Getwd()
		if err != nil {
			t.Fatalf("Getwd: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(origDir) })

		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "relbin"), 0o700); err != nil {
			t.Fatalf("MkdirAll relbin: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, "relbin", "sudoify"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("WriteFile rel exe: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(root, "share", "sudoify", "docs"), 0o700); err != nil {
			t.Fatalf("MkdirAll docs: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, "share", "sudoify", "docs", "for-your-ai.md"), []byte("guide"), 0o644); err != nil {
			t.Fatalf("WriteFile guide: %v", err)
		}
		absBin := filepath.Join(t.TempDir(), "bin")
		if err := os.MkdirAll(absBin, 0o700); err != nil {
			t.Fatalf("MkdirAll absBin: %v", err)
		}
		if err := os.WriteFile(filepath.Join(absBin, "sudoify"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("WriteFile abs exe: %v", err)
		}
		if err := os.Chdir(root); err != nil {
			t.Fatalf("Chdir: %v", err)
		}

		d, stdout, stderr, _, _ := newTestDeps(t, true)
		d.keepDir = filepath.Join(t.TempDir(), "missing")
		d.stdin = strings.NewReader("\n")
		file := setupClaude(t, d.homeDir)
		d.progPath = tellai.ProgramPath("sudoify", "relbin"+string(os.PathListSeparator)+absBin)

		if code := run(context.Background(), nil, d); code != exitOK {
			t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
		}
		if strings.Contains(stdout.String(), "How to use it well:") {
			t.Fatalf("stdout should omit guide sentence for relative PATH: %q", stdout.String())
		}
		got, err := os.ReadFile(file)
		if err != nil || strings.Contains(string(got), "How to use it well:") {
			t.Fatalf("file should omit guide sentence for relative PATH: %q err=%v", string(got), err)
		}
	})
}
