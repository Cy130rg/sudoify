# sudoify

**Your AI can't type your password. With `sudoify` it hands you a list of commands, each with its reason, and you press Enter for the ones you want.**

## Install

For Linux.

Homebrew:

```sh
brew install cy130rg/tap/sudoify
```

Debian and Ubuntu:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/sudoify_amd64.deb
sudo apt install ./sudoify_amd64.deb
```

[Without root, arm64, checking the signature, updates, removing](docs/install.md)

Then add these lines to your AI's instructions file (for Claude Code, `~/.claude/CLAUDE.md`):

> When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title "..." --do "COMMAND" --why "REASON"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal. How to use it well: `GUIDE`.

For `GUIDE` write the place of the page:

| Installed with | `GUIDE` |
| --- | --- |
| Homebrew | `/home/linuxbrew/.linuxbrew/share/sudoify/docs/for-your-ai.md` |
| Debian and Ubuntu | `/usr/share/sudoify/docs/for-your-ai.md` |
| `install.sh` | `~/.local/lib/sudoify/docs/for-your-ai.md` |

## Use

When your AI has a list for you, type `sudoify`:

```text
[here] Install the report timer  0/3 done
>   1. sudo install -m 644 report.timer /etc/systemd/system/
    2. sudo systemctl daemon-reload
    3. sudo systemctl enable --now report.timer

Why: puts the timer where systemd looks

Enter run | r rerun | s skip | e edit | j/k move | q quit
```

What you see is what runs. sudoify doesn't judge a command, so read it before you press Enter. It never sees your password. Read [what it protects and what it doesn't](docs/guide.md#what-it-protects-and-what-it-doesnt).

## More

- [All keys and flags, another machine over ssh, a window that opens by itself](docs/guide.md)
- [The page for your AI](docs/for-your-ai.md)
- [How it works](docs/ARCHITECTURE.md) and [contributing](CONTRIBUTING.md)
- [Linux only today: porting it to another system](CONTRIBUTING.md#porting-it-to-another-system)

All our tools: [cy130rg.com](https://cy130rg.com). Bugs and questions: [issues](https://github.com/Cy130rg/sudoify/issues). Security problems: [report privately](https://github.com/Cy130rg/sudoify/security/advisories/new).

[Apache 2.0](LICENSE). Copyright 2026 Carson Day.

sudoify uses no libraries besides Go's own: [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
