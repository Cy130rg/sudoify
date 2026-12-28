package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func lookPathInEnv(file string, env []string) (string, error) {
	if file == "" {
		return "", fmt.Errorf("%q: %w", file, exec.ErrNotFound)
	}
	if strings.ContainsRune(file, os.PathSeparator) {
		return file, nil
	}
	var pathEnv string
	for _, entry := range env {
		if v, ok := strings.CutPrefix(entry, "PATH="); ok {
			pathEnv = v
		}
	}
	if pathEnv == "" {
		return "", fmt.Errorf("%q: %w", file, exec.ErrNotFound)
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		candidate := filepath.Join(dir, file)
		fi, err := os.Stat(candidate)
		if err != nil {
			continue
		}
		if fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%q: %w", file, exec.ErrNotFound)
}

func buildWindowCmd(cmd, env []string) (*exec.Cmd, error) {
	if len(cmd) == 0 || cmd[0] == "" {
		return nil, errors.New("window_cmd program name must not be empty")
	}
	prog, err := lookPathInEnv(cmd[0], env)
	if err != nil {
		return nil, fmt.Errorf("resolve window_cmd %q: %w", cmd[0], err)
	}
	args := make([]string, len(cmd))
	copy(args, cmd)
	cleanEnv := make([]string, len(env))
	copy(cleanEnv, env)
	return &exec.Cmd{
		Path:        prog,
		Args:        args,
		Env:         cleanEnv,
		SysProcAttr: &syscall.SysProcAttr{Setsid: true},
	}, nil
}

func startWindow(cmd, env []string) error {
	c, err := buildWindowCmd(cmd, env)
	if err != nil {
		return err
	}
	devNullIn, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		return fmt.Errorf("open %s for window_cmd %q: %w", os.DevNull, cmd[0], err)
	}
	defer func() { _ = devNullIn.Close() }()

	devNullOut, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("open %s for window_cmd %q: %w", os.DevNull, cmd[0], err)
	}
	defer func() { _ = devNullOut.Close() }()

	c.Stdin = devNullIn
	c.Stdout = devNullOut
	c.Stderr = devNullOut

	if err := c.Start(); err != nil {
		return fmt.Errorf("start window_cmd %q: %w", cmd[0], err)
	}
	if c.Process != nil {
		_ = c.Process.Release()
	}
	return nil
}
