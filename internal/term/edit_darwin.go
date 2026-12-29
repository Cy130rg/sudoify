package term

import (
	"os/exec"
	"strings"
)

// editCmd starts zsh's line editor: the bash that comes with macOS is 3.2,
// whose read has no -i for text to start from.
func editCmd(text, prompt string) *exec.Cmd {
	return exec.Command("/bin/zsh", "-f", "-c", `x=$1; vared -e -p "$2" x && printf %s "$x" >&3`,
		"sudoify", text, strings.ReplaceAll(prompt, "%", "%%"))
}
