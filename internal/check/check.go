package check

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"sudoify/internal/core"
)

const maxPageLen = 2000

// List validates whether list may be shown and run.
//
// Checks run in order and return on the first fault:
//  1. The list must contain at least one command or page step.
//  2. Every command must be non-empty (not empty or only spaces), contain
//     only printable ASCII characters (' ' to '~'), and have no run of three
//     or more consecutive spaces (including inside quotes).
//     Every page step must have no Do command, a valid https:// URL (printable
//     ASCII without spaces, at most 2000 bytes, with a host, no userinfo before
//     the host, and none of \, ', ", `, <, or >), and at least one step.
//  3. The title, each reason, and each page direction must be valid UTF-8 with
//     no control characters (Cc), no format characters (Cf), no line
//     separators (Zl), and no paragraph separators (Zp). Each page direction
//     must also be non-empty (not empty or only whitespace).
//  4. A non-empty host must match
//     ^(?:[A-Za-z0-9_][A-Za-z0-9_.-]*@)?[A-Za-z0-9][A-Za-z0-9.-]*$ over the
//     whole string, and --host may not be combined with any page step.
//
// All offending characters are escaped and hosts are quoted with %q; raw
// untrusted text and URLs are never placed in an error.
func List(list core.List) error {
	if len(list.Items) == 0 {
		return errors.New("the list has no commands")
	}

	hasPage := false
	for i, item := range list.Items {
		if item.Do != "" && (item.Page != "" || len(item.Steps) > 0) {
			return fmt.Errorf("step %d: cannot have both command and page", i+1)
		}
		if item.Page != "" || len(item.Steps) > 0 {
			hasPage = true
			if err := checkPage(i+1, item.Page); err != nil {
				return err
			}
			if len(item.Steps) == 0 {
				return fmt.Errorf("page %d: it has no steps", i+1)
			}
			continue
		}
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
		for j, step := range item.Steps {
			label := fmt.Sprintf("page %d, direction %d", i+1, j+1)
			if err := checkText(label, step); err != nil {
				return err
			}
			if strings.TrimSpace(step) == "" {
				return fmt.Errorf("%s: it is empty", label)
			}
		}
	}

	if list.Host != "" {
		if !validHost(list.Host) {
			return fmt.Errorf("the host: %q is not a valid host", list.Host)
		}
		if hasPage {
			return errors.New("--page cannot be used with --host")
		}
	}

	return nil
}

func checkPage(n int, raw string) error {
	if raw == "" {
		return fmt.Errorf("page %d: it is empty", n)
	}
	if len(raw) > maxPageLen {
		return fmt.Errorf("page %d: address is longer than %d characters", n, maxPageLen)
	}
	for pos := 0; pos < len(raw); {
		r, size := utf8.DecodeRuneInString(raw[pos:])
		if r == utf8.RuneError && size == 1 {
			return fmt.Errorf("page %d: address has '\\x%02x', outside printable ASCII", n, raw[pos])
		}
		if r == ' ' {
			return fmt.Errorf("page %d: address has a space", n)
		}
		if r < ' ' || r > '~' {
			return fmt.Errorf("page %d: address has %s, outside printable ASCII", n, strconv.QuoteRuneToASCII(r))
		}
		if r == '\\' || r == '\'' || r == '"' || r == '`' || r == '<' || r == '>' {
			return fmt.Errorf("page %d: address has refused character %s", n, strconv.QuoteRuneToASCII(r))
		}
		pos += size
	}
	if !strings.HasPrefix(raw, "https://") {
		return fmt.Errorf("page %d: address must start with \"https://\"", n)
	}
	rest := raw[len("https://"):]
	authority := rest
	if idx := strings.IndexAny(rest, "/?#"); idx >= 0 {
		authority = rest[:idx]
	}
	if strings.Contains(authority, "@") {
		return fmt.Errorf("page %d: address must not have a name before the host", n)
	}
	if authority == "" {
		return fmt.Errorf("page %d: address has no host", n)
	}
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		if end < 0 {
			return fmt.Errorf("page %d: address has an invalid host", n)
		}
		addr, err := netip.ParseAddr(authority[1:end])
		if err != nil || !addr.Is6() {
			return fmt.Errorf("page %d: address has an invalid host", n)
		}
		tail := authority[end+1:]
		if tail != "" {
			if !strings.HasPrefix(tail, ":") || !validPort(tail[1:]) {
				return fmt.Errorf("page %d: address has an invalid port", n)
			}
		}
		return nil
	}
	host, port, hasPort := strings.Cut(authority, ":")
	if host == "" {
		return fmt.Errorf("page %d: address has no host", n)
	}
	if !validHostName(host) {
		return fmt.Errorf("page %d: address has an invalid host", n)
	}
	if hasPort && !validPort(port) {
		return fmt.Errorf("page %d: address has an invalid port", n)
	}
	return nil
}

func validPort(s string) bool {
	if len(s) == 0 || len(s) > 5 {
		return false
	}
	v := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		v = v*10 + int(s[i]-'0')
	}
	return v >= 1 && v <= 65535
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
