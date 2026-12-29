# sudoify, for the AI that uses it

You are an AI coding tool, and the person you work for has `sudoify` on this computer. This page is all you need. It fits the version it came with.

## What it is for

Some commands need the person: `sudo`, a login, a system service. You can't type their password, and commands pasted from a chat lose their order and their reasons. With `sudoify` you hand over a list. The person sees each command whole with your reason beside it, and presses Enter for each one they want.

**Use it when** a step needs root or the person's own hands. **Not** for commands you may run yourself.

**The key press is the person's, always.** Never open the list yourself in a made-up terminal, never send keys to it, never change a kept file. Don't look for another way to run a command that they skipped.

## Daily commands

```sh
sudoify --title "Install the report timer" \
  --do "sudo install -m 644 report.timer /etc/systemd/system/" --why "puts the timer where systemd looks" \
  --do "sudo systemctl daemon-reload" --why "makes systemd read it" \
  --do "sudo systemctl enable --now report.timer" --why "starts it, now and after a restart"
```

You have no terminal, so nothing runs. The list is kept, and the answer is `Kept 3 command(s). Ask the person to run "sudoify" in a terminal.` **Then tell the person:** what the list does, in a sentence, and that they open it by typing `sudoify` in a terminal. Perhaps a window opens for them by itself; say it anyway.

- `--print` in the same call shows the list and keeps nothing. Use it to check your quoting.
- `--host pat@office.example` runs the whole list on that machine over ssh. The person sees where a list runs at the start of the first line: `[here]` or `[on pat@office.example]`.
- `sudoify` alone tells you how many lists are waiting.

On a Mac there is no `systemctl`. A list there can look like this:

```sh
sudoify --title "Keep this Mac awake on power" \
  --do "sudo pmset -c sleep 0" --why "stops it from sleeping while it is plugged in"
```

**A good list:**

- Look first, with commands you may run yourself, so that the list holds only what is needed. Five commands are better than fifteen.
- One step per command, in the order they must run. Each `--why` belongs to the `--do` before it: a short line in plain words, what it does and why it is needed.
- **Each command starts a new `bash`** in the folder you called `sudoify` from. A `cd` or a variable doesn't reach the next command, so write full paths. On a Mac it is the `bash` that comes with macOS, version 3.2: no `mapfile`, no `declare -A`, no `${x,,}`.
- **After a command that failed, the list goes on to the next one.** If a step must not run without the one before it, join the two with `&&` in one command.
- Say in the reason if a command deletes something or can't be undone.
- Don't hide the work in a script. If it needs one, name its path in the reason, so that the person can read it first.
- **Never put a password, a key or a token in a command.** It stands on the screen, and in the kept list.

**Refused** (exit code 2, "Nothing has run.") is a command that could hide something: a line break, a tab, three or more spaces in a row, or anything but plain ASCII. The message names the command and the reason. Write it as a plain single line; don't disguise the character.

**Afterwards:** `sudoify` doesn't tell you what happened. When the person says they are done, check the result yourself with a command that only reads, such as `systemctl is-enabled report.timer`, or `pmset -g custom` on a Mac. A list that is no longer waiting was opened, or was deleted after 7 days. It doesn't mean that it ran.

## Setup

If `sudoify` isn't installed, the steps are in `install.md` beside this page. The package for Debian and Ubuntu needs root, the other ways don't. The person should check the signature themselves. Then:

1. Try it with something harmless: `sudoify --title "A first try" --do "echo hello" --why "only prints a word"`. Ask the person to type `sudoify` in a terminal and press Enter.
2. Ask if they want a window to open by itself for each new list. If yes, put the command that opens their terminal into `~/.config/sudoify/settings.json`, for example `{"window_cmd": ["xterm", "-e", "sudoify"]}`. With Homebrew write `/home/linuxbrew/.linuxbrew/bin/sudoify` there: without the full path no window opens, and nothing says so. On a Mac write `{"window_cmd": ["open", "-a", "Terminal", "/opt/homebrew/bin/sudoify"]}`, also with the full path (without Homebrew, the one that `command -v sudoify` prints); Terminal keeps the window when the list is done, and the person closes it.
3. Offer to add these lines to their instructions file (for Claude Code, `~/.claude/CLAUDE.md`):

   > When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title "..." --do "COMMAND" --why "REASON"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal. How to use it well: `GUIDE`.

   `GUIDE` is the place of this page on your computer; the README lists it for each way to install.

## When something is wrong

1. **"I typed `sudoify` and another list came up."** The oldest opens first. They can leave it with `q`, but it is then gone; give it again if it is still needed.
2. **The list is gone, and the work isn't done.** Each list opens once. Call `sudoify` again, with only the steps that are still missing.
3. **It says the folder is gone.** The list was made in a folder that no longer exists. It isn't waiting any more; call `sudoify` again from a folder that does.
4. **No window opens.** The list is kept all the same. The person types `sudoify`. Then look at `window_cmd` in the settings: a list of words, the program first. A program outside the system's folders and `~/.local/bin` needs its full path. If it can't be started, your call to `sudoify` prints a line that begins with `warning:`.
5. **A command failed.** Ask for the message on the screen, find the cause, and give a new list. Never the same one again in the hope that it works.

Never "repair" these: the files in `~/.local/state/sudoify`, and anything about `sudo` itself, such as its password question. If `sudo` asks less often than the person likes, or more, that is theirs to change.
