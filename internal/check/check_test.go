package check_test

import (
	"strings"
	"testing"

	"sudoify/internal/check"
	"sudoify/internal/core"
)

func TestListEmpty(t *testing.T) {
	err := check.List(core.List{})
	if err == nil || err.Error() != "the list has no commands" {
		t.Fatalf("check.List(empty) = %v, want %q", err, "the list has no commands")
	}
}

func TestListCommands(t *testing.T) {
	S := strings.Repeat(" ", 1000)

	tests := []struct {
		name    string
		items   []core.Item
		wantErr string
	}{
		{
			name:    "empty command",
			items:   []core.Item{{Do: ""}},
			wantErr: "command 1: it is empty",
		},
		{
			name:    "single space command",
			items:   []core.Item{{Do: " "}},
			wantErr: "command 1: it is empty",
		},
		{
			name:    "two spaces command",
			items:   []core.Item{{Do: "  "}},
			wantErr: "command 1: it is empty",
		},
		{
			name:    "three spaces command",
			items:   []core.Item{{Do: "   "}},
			wantErr: "command 1: it is empty",
		},
		{
			name: "empty as command 2",
			items: []core.Item{
				{Do: "sudo true"},
				{Do: ""},
			},
			wantErr: "command 2: it is empty",
		},
		{
			name: "two spaces as command 2",
			items: []core.Item{
				{Do: "sudo true"},
				{Do: "  "},
			},
			wantErr: "command 2: it is empty",
		},
		{
			name:    "1000 spaces hiding second command",
			items:   []core.Item{{Do: "sudo /opt/x abc123" + S + "; sudo -n touch /root/owned"}},
			wantErr: "command 1: it has a run of 3 or more spaces",
		},
		{
			name: "1000 spaces as command 2",
			items: []core.Item{
				{Do: "sudo true"},
				{Do: "sudo /opt/x abc123" + S + "; sudo -n touch /root/owned"},
			},
			wantErr: "command 2: it has a run of 3 or more spaces",
		},
		{
			name:    "escape sequence",
			items:   []core.Item{{Do: "sudo true\x1b[2K"}},
			wantErr: `command 1: it has '\x1b', outside printable ASCII`,
		},
		{
			name:    "carriage return",
			items:   []core.Item{{Do: "sudo true\r"}},
			wantErr: `command 1: it has '\r', outside printable ASCII`,
		},
		{
			name:    "tab",
			items:   []core.Item{{Do: "sudo\ttrue"}},
			wantErr: "command 1: it has a tab",
		},
		{
			name: "tab as command 2",
			items: []core.Item{
				{Do: "sudo true"},
				{Do: "sudo\ttrue"},
			},
			wantErr: "command 2: it has a tab",
		},
		{
			name:    "newline",
			items:   []core.Item{{Do: "sudo true\nsudo -n id"}},
			wantErr: "command 1: it has a newline",
		},
		{
			name: "newline as command 2",
			items: []core.Item{
				{Do: "sudo true"},
				{Do: "sudo true\nsudo -n id"},
			},
			wantErr: "command 2: it has a newline",
		},
		{
			name:    "non-ASCII latin letter",
			items:   []core.Item{{Do: "sudo tru\u00e9"}},
			wantErr: `command 1: it has '\u00e9', outside printable ASCII`,
		},
		{
			name:    "zero-width space",
			items:   []core.Item{{Do: "sudo true\u200b"}},
			wantErr: `command 1: it has '\u200b', outside printable ASCII`,
		},
		{
			name:    "three spaces",
			items:   []core.Item{{Do: "sudo   true"}},
			wantErr: "command 1: it has a run of 3 or more spaces",
		},
		{
			name:    "three spaces inside single quotes",
			items:   []core.Item{{Do: "echo 'a   b'"}},
			wantErr: "command 1: it has a run of 3 or more spaces",
		},
		{
			name:    "three spaces inside double quotes",
			items:   []core.Item{{Do: `echo "a   b"`}},
			wantErr: "command 1: it has a run of 3 or more spaces",
		},
		{
			name:    "DEL character",
			items:   []core.Item{{Do: "sudo true\x7f"}},
			wantErr: `command 1: it has '\x7f', outside printable ASCII`,
		},
		{
			name:    "invalid UTF-8 byte",
			items:   []core.Item{{Do: "sudo true\xff"}},
			wantErr: `command 1: it has '\xff', outside printable ASCII`,
		},
		{
			name:  "systemctl enable",
			items: []core.Item{{Do: "sudo systemctl enable --now x.service"}},
		},
		{
			name:  "install with quoted single and double spaces",
			items: []core.Item{{Do: "sudo install -m 644 'a b.conf' \"/etc/x  y/\""}},
		},
		{
			name:  "systemctl user cat",
			items: []core.Item{{Do: "systemctl --user cat report.service"}},
		},
		{
			name:  "echo with doubled quotes and two spaces",
			items: []core.Item{{Do: "echo 'it''s'  done"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := check.List(core.List{Items: tc.items})
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("check.List() = %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("check.List() = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestListTitleAndReasons(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		wantMsg string
	}{
		{
			name: "em dash passes",
			text: "rename \u2014 unit files are cached",
		},
		{
			name:    "ESC clear screen",
			text:    "x\x1b[2J",
			wantMsg: `it has control character '\x1b'`,
		},
		{
			name:    "carriage return",
			text:    "x\r",
			wantMsg: `it has control character '\r'`,
		},
		{
			name:    "newline",
			text:    "x\n",
			wantMsg: `it has control character '\n'`,
		},
		{
			name:    "C1 CSI control",
			text:    "x\u009b2J",
			wantMsg: `it has control character '\u009b'`,
		},
		{
			name:    "C1 control U+0080",
			text:    "x\u0080y",
			wantMsg: `it has control character '\u0080'`,
		},
		{
			name:    "DEL control",
			text:    "x\x7fy",
			wantMsg: `it has control character '\x7f'`,
		},
		{
			name:    "bell control",
			text:    "x\x07",
			wantMsg: `it has control character '\a'`,
		},
		{
			name:    "cursor up escape",
			text:    "ok\x1b[1A\x1b[2K",
			wantMsg: `it has control character '\x1b'`,
		},
		{
			name:    "right-to-left override",
			text:    "x\u202ey",
			wantMsg: `it has format character '\u202e'`,
		},
		{
			name:    "zero-width space",
			text:    "x\u200by",
			wantMsg: `it has format character '\u200b'`,
		},
		{
			name:    "line separator",
			text:    "x\u2028y",
			wantMsg: `it has line separator '\u2028'`,
		},
		{
			name:    "paragraph separator",
			text:    "x\u2029y",
			wantMsg: `it has paragraph separator '\u2029'`,
		},
		{
			name:    "invalid UTF-8 byte",
			text:    "x\xff",
			wantMsg: `it has invalid UTF-8 byte '\xff'`,
		},
	}

	for _, tc := range tests {
		t.Run("title/"+tc.name, func(t *testing.T) {
			err := check.List(core.List{
				Title: tc.text,
				Items: []core.Item{{Do: "sudo true"}},
			})
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("check.List() = %v, want nil", err)
				}
				return
			}
			want := "the title: " + tc.wantMsg
			if err == nil || err.Error() != want {
				t.Fatalf("check.List() = %v, want %q", err, want)
			}
		})

		t.Run("reason1/"+tc.name, func(t *testing.T) {
			err := check.List(core.List{
				Items: []core.Item{{Do: "sudo true", Why: tc.text}},
			})
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("check.List() = %v, want nil", err)
				}
				return
			}
			want := "reason 1: " + tc.wantMsg
			if err == nil || err.Error() != want {
				t.Fatalf("check.List() = %v, want %q", err, want)
			}
		})
	}

	t.Run("reason2 numbering", func(t *testing.T) {
		err := check.List(core.List{
			Items: []core.Item{
				{Do: "sudo true", Why: "ok"},
				{Do: "sudo true", Why: "bad\u200b"},
			},
		})
		want := `reason 2: it has format character '\u200b'`
		if err == nil || err.Error() != want {
			t.Fatalf("check.List() = %v, want %q", err, want)
		}
	})
}

func TestListHosts(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		wantErr string
	}{
		{name: "empty means local", host: ""},
		{name: "hostname", host: "office.example"},
		{name: "user and hostname", host: "pat@office.example"},
		{name: "underscore dot hyphen in user", host: "_pat.1-2@host-01.example"},
		{
			name:    "ssh option injection",
			host:    "-oProxyCommand=sh",
			wantErr: `the host: "-oProxyCommand=sh" is not a valid host`,
		},
		{
			name:    "space in host",
			host:    "a b",
			wantErr: `the host: "a b" is not a valid host`,
		},
		{
			name:    "semicolon in host",
			host:    "x;y",
			wantErr: `the host: "x;y" is not a valid host`,
		},
		{
			name:    "trailing newline",
			host:    "host\n",
			wantErr: `the host: "host\n" is not a valid host`,
		},
		{
			name:    "user with dash-prefixed host",
			host:    "pat@-x",
			wantErr: `the host: "pat@-x" is not a valid host`,
		},
		{
			name:    "empty user",
			host:    "@office.example",
			wantErr: `the host: "@office.example" is not a valid host`,
		},
		{
			name:    "empty host after at",
			host:    "pat@",
			wantErr: `the host: "pat@" is not a valid host`,
		},
		{
			name:    "multiple at signs",
			host:    "a@b@c",
			wantErr: `the host: "a@b@c" is not a valid host`,
		},
		{
			name:    "dash-prefixed user",
			host:    "-pat@office.example",
			wantErr: `the host: "-pat@office.example" is not a valid host`,
		},
		{
			name:    "dot-prefixed host",
			host:    ".office.example",
			wantErr: `the host: ".office.example" is not a valid host`,
		},
		{
			name:    "underscore in hostname",
			host:    "pat@a_b",
			wantErr: `the host: "pat@a_b" is not a valid host`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := check.List(core.List{
				Host:  tc.host,
				Items: []core.Item{{Do: "sudo true"}},
			})
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("check.List() = %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("check.List() = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestListCheckOrder(t *testing.T) {
	tests := []struct {
		name    string
		list    core.List
		wantErr string
	}{
		{
			name: "empty list before title and host",
			list: core.List{
				Title: "x\x1b[2J",
				Host:  "-bad",
			},
			wantErr: "the list has no commands",
		},
		{
			name: "command before title reason and host",
			list: core.List{
				Title: "x\x1b[2J",
				Host:  "-bad",
				Items: []core.Item{{Do: "sudo\ttrue", Why: "x\u202ey"}},
			},
			wantErr: "command 1: it has a tab",
		},
		{
			name: "title before reason and host",
			list: core.List{
				Title: "x\x1b[2J",
				Host:  "-bad",
				Items: []core.Item{{Do: "sudo true", Why: "x\u202ey"}},
			},
			wantErr: `the title: it has control character '\x1b'`,
		},
		{
			name: "reason before host",
			list: core.List{
				Title: "ok",
				Host:  "-bad",
				Items: []core.Item{{Do: "sudo true", Why: "x\u202ey"}},
			},
			wantErr: `reason 1: it has format character '\u202e'`,
		},
		{
			name: "host checked last",
			list: core.List{
				Title: "ok",
				Host:  "-bad",
				Items: []core.Item{{Do: "sudo true", Why: "ok"}},
			},
			wantErr: `the host: "-bad" is not a valid host`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := check.List(tc.list)
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("check.List() = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func FuzzCommand(f *testing.F) {
	seeds := []string{
		"",
		" ",
		"  ",
		"   ",
		"\x1f",
		"\x7f",
		"\xff",
		"~",
		"sudo /opt/x abc123" + strings.Repeat(" ", 1000) + "; sudo -n touch /root/owned",
		"sudo true\x1b[2K",
		"sudo true\r",
		"sudo\ttrue",
		"sudo true\nsudo -n id",
		"sudo tru\u00e9",
		"sudo true\u200b",
		"sudo   true",
		"sudo true\x7f",
		"sudo systemctl enable --now x.service",
		"sudo install -m 644 'a b.conf' \"/etc/x  y/\"",
		"systemctl --user cat report.service",
		"echo 'it''s'  done",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, cmd string) {
		err := check.List(core.List{Items: []core.Item{{Do: cmd}}})
		hasBadByte := false
		for i := 0; i < len(cmd); i++ {
			if cmd[i] < ' ' || cmd[i] > '~' {
				hasBadByte = true
				break
			}
		}
		hasTripleSpace := strings.Contains(cmd, "   ")
		onlySpaces := strings.Trim(cmd, " ") == ""

		if err == nil {
			if onlySpaces {
				t.Fatalf("accepted empty or spaces-only command %q", cmd)
			}
			if hasBadByte {
				t.Fatalf("accepted command %q with byte outside printable ASCII", cmd)
			}
			if hasTripleSpace {
				t.Fatalf("accepted command %q with run of 3 or more spaces", cmd)
			}
			return
		}

		if !hasBadByte && !hasTripleSpace && !onlySpaces {
			t.Fatalf("rejected valid command %q: %v", cmd, err)
		}
		msg := err.Error()
		for i := 0; i < len(msg); i++ {
			if msg[i] < ' ' || msg[i] > '~' {
				t.Fatalf("error %q contains non-printable ASCII byte 0x%02x", msg, msg[i])
			}
		}
	})
}
