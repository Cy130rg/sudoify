//go:build !darwin

package term

import "os/exec"

// editCmd starts bash's line editor with text to start from.
func editCmd(text, prompt string) *exec.Cmd {
	return exec.Command("/bin/bash", "--norc", "-p", "-c", editScript, "sudoify", text, prompt)
}
