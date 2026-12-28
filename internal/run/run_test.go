package run_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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
