# sudoify

**Your AI can't type your password. With `sudoify` it hands you a list of commands, each with its reason, and you press Enter for the ones you want.**

## Install

For Linux, and for Macs with Apple silicon.

Homebrew:

```sh
brew install cy130rg/tap/sudoify
```

The first time, Homebrew asks whether to trust this formula; answer `y`.

Debian and Ubuntu:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/sudoify_amd64.deb
sudo apt install ./sudoify_amd64.deb
```

[Without root, arm64, checking the signature, updates, removing](docs/install.md)

Then type `sudoify` in a terminal. Your AI doesn't know about sudoify yet, so `sudoify` offers to add a few lines to its instructions file. Press Enter to say yes. This works for Claude Code, agy and Grok, and nothing else in the file changes. After that, start a new session with your AI, because one that's already open won't see the new lines.

If you use another AI, or sudoify doesn't ask, add these lines to the instructions file yourself (for Claude Code, `~/.claude/CLAUDE.md`):

> When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title "..." --do "COMMAND" --why "REASON"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal. How to use it well: `GUIDE`.

`GUIDE` stands for a page that tells your AI how to use sudoify. It came with the program.

Replace it with the path for the way you installed sudoify:

| Installed with | `GUIDE` |
| --- | --- |
| Homebrew on Linux | `/home/linuxbrew/.linuxbrew/share/sudoify/docs/for-your-ai.md` |
| Homebrew on a Mac | `/opt/homebrew/share/sudoify/docs/for-your-ai.md` |
| Debian and Ubuntu | `/usr/share/sudoify/docs/for-your-ai.md` |
| `install.sh` | `~/.local/lib/sudoify/docs/for-your-ai.md` |

## Use

When your AI needs you for `sudo`, a login or a system service, it puts all the steps into one list, in order. You can also ask for a list yourself by saying "give me that as a sudoify list". To open the list, type `sudoify`:

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/list-dark.png"><img src="docs/images/list-light.png" width="720" alt="A sudoify list in a terminal: Install the report timer, 0 of 3 done. Three sudo commands, the first one selected. Under them the reason for it, 'puts the timer where systemd looks', and the keys: Enter run, r rerun, s skip, e edit, j/k move, q quit."></picture>

**The list can also pop up by itself** in a new terminal window, as soon as your AI has made it. You can ask your AI to set that up, or name your terminal yourself in `~/.config/sudoify/settings.json`:

```json
{"window_cmd": ["xterm", "-e", "sudoify"]}
```

On a Mac:

```json
{"window_cmd": ["open", "-a", "Terminal", "/opt/homebrew/bin/sudoify"]}
```

If you installed with Homebrew on Linux, you need to [write the full path there too](docs/guide.md#opening-a-terminal-automatically-window_cmd). Even when a window opens by itself, nothing runs until you press Enter.

What you see is what runs. sudoify doesn't judge whether a command is a good idea, so read it before you press Enter. It never sees your password. The guide explains [what it protects and what it doesn't](docs/guide.md#what-it-protects-and-what-it-doesnt).

## More

**Curious what you can build with an AI?** Our [AI Guides](https://github.com/Cy130rg/guides) show things we've built, such as a dashboard for your computer. Point your AI at one, and it builds yours.

- [The guide](docs/guide.md) has all the keys and flags, and shows how to run a list on another machine over ssh
- [The page for your AI](docs/for-your-ai.md)
- [How it works](docs/ARCHITECTURE.md) and [contributing](CONTRIBUTING.md)
- [Porting it to another system](CONTRIBUTING.md#porting-it-to-another-system)

The download has the install page, the guide and the page for your AI. The other pages are on [GitHub](https://github.com/Cy130rg/sudoify).

All our tools: [cy130rg.com](https://cy130rg.com). Questions: [sudoify Q&A](https://github.com/orgs/Cy130rg/discussions/categories/q-a-sudoify). Bugs: [issues](https://github.com/Cy130rg/sudoify/issues). Security problems: [report privately](https://github.com/Cy130rg/sudoify/security/advisories/new).

[Apache 2.0](LICENSE). Copyright 2026 Carson Day.

sudoify uses no libraries besides Go's own: [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
