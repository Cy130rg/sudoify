# Using sudoify

## Keys

- `Enter` — run the chosen command
- `r` — run a finished or skipped command again
- `s` — skip the chosen command
- `e` — edit the chosen command before running it
- `Up` / `Down` or `k` / `j` — move through the list
- `q`, `Esc`, or `Ctrl-C` — quit

Each command runs in a new `bash` in the folder where `sudoify` was called. On a Mac that is the `bash` that comes with macOS, version 3.2. If a command fails, the list goes on to the next one.

## How an AI uses it

When an AI calls `sudoify` without a terminal, nothing runs. The list is kept and `sudoify` prints:

```text
Kept 3 command(s). Ask the person to run "sudoify" in a terminal.
```

You open the oldest waiting list by typing `sudoify` in a terminal. Calling `sudoify` alone without a terminal prints how many lists are waiting.

To tell your AI how to use it, add these lines to its instructions file:

> When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title "..." --do "COMMAND" --why "REASON"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal. How to use it well: `GUIDE`.

`GUIDE` is the place of [the page for your AI](for-your-ai.md) on your computer; the [README](../README.md#install) lists it for each way to install.

## `--host`

Add `--host` to run the whole list on another machine over `ssh`:

```sh
sudoify --title "Restart the app" --host pat@office.example \
  --do "sudo systemctl restart app" --why "picks up the new config"
```

The first line of the screen then begins with `[on pat@office.example]` instead of `[here]`.

## `--print`

Add `--print` to check a list and keep or run nothing:

```sh
sudoify --print --title "Install the report timer" \
  --do "sudo install -m 644 report.timer /etc/systemd/system/" --why "puts the timer where systemd looks" \
  --do "sudo systemctl daemon-reload" --why "makes systemd read it"
```

It prints:

```text
Install the report timer
1. sudo install -m 644 report.timer /etc/systemd/system/
   puts the timer where systemd looks
2. sudo systemctl daemon-reload
   makes systemd read it
```

## Opening a terminal automatically (`window_cmd`)

If you want a terminal window to open by itself when a list is kept, create `~/.config/sudoify/settings.json` with `window_cmd` set to a program and its arguments:

```json
{"window_cmd": ["xterm", "-e", "sudoify"]}
```

With Homebrew write the full path, because the new window doesn't look in Homebrew's folder:

```json
{"window_cmd": ["xterm", "-e", "/home/linuxbrew/.linuxbrew/bin/sudoify"]}
```

On a Mac, also with the full path:

```json
{"window_cmd": ["open", "-a", "Terminal", "/opt/homebrew/bin/sudoify"]}
```

When the list is done, Terminal keeps the window open. Close it yourself. If you installed without root, write the path that `command -v sudoify` prints there.

`window_cmd` is optional and is the only setting.

## What it protects and what it doesn't

- What you see is what runs; a command that could hide text is refused.
- It doesn't judge a command. Read it before you press Enter.
- sudo asks as it always does on your machine, with a password, a key or a fingerprint. sudoify never sees it.
- After sudo has let you in, it may not ask again for some minutes, also not for a later command in the list.
- It keeps no record and doesn't tell the AI what happened.
- Kept lists are readable only by you and are deleted after 7 days.
