// Package settings reads the optional single-key settings file and builds the
// clean environment passed to window_cmd.
//
// Purpose: load $XDG_CONFIG_HOME/sudoify/settings.json (or
// ~/.config/sudoify/settings.json) with only the window_cmd key, and build a
// minimal environment via WindowEnv so caller-planted functions or PATH entries
// cannot hijack what runs inside a newly opened window.
//
// Must never: use a config library, pass caller PATH or shell-hook variables
// to window_cmd, run window_cmd through a shell, or silently ignore unknown
// keys.
//
// How to test: go test ./internal/settings.
package settings
