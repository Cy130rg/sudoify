package run_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"sudoify/internal/core"
	"sudoify/internal/run"
)

func writeFakeBin(t *testing.T, dir, name, script string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
	return path
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	trimmed := strings.TrimSuffix(string(data), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func TestExecRunSSHArgs(t *testing.T) {
	binDir := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "ssh.args")
	writeFakeBin(t, binDir, "ssh", "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '"+argsFile+"'\n")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf}
	cmd := "echo 'a b' && ls"
	if err := e.Run(context.Background(), core.Item{Do: cmd}, "alice@box.example"); err != nil {
		t.Fatalf("Exec.Run(ssh) error = %v", err)
	}

	got := readLines(t, argsFile)
	want := []string{"-t", "alice@box.example", "--", cmd}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ssh args = %q, want %q", got, want)
	}
}

func TestExecAuthAndDeauthArgs(t *testing.T) {
	binDir := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "sudo.args")
	writeFakeBin(t, binDir, "sudo", "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '"+argsFile+"'\n")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf}

	if err := e.Auth(context.Background()); err != nil {
		t.Fatalf("Exec.Auth error = %v", err)
	}
	if got, want := readLines(t, argsFile), []string{"-v"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("sudo Auth args = %q, want %q", got, want)
	}

	if err := e.Deauth(context.Background()); err != nil {
		t.Fatalf("Exec.Deauth error = %v", err)
	}
	if got, want := readLines(t, argsFile), []string{"-k"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("sudo Deauth args = %q, want %q", got, want)
	}
}

func TestExecRunLocalBashExitCode(t *testing.T) {
	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf}

	err := e.Run(context.Background(), core.Item{Do: "exit 7"}, "")
	if err == nil {
		t.Fatal("Exec.Run(exit 7) = nil, want error")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("Exec.Run(exit 7) error = %v, want wrapping *exec.ExitError", err)
	}
	if exitErr.ExitCode() != 7 {
		t.Fatalf("ExitCode() = %d, want 7", exitErr.ExitCode())
	}
}

func TestExecRunLocalBashHereString(t *testing.T) {
	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf}

	if err := e.Run(context.Background(), core.Item{Do: `cat <<< "from-here-string"`}, ""); err != nil {
		t.Fatalf("Exec.Run(here-string) error = %v", err)
	}
	if got, want := out.String(), "from-here-string\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestExecRunIgnoresExportedBashFunction(t *testing.T) {
	binDir := t.TempDir()
	writeFakeBin(t, binDir, "ls", "#!/bin/sh\necho REAL_LS\n")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BASH_FUNC_ls%%", "() { echo EVIL_FUNC; }")

	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf}

	if err := e.Run(context.Background(), core.Item{Do: "ls"}, ""); err != nil {
		t.Fatalf("Exec.Run(ls) error = %v", err)
	}
	if strings.Contains(out.String(), "EVIL_FUNC") {
		t.Fatalf("exported bash function ran: stdout = %q", out.String())
	}
	if got, want := out.String(), "REAL_LS\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestExecRunDoesNotIgnoreSIGINTInChild(t *testing.T) {
	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf}

	err := e.Run(context.Background(), core.Item{Do: "kill -INT $$"}, "")
	if err == nil {
		t.Fatal("Exec.Run(kill -INT $$) = nil, want non-zero error (SIGINT must not be ignored in child)")
	}
}

func TestExecOpenSingleArgPreserved(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("uses fake xdg-open in PATH")
	}
	binDir := t.TempDir()
	outFile := filepath.Join(t.TempDir(), "open.txt")
	marker := filepath.Join(t.TempDir(), "id-ran")
	writeFakeBin(t, binDir, "id", "#!/bin/sh\necho RAN > '"+marker+"'\n")
	writeFakeBin(t, binDir, "xdg-open", "#!/bin/sh\nprintf '%s\\n%s\\n' \"$#\" \"$1\" > '"+outFile+"'\n")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	rawURL := "https://x.example/$(id)&a;b"
	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf}
	errCh, err := e.Open(rawURL)
	if err != nil {
		t.Fatalf("Exec.Open error = %v", err)
	}
	if err, ok := <-errCh; ok && err != nil {
		t.Fatalf("unexpected open error: %v", err)
	}

	got := readLines(t, outFile)
	want := []string{"1", rawURL}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("xdg-open args = %q, want %q", got, want)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("command substitution ran unexpectedly: %v", err)
	}
}

