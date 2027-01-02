//go:build !darwin

package run

import "os/exec"

func openerCmd(rawURL string) *exec.Cmd {
	return exec.Command("xdg-open", rawURL)
}
