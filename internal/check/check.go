package check

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"sudoify/internal/core"
)

// List validates whether list may be shown and run.
//
// Checks run in order and return on the first fault:
//  1. The list must contain at least one command.
//  2. Every command must be non-empty (not empty or only spaces), contain
//     only printable ASCII characters (' ' to '~'), and have no run of three
//     or more consecutive spaces (including inside quotes).
//  3. The title and each reason must be valid UTF-8 with no control characters
//     (Cc), no format characters (Cf), no line separators (Zl), and no
//     paragraph separators (Zp).
//  4. A non-empty host must match
//     ^(?:[A-Za-z0-9_][A-Za-z0-9_.-]*@)?[A-Za-z0-9][A-Za-z0-9.-]*$ over the
//     whole string.
//
// All offending characters are escaped and hosts are quoted with %q; raw
// untrusted text is never placed in an error.
func List(list core.List) error {
	if len(list.Items) == 0 {
		return errors.New("the list has no commands")
	}

	for i, item := range list.Items {
		if err := checkCommand(i+1, item.Do); err != nil {
			return err
		}
	}

	if err := checkText("the title", list.Title); err != nil {
		return err
	}
	for i, item := range list.Items {
		if err := checkText(fmt.Sprintf("reason %d", i+1), item.Why); err != nil {
			return err
		}
	}

	if list.Host != "" && !validHost(list.Host) {
		return fmt.Errorf("the host: %q is not a valid host", list.Host)
	}

	return nil
}

func checkCommand(n int, cmd string) error {
	if strings.Trim(cmd, " ") == "" {
		return fmt.Errorf("command %d: it is empty", n)
	}
	spaces := 0
	for pos := 0; pos < len(cmd); {
		r, size := utf8.DecodeRuneInString(cmd[pos:])
		if r == utf8.RuneError && size == 1 {
			return fmt.Errorf("command %d: it has '\\x%02x', outside printable ASCII", n, cmd[pos])
		}
		if r == '\t' {
			return fmt.Errorf("command %d: it has a tab", n)
		}
		if r == '\n' {
			return fmt.Errorf("command %d: it has a newline", n)
		}
		if r < ' ' || r > '~' {
			return fmt.Errorf("command %d: it has %s, outside printable ASCII", n, strconv.QuoteRuneToASCII(r))
		}
		if r == ' ' {
			spaces++
			if spaces >= 3 {
				return fmt.Errorf("command %d: it has a run of 3 or more spaces", n)
			}
		} else {
			spaces = 0
		}
		pos += size
	}
	return nil
}

func checkText(label, s string) error {
	for pos := 0; pos < len(s); {
		r, size := utf8.DecodeRuneInString(s[pos:])
		if r == utf8.RuneError && size == 1 {
			return fmt.Errorf("%s: it has invalid UTF-8 byte '\\x%02x'", label, s[pos])
		}
		if unicode.Is(unicode.Cc, r) {
			return fmt.Errorf("%s: it has control character %s", label, strconv.QuoteRuneToASCII(r))
		}
		if unicode.Is(unicode.Cf, r) {
			return fmt.Errorf("%s: it has format character %s", label, strconv.QuoteRuneToASCII(r))
		}
		if unicode.Is(unicode.Zl, r) {
			return fmt.Errorf("%s: it has line separator %s", label, strconv.QuoteRuneToASCII(r))
		}
		if unicode.Is(unicode.Zp, r) {
			return fmt.Errorf("%s: it has paragraph separator %s", label, strconv.QuoteRuneToASCII(r))
		}
		pos += size
	}
	return nil
}

func validHost(host string) bool {
	user, rest, hasAt := strings.Cut(host, "@")
	name := host
	if hasAt {
		if !validUser(user) {
			return false
		}
		name = rest
	}
	return validHostName(name)
}

func validUser(s string) bool {
	if s == "" || !isWordChar(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isWordChar(s[i]) && s[i] != '.' && s[i] != '-' {
			return false
		}
	}
	return true
}

func validHostName(s string) bool {
	if s == "" || !isAlphaNum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isAlphaNum(s[i]) && s[i] != '.' && s[i] != '-' {
			return false
		}
	}
	return true
}

func isAlphaNum(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func isWordChar(b byte) bool {
	return isAlphaNum(b) || b == '_'
}
