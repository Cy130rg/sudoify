package settings_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sudoify/internal/settings"
)

func TestPath(t *testing.T) {
	t.Run("uses XDG_CONFIG_HOME", func(t *testing.T) {
		got, err := settings.Path(func(k string) string {
			if k == "XDG_CONFIG_HOME" {
				return "/tmp/cfg"
			}
			return ""
		}, "/tmp/home")
		if err != nil {
			t.Fatalf("Path error = %v", err)
		}
		want := filepath.Join("/tmp/cfg", "sudoify", "settings.json")
		if got != want {
			t.Fatalf("Path = %q, want %q", got, want)
		}
	})

	t.Run("falls back to home", func(t *testing.T) {
		got, err := settings.Path(func(string) string { return "" }, "/tmp/home")
		if err != nil {
			t.Fatalf("Path error = %v", err)
		}
		want := filepath.Join("/tmp/home", ".config", "sudoify", "settings.json")
		if got != want {
			t.Fatalf("Path = %q, want %q", got, want)
		}
	})
}

func TestLoad(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist.json")
		cfg, err := settings.Load(missing)
		if err != nil {
			t.Fatalf("Load(missing) error = %v, want nil", err)
		}
		if len(cfg.WindowCmd) != 0 {
			t.Fatalf("Load(missing) = %+v, want empty", cfg)
		}
	})

	t.Run("good file", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(p, []byte(`{"window_cmd": ["xterm", "-e", "sudoify"]}`), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		cfg, err := settings.Load(p)
		if err != nil {
			t.Fatalf("Load(good) error = %v", err)
		}
		want := []string{"xterm", "-e", "sudoify"}
		if !reflect.DeepEqual(cfg.WindowCmd, want) {
			t.Fatalf("WindowCmd = %v, want %v", cfg.WindowCmd, want)
		}
	})

	t.Run("empty object", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(p, []byte(`{}`), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		cfg, err := settings.Load(p)
		if err != nil {
			t.Fatalf("Load(empty) error = %v", err)
		}
		if len(cfg.WindowCmd) != 0 {
			t.Fatalf("WindowCmd = %v, want empty", cfg.WindowCmd)
		}
	})

	t.Run("unknown key", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(p, []byte(`{"window_cmd": ["xterm"], "extra": true}`), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		_, err := settings.Load(p)
		if err == nil {
			t.Fatal("Load(unknown key) expected error, got nil")
		}
		if !strings.Contains(err.Error(), "extra") {
			t.Fatalf("error %q must name unknown key %q", err.Error(), "extra")
		}
	})

	invalidCases := []struct {
		name string
		body string
	}{
		{name: "string", body: `{"window_cmd": "xterm"}`},
		{name: "number", body: `{"window_cmd": 42}`},
		{name: "object", body: `{"window_cmd": {}}`},
		{name: "null", body: `{"window_cmd": null}`},
		{name: "mixed array", body: `{"window_cmd": ["xterm", 1]}`},
		{name: "array with null", body: `{"window_cmd": ["xterm", null]}`},
		{name: "empty program", body: `{"window_cmd": [""]}`},
		{name: "top-level null", body: `null`},
		{name: "trailing data", body: `{} {}`},
	}

	for _, tc := range invalidCases {
		t.Run("invalid window_cmd/"+tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(p, []byte(tc.body), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			if _, err := settings.Load(p); err == nil {
				t.Fatalf("Load(%s) expected error, got nil", tc.body)
			}
		})
	}
}

func TestWindowEnv(t *testing.T) {
	input := []string{
		"HOME=/home/example",
		"USER=example",
		"LOGNAME=example",
		"SHELL=/bin/sh",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"TERM=xterm-256color",
		"DISPLAY=:0",
		"WAYLAND_DISPLAY=wayland-0",
		"XAUTHORITY=/tmp/xauth",
		"XDG_RUNTIME_DIR=/run/user/1000",
		"XDG_STATE_HOME=/tmp/state",
		"XDG_CONFIG_HOME=/tmp/config",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus",
		"PATH=/tmp/evil:/usr/bin",
		"BASH_FUNC_ls%%=() { echo pwned; }",
		"BASH_ENV=/tmp/evil.sh",
		"LD_PRELOAD=/tmp/evil.so",
		"LC_bad=nope",
	}

	got := settings.WindowEnv(input)
	env := make(map[string]string, len(got))
	for _, entry := range got {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("entry without '=': %q", entry)
		}
		env[k] = v
	}

	forbidden := []string{"BASH_FUNC_ls%%", "BASH_ENV", "LD_PRELOAD", "LC_bad"}
	for _, k := range forbidden {
		if v, exists := env[k]; exists {
			t.Errorf("forbidden variable %q leaked into WindowEnv with value %q", k, v)
		}
	}

	allowed := map[string]string{
		"DISPLAY":                  ":0",
		"HOME":                     "/home/example",
		"USER":                     "example",
		"LOGNAME":                  "example",
		"SHELL":                    "/bin/sh",
		"LANG":                     "C.UTF-8",
		"LC_ALL":                   "C.UTF-8",
		"TERM":                     "xterm-256color",
		"WAYLAND_DISPLAY":          "wayland-0",
		"XAUTHORITY":               "/tmp/xauth",
		"XDG_RUNTIME_DIR":          "/run/user/1000",
		"XDG_STATE_HOME":           "/tmp/state",
		"XDG_CONFIG_HOME":          "/tmp/config",
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus",
	}
	for k, want := range allowed {
		if env[k] != want {
			t.Errorf("env[%q] = %q, want %q", k, env[k], want)
		}
	}

	wantPath := "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:/home/example/.local/bin"
	if env["PATH"] != wantPath {
		t.Errorf("env[PATH] = %q, want %q", env["PATH"], wantPath)
	}

	t.Run("no HOME omits local bin", func(t *testing.T) {
		out := settings.WindowEnv([]string{"DISPLAY=:1", "PATH=/tmp/custom"})
		want := []string{
			"DISPLAY=:1",
			"PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
		}
		if !reflect.DeepEqual(out, want) {
			t.Fatalf("WindowEnv = %v, want %v", out, want)
		}
	})
}