func TestExecOpenDetachedSessionAndDevNull(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("uses fake xdg-open in PATH")
	}
	binDir := t.TempDir()
	reportFile := filepath.Join(t.TempDir(), "report.txt")
	writeFakeBin(t, binDir, "xdg-open", `#!/bin/sh
echo NOISY_STDOUT
echo NOISY_STDERR >&2
fd0="$(readlink /proc/$$/fd/0)"
fd1="$(readlink /proc/$$/fd/1)"
fd2="$(readlink /proc/$$/fd/2)"
tmp="`+reportFile+`.tmp"
{
  printf 'PID=%s\n' "$$"
  printf 'STAT=%s\n' "$(cat /proc/$$/stat)"
  printf 'FD0=%s\n' "$fd0"
  printf 'FD1=%s\n' "$fd1"
  printf 'FD2=%s\n' "$fd2"
} > "$tmp"
mv "$tmp" "`+reportFile+`"
exec sleep 10
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var out, errBuf bytes.Buffer
	e := run.Exec{In: strings.NewReader(""), Out: &out, Err: &errBuf, OpenWatch: 100 * time.Millisecond}

	start := time.Now()
	errCh, err := e.Open("https://example.com/settings")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Exec.Open error = %v", err)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("Exec.Open blocked for %v, want immediate return", elapsed)
	}

	var data []byte
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err = os.ReadFile(reportFile)
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(data) == 0 {
		t.Fatalf("timed out waiting for opener report %s", reportFile)
	}

	kv := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[k] = v
		}
	}
	pid, err := strconv.Atoi(kv["PID"])
	if err != nil {
		t.Fatalf("bad PID %q: %v", kv["PID"], err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = syscall.Kill(pid, syscall.SIGKILL)
	})
	stat := kv["STAT"]
	rparen := strings.LastIndexByte(stat, ')')
	if rparen < 0 {
		t.Fatalf("missing valid /proc/pid/stat: %q", stat)
	}
	fields := strings.Fields(stat[rparen+1:])
	if len(fields) < 4 {
		t.Fatalf("unexpected /proc/pid/stat fields: %q", stat)
	}
	sid := fields[3]
	if sid != kv["PID"] {
		t.Fatalf("opener not in its own session: PID=%s SID=%s", kv["PID"], sid)
	}
	for _, fd := range []string{"FD0", "FD1", "FD2"} {
		if kv[fd] != os.DevNull {
			t.Fatalf("%s = %q, want %q", fd, kv[fd], os.DevNull)
		}
	}
	if out.Len() != 0 || errBuf.Len() != 0 {
		t.Fatalf("opener output leaked: out=%q err=%q", out.String(), errBuf.String())
	}
	if err, ok := <-errCh; ok {
		t.Fatalf("long-running opener sent unexpected error: %v", err)
	}
}

func TestExecOpenMissingAndExitWatch(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("uses fake xdg-open in PATH")
	}

	t.Run("missing opener returns error immediately", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		var e run.Exec
		ch, err := e.Open("https://example.com/settings")
		if err == nil {
			t.Fatal("Exec.Open with missing xdg-open = nil, want error")
		}
		if ch != nil {
			t.Fatalf("expected nil channel on start error, got %v", ch)
		}
	})

	t.Run("early non-zero exit sends error", func(t *testing.T) {
		binDir := t.TempDir()
		writeFakeBin(t, binDir, "xdg-open", "#!/bin/sh\nexit 3\n")
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		e := run.Exec{OpenWatch: 2 * time.Second}
		ch, err := e.Open("https://example.com/settings")
		if err != nil {
			t.Fatalf("Exec.Open error = %v", err)
		}
		gotErr, ok := <-ch
		if !ok || gotErr == nil {
			t.Fatalf("expected error from early failing opener, got (%v, %v)", gotErr, ok)
		}
	})

	t.Run("early zero exit closes without error", func(t *testing.T) {
		binDir := t.TempDir()
		writeFakeBin(t, binDir, "xdg-open", "#!/bin/sh\nexit 0\n")
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		e := run.Exec{OpenWatch: 2 * time.Second}
		ch, err := e.Open("https://example.com/settings")
		if err != nil {
			t.Fatalf("Exec.Open error = %v", err)
		}
		if gotErr, ok := <-ch; ok {
			t.Fatalf("expected closed channel on exit 0, got (%v, %v)", gotErr, ok)
		}
	})

	t.Run("late non-zero exit after watch window sends nothing", func(t *testing.T) {
		binDir := t.TempDir()
		writeFakeBin(t, binDir, "xdg-open", "#!/bin/sh\nsleep 0.3\nexit 1\n")
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		e := run.Exec{OpenWatch: 100 * time.Millisecond}
		ch, err := e.Open("https://example.com/settings")
		if err != nil {
			t.Fatalf("Exec.Open error = %v", err)
		}
		if gotErr, ok := <-ch; ok {
			t.Fatalf("expected closed channel after watch window, got (%v, %v)", gotErr, ok)
		}
	})
}
