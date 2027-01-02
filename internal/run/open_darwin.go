package run

import "os/exec"

func openerCmd(rawURL string) *exec.Cmd {
	return exec.Command("/usr/bin/open", rawURL)
}
