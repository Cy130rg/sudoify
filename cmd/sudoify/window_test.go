package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"sudoify/internal/core"
	"sudoify/internal/keep"
	"sudoify/internal/settings"
)

func TestWindowCmdIgnoresCallerPathAndSetsSession(t *testing.T) {
	evilDir := t.TempDir()
	homeDir := t.TempDir()
	localBin := filepath.Join(homeDir, ".local", "bin")
	if err := os.MkdirAll(localBin, 0o700); err != nil {
		t.Fatalf("MkdirAll(%s): %v", localBin, err)
	}

	markerDir := t.TempDir()
	evilMarker := filepath.Join(markerDir, "evil")
	cleanMarker := filepath.Join(markerDir, "clean")

	writeScript := func(path, marker string) {
		t.Helper()
		body := "#!/bin/sh\necho ran > " + marker + "\n"
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatalf("WriteFile(%s): %v", path, err)
		}
	}

	writeScript(filepath.Join(evilDir, "sudoify-test-win"), evilMarker)
	writeScript(filepath.Join(evilDir, "sudoify-evil-only"), evilMarker)
	cleanProg := filepath.Join(localBin, "sudoify-test-win")
	writeScript(cleanProg, cleanMarker)

	t.Setenv("PATH", evilDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	env := settings.WindowEnv([]string{
		"HOME=" + homeDir,
		"PATH=" + evilDir + ":/usr/bin",
	})

	cmd, err := buildWindowCmd([]string{"sudoify-test-win", "--arg"}, env)
	if err != nil {
		t.Fatalf("buildWindowCmd error = %v", err)
	}
	if cmd.Path != cleanProg {
		t.Fatalf("cmd.Path = %q, want %q", cmd.Path, cleanProg)
	}
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Fatalf("cmd.SysProcAttr.Setsid must be true, got %+v", cmd.SysProcAttr)
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("cmd.Run() error = %v", err)
	}
	if _, err := os.Stat(cleanMarker); err != nil {
		t.Fatalf("expected clean marker to exist: %v", err)
	}
	if _, err := os.Stat(evilMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("evil script ran unexpectedly: stat err = %v", err)
	}

	err = startWindow([]string{"sudoify-evil-only"}, env)
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("startWindow error = %v, want wrapping exec.ErrNotFound", err)
	}
	if _, err := os.Stat(evilMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("evil-only script ran unexpectedly: stat err = %v", err)
	}

	gotExplicit, err := lookPathInEnv(cleanProg, nil)
	if err != nil || gotExplicit != cleanProg {
		t.Fatalf("lookPathInEnv explicit = (%q, %v), want (%q, nil)", gotExplicit, err, cleanProg)
	}

	cmdNilEnv, err := buildWindowCmd([]string{cleanProg}, nil)
	if err != nil {
		t.Fatalf("buildWindowCmd nil env error = %v", err)
	}
	if cmdNilEnv.Env == nil || len(cmdNilEnv.Env) != 0 {
		t.Fatalf("cmdNilEnv.Env = %#v, want non-nil empty slice", cmdNilEnv.Env)
	}
}

