package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const fixedBasePath = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// Settings holds the optional configuration loaded from settings.json.
type Settings struct {
	// WindowCmd is an optional program and its arguments started directly
	// (without a shell and without any text from the list) when sudoify keeps
	// a list without a terminal.
	WindowCmd []string
}

// Path computes the settings file path from getenv and home:
// $XDG_CONFIG_HOME/sudoify/settings.json when set, else
// <home>/.config/sudoify/settings.json.
func Path(getenv func(string) string, home string) (string, error) {
	if xdg := getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "sudoify", "settings.json"), nil
	}
	if home == "" {
		return "", errors.New("resolve settings path: empty home directory")
	}
	return filepath.Join(home, ".config", "sudoify", "settings.json"), nil
}

// DefaultPath returns the default settings file path for the current user.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		if os.Getenv("XDG_CONFIG_HOME") == "" {
			return "", fmt.Errorf("resolve settings path: %w", err)
		}
	}
	return Path(os.Getenv, home)
}

// Load reads and parses settings.json from path. A missing file is not an
// error and returns a zero Settings.
func Load(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Settings{}, nil
		}
		return Settings{}, fmt.Errorf("read settings %q: %w", path, err)
	}
	cfg, err := Parse(data)
	if err != nil {
		return Settings{}, fmt.Errorf("parse settings %q: %w", path, err)
	}
	return cfg, nil
}

// Parse decodes a JSON settings document containing only the optional
// window_cmd key. Unknown keys return an error naming the key.
func Parse(data []byte) (Settings, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var raw map[string]json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return Settings{}, fmt.Errorf("decode settings object: %w", err)
	}
	if raw == nil {
		return Settings{}, errors.New("decode settings object: expected JSON object, got null")
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return Settings{}, errors.New("decode settings object: unexpected trailing data")
	}

	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var cfg Settings
	for _, k := range keys {
		if k != "window_cmd" {
			return Settings{}, fmt.Errorf("unknown settings key %q", k)
		}
		cmd, err := decodeStringSlice(raw[k])
		if err != nil {
			return Settings{}, fmt.Errorf("invalid window_cmd: %w", err)
		}
		cfg.WindowCmd = cmd
	}
	return cfg, nil
}

func decodeStringSlice(raw json.RawMessage) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, errors.New("expected a list of strings")
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(trimmed, &elems); err != nil {
		return nil, fmt.Errorf("expected a list of strings: %w", err)
	}
	out := make([]string, 0, len(elems))
	for i, elem := range elems {
		et := bytes.TrimSpace(elem)
		if len(et) == 0 || et[0] != '"' {
			return nil, fmt.Errorf("element %d must be a string", i)
		}
		var s string
		if err := json.Unmarshal(et, &s); err != nil {
			return nil, fmt.Errorf("element %d must be a string: %w", i, err)
		}
		out = append(out, s)
	}
	if len(out) > 0 && out[0] == "" {
		return nil, errors.New("program name must not be empty")
	}
	return out, nil
}

// WindowEnv returns a clean environment slice for starting window_cmd without
// mutating environ.
//
// Only HOME, USER, LOGNAME, SHELL, LANG, LC_*, TERM, DISPLAY, WAYLAND_DISPLAY,
// XAUTHORITY, XDG_RUNTIME_DIR, XDG_STATE_HOME, XDG_CONFIG_HOME, and
// DBUS_SESSION_BUS_ADDRESS are passed through.
// PATH is always replaced with /usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin
// plus $HOME/.local/bin when HOME is non-empty and contains no ':'.
func WindowEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+1)
	home := ""
	for _, entry := range environ {
		key, val, ok := strings.Cut(entry, "=")
		if !ok || !isAllowedWindowKey(key) {
			continue
		}
		if key == "HOME" {
			home = val
		}
		out = append(out, entry)
	}

	pathVal := fixedBasePath
	if home != "" && !strings.ContainsRune(home, ':') {
		pathVal = fixedBasePath + ":" + home + "/.local/bin"
	}
	out = append(out, "PATH="+pathVal)
	return out
}

func isAllowedWindowKey(key string) bool {
	switch key {
	case "HOME",
		"USER",
		"LOGNAME",
		"SHELL",
		"LANG",
		"TERM",
		"DISPLAY",
		"WAYLAND_DISPLAY",
		"XAUTHORITY",
		"XDG_RUNTIME_DIR",
		"XDG_STATE_HOME",
		"XDG_CONFIG_HOME",
		"DBUS_SESSION_BUS_ADDRESS":
		return true
	}
	if !strings.HasPrefix(key, "LC_") {
		return false
	}
	suffix := key[len("LC_"):]
	if suffix == "" {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		c := suffix[i]
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isUpper && !isDigit && c != '_' {
			return false
		}
	}
	return true
}
