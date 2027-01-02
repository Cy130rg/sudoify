# Using sudoify

## Keys

- `Enter` runs the chosen command.
- `r` runs a finished or skipped command again.
- `s` skips the chosen command.
- `e` lets you edit the chosen command before you run it.
- `Up` / `Down` or `k` / `j` move through the list.
- `q`, `Esc`, or `Ctrl-C` quits.

Each command runs in a new `bash`, in the folder where `sudoify` was called. On a Mac, that's the `bash` that comes with macOS, version 3.2. With `--host`, each command runs on the other machine instead, in the shell and the folder that an ssh login there starts in. If a command fails, the list still goes on to the next one.

## How an AI uses it

When an AI calls `sudoify` without a terminal, nothing runs. Instead, `sudoify` keeps the list for you and prints:

```text
Kept 3 command(s). Ask the person to run "sudoify" in a terminal.
```

When you type `sudoify` in a terminal, the oldest waiting list opens. If `sudoify` is called on its own without a terminal, it prints how many lists are waiting.

Your AI only uses `sudoify` if its instructions file mentions it. Until the first list has been kept on your computer, `sudoify` offers to take care of that. Type `sudoify` in a terminal: it shows the lines below and the instructions files of Claude Code, agy and Grok that don't mention it yet, and asks `Add it? [Y/n]`. Press Enter to say yes. The lines go at the end of each file, and nothing else in it changes. Then start a new session with your AI, because one that's already open won't see them.

If you use another AI, or `sudoify` doesn't ask, add the lines to its instructions file yourself:

> When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title "..." --do "COMMAND" --why "REASON"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal. How to use it well: `GUIDE`.

In those lines, replace `GUIDE` with the path to [the page for your AI](for-your-ai.md) on your computer. The [README](../README.md#install) lists that path for each way to install.

## `--host`

Add `--host` to run the whole list on another machine over `ssh`:

```sh
sudoify --title "Restart the app" --host pat@office.example \
  --do "sudo systemctl restart app" --why "picks up the new config"
```

The first line of the screen then begins with `[on pat@office.example]` instead of `[here]`.

## `--page`

When a step happens in a web browser, use `--page` instead of `--do`, followed by one `--step` for each direction to follow on that page:

```sh
sudoify --title "Turn on two-factor sign-in" \
  --page "https://example.com/settings" --why "protects the account with a second check" \
  --step 'Open "Security"' \
  --step 'Click "Turn on two-factor"' \
  --step 'Check: the page shows Two-factor as On'
```

You can mix `--do` and `--page` in the same list, but `--page` cannot be combined with `--host`.

Press `Enter` to open the page in your browser (`xdg-open` on Linux, `/usr/bin/open` on a Mac) and move to the directions screen. `sudoify` does not wait for the browser to close. Opening a page is not a yes to anything: you still read the page and click yourself.

On the directions screen:

- `Enter` ticks the current direction and moves to the next one (the last `Enter` marks the step done and returns to the list).
- `k` or `Up` goes back one direction.
- `r` opens the page again.
- `s` skips the step and notes how many directions you completed.
- `q` or `Esc` quits without marking the step done.

The address must start with `https://`, have a host, use only printable ASCII without spaces, be at most 2000 characters long, and contain no user name before the host (`name@host`) and none of `\`, `'`, `"`, `` ` ``, `<`, or `>`.

## `--print`

To check a list before you use it, add `--print`. `sudoify` then shows the list, and doesn't keep or run anything:

```sh
sudoify --print --title "Install the report timer" \
  --do "sudo install -m 644 report.timer /etc/systemd/system/" --why "puts the timer where systemd looks" \
  --do "sudo systemctl daemon-reload" --why "makes systemd read it"
```

This prints:

```text
Install the report timer
1. sudo install -m 644 report.timer /etc/systemd/system/
   puts the timer where systemd looks
2. sudo systemctl daemon-reload
   makes systemd read it
```

## Opening a terminal automatically (`window_cmd`)

If you want a terminal window to open by itself whenever a list is kept, create `~/.config/sudoify/settings.json`. In it, set `window_cmd` to the program to start, followed by its arguments:

```json
{"window_cmd": ["xterm", "-e", "sudoify"]}
```

If you installed with Homebrew on Linux, write the full path to `sudoify`, because the new window doesn't look in Homebrew's folder:

```json
{"window_cmd": ["xterm", "-e", "/home/linuxbrew/.linuxbrew/bin/sudoify"]}
```

On a Mac, use this instead, again with the full path:

```json
{"window_cmd": ["open", "-a", "Terminal", "/opt/homebrew/bin/sudoify"]}
```

Terminal keeps the window open when the list is done, so close it yourself. If you installed without root, replace `/opt/homebrew/bin/sudoify` with the path that `command -v sudoify` prints.

`window_cmd` is optional, and it's the only setting there is.

## What it protects and what it doesn't

- What you see is what runs. sudoify refuses a command that could hide text.
- It doesn't judge whether a command is safe or sensible. Read each one before you press Enter.
- Opening a page is not a yes to anything: you still click yourself on the page, and `sudoify` doesn't check whether you did.
- sudo asks you to confirm the way it always does on your machine, with a password, a key or a fingerprint. sudoify never sees it.
- After sudo has let you in, it may not ask again for some minutes, even for a later command in the list.
- sudoify keeps no record of what ran, and it doesn't tell the AI what happened.
- Only you can read the lists it keeps. After 7 days a list can't be opened any more, and sudoify deletes it the next time you open a list.