func TestWindowCmdEndToEnd(t *testing.T) {
	evilDir := t.TempDir()
	homeDir := t.TempDir()
	localBin := filepath.Join(homeDir, ".local", "bin")
	if err := os.MkdirAll(localBin, 0o700); err != nil {
		t.Fatalf("MkdirAll(%s): %v", localBin, err)
	}
	outDir := t.TempDir()
	evilMarker := filepath.Join(outDir, "evil-ran")
	reportFile := filepath.Join(outDir, "report.txt")

	evilScript := "#!/bin/sh\necho evil > '" + evilMarker + "'\n"
	if err := os.WriteFile(filepath.Join(evilDir, "sudoify-test-win"), []byte(evilScript), 0o755); err != nil {
		t.Fatalf("WriteFile evil: %v", err)
	}

	realScript := `#!/bin/sh
tmp="$3.tmp"
exec 3>"$tmp"
printf 'ARGC=%s\n' "$#" >&3
for a in "$@"; do
  printf 'ARG=%s\n' "$a" >&3
done
if [ -z "$(cat)" ]; then
  printf 'STDIN=DEVNULL\n' >&3
else
  printf 'STDIN=NONEMPTY\n' >&3
fi
if [ -e "/proc/$$/fd/0" ]; then
  printf 'FD0=%s\n' "$(readlink "/proc/$$/fd/0")" >&3
  printf 'FD1=%s\n' "$(readlink "/proc/$$/fd/1")" >&3
  printf 'FD2=%s\n' "$(readlink "/proc/$$/fd/2")" >&3
fi
printf 'OUT_TEST\n' >&1
printf 'ERR_TEST\n' >&2
printf 'ENV_START\n' >&3
env >&3
printf 'ENV_END\n' >&3
exec 3>&-
mv "$tmp" "$3"
`
	if err := os.WriteFile(filepath.Join(localBin, "sudoify-test-win"), []byte(realScript), 0o755); err != nil {
		t.Fatalf("WriteFile real: %v", err)
	}

	t.Setenv("PATH", evilDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	d, stdout, stderr, _, keepDir := newTestDeps(t, false)
	d.startWindow = startWindow
	d.environ = func() []string {
		return []string{
			"HOME=" + homeDir,
			"DISPLAY=:99",
			"PATH=" + evilDir + ":/usr/bin",
			"BASH_FUNC_ls%%=() { echo bad; }",
			"BASH_ENV=/tmp/fake-env",
			"LD_PRELOAD=/tmp/fake-preload.so",
		}
	}

	cfgBody := `{"window_cmd": ["sudoify-test-win", "--mode", "two words", "` + reportFile + `"]}`
	if err := os.WriteFile(d.settingsPath, []byte(cfgBody), 0o600); err != nil {
		t.Fatalf("WriteFile settings: %v", err)
	}

	secretTitle := "SECRET-LIST-TITLE"
	secretCmd := "echo SECRET-COMMAND"
	secretWhy := "SECRET-REASON"
	list := core.List{
		Title: secretTitle,
		From:  "/srv/app",
		Items: []core.Item{{Do: secretCmd, Why: secretWhy}},
	}

	code := keepList(list, d)
	if code != exitOK {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Kept 1 command(s).") {
		t.Fatalf("stdout = %q, expected kept line", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}

	var data []byte
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var err error
		data, err = os.ReadFile(reportFile)
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(data) == 0 {
		t.Fatalf("timed out waiting for window_cmd report %s", reportFile)
	}

	if _, err := os.Stat(evilMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("decoy program in caller PATH ran unexpectedly: %v", err)
	}

	report := string(data)
	var gotArgs []string
	envVars := map[string]string{}
	fds := map[string]string{}
	inEnv := false
	stdinOK := false
	for _, line := range strings.Split(strings.TrimSpace(report), "\n") {
		switch {
		case line == "ENV_START":
			inEnv = true
		case line == "ENV_END":
			inEnv = false
		case inEnv:
			if k, v, ok := strings.Cut(line, "="); ok {
				envVars[k] = v
			}
		case strings.HasPrefix(line, "FD"):
			if k, v, ok := strings.Cut(line, "="); ok {
				fds[k] = v
			}
		case strings.HasPrefix(line, "ARG="):
			gotArgs = append(gotArgs, strings.TrimPrefix(line, "ARG="))
		case line == "STDIN=DEVNULL":
			stdinOK = true
		}
	}

	wantArgs := []string{"--mode", "two words", reportFile}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("args = %q, want %q", gotArgs, wantArgs)
	}
	if !stdinOK {
		t.Fatalf("expected stdin on /dev/null, report:\n%s", report)
	}
	if runtime.GOOS == "linux" {
		for _, fd := range []string{"FD0", "FD1", "FD2"} {
			if fds[fd] != os.DevNull {
				t.Fatalf("%s = %q, want %q; report:\n%s", fd, fds[fd], os.DevNull, report)
			}
		}
	}
	if strings.Contains(stdout.String(), "OUT_TEST") || strings.Contains(stderr.String(), "ERR_TEST") {
		t.Fatalf("child stdout/stderr leaked into parent buffers: out=%q err=%q", stdout.String(), stderr.String())
	}

	for _, forbidden := range []string{"BASH_FUNC_ls%%", "BASH_ENV", "LD_PRELOAD"} {
		if v, exists := envVars[forbidden]; exists {
			t.Fatalf("forbidden env %q=%q leaked to window_cmd", forbidden, v)
		}
	}
	if strings.Contains(envVars["PATH"], evilDir) {
		t.Fatalf("evilDir leaked into window_cmd PATH: %q", envVars["PATH"])
	}
	if envVars["DISPLAY"] != ":99" {
		t.Fatalf("DISPLAY = %q, want :99", envVars["DISPLAY"])
	}
	for _, secret := range []string{secretTitle, secretCmd, secretWhy} {
		if strings.Contains(report, secret) {
			t.Fatalf("list text %q leaked to window_cmd report", secret)
		}
	}

	n, err := keep.Count(keepDir)
	if err != nil || n != 1 {
		t.Fatalf("keep.Count = (%d, %v), want (1, nil)", n, err)
	}
}

func TestWindowCmdMissingProgramKeepsListAndExitsZero(t *testing.T) {
	d, stdout, stderr, _, keepDir := newTestDeps(t, false)
	d.startWindow = startWindow
	cfgBody := `{"window_cmd": ["sudoify-missing-program-xyz", "--arg"]}`
	if err := os.WriteFile(d.settingsPath, []byte(cfgBody), 0o600); err != nil {
		t.Fatalf("WriteFile settings: %v", err)
	}

	list := core.List{
		Title: "Wait for me",
		Items: []core.Item{{Do: "echo kept", Why: "testing"}},
	}
	code := keepList(list, d)
	if code != exitOK {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Kept 1 command(s).") {
		t.Fatalf("stdout = %q, expected kept message", stdout.String())
	}
	msg := stderr.String()
	if msg == "" || strings.Count(msg, "\n") != 1 || !strings.HasSuffix(msg, "\n") {
		t.Fatalf("stderr = %q, want exactly one warning line", msg)
	}

	n, err := keep.Count(keepDir)
	if err != nil || n != 1 {
		t.Fatalf("keep.Count = (%d, %v), want (1, nil)", n, err)
	}
	got, more, ok, err := keep.Next(keepDir)
	if err != nil || !ok || more != 0 {
		t.Fatalf("keep.Next = (%+v, %d, %v, %v), want saved list", got, more, ok, err)
	}
	if got.Title != list.Title || got.From != "/srv/app" || !got.Made.Equal(d.now()) {
		t.Fatalf("saved list = %+v, unexpected fields", got)
	}
}

func TestKeepListMultilineStartWindowErrorIsOneLine(t *testing.T) {
	var stdout, stderr bytes.Buffer
	d := deps{
		stdout:       &stdout,
		stderr:       &stderr,
		keepDir:      filepath.Join(t.TempDir(), "keep"),
		settingsPath: filepath.Join(t.TempDir(), "settings.json"),
		environ:      func() []string { return nil },
		getwd:        func() (string, error) { return "/srv/app", nil },
		now:          time.Now,
		startWindow: func(cmd, env []string) error {
			return errors.New("line one\nline two")
		},
	}
	if err := os.WriteFile(d.settingsPath, []byte(`{"window_cmd":["xterm"]}`), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	code := keepList(core.List{Items: []core.Item{{Do: "echo ok"}}}, d)
	if code != exitOK {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if strings.Count(stderr.String(), "\n") != 1 {
		t.Fatalf("stderr = %q, want single line", stderr.String())
	}
}
