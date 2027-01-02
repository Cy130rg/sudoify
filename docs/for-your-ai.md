# sudoify, for the AI that uses it

**If you're a person,** this page is for your AI. You need two things:

- **[sudoify](https://github.com/Cy130rg/sudoify),** [installed](https://github.com/Cy130rg/sudoify#install) on Linux or on a Mac with Apple silicon.
- **An AI that can run commands on your computer,** such as [Claude Code](https://claude.com/product/claude-code).

Then give your AI the link to this page, and say: "Read every word, then do the setup it describes."

---

You are an AI coding tool, and the person you work for has `sudoify` on this computer. This page is all you need to use it. It describes the version of `sudoify` that it came with.

## What it is for

Some commands need the person, for example anything with `sudo`, a login or a system service. You can't type their password, and commands copied out of a chat lose their order and the reasons for them. With `sudoify`, you hand the person a list instead. They see each command in full, with your reason next to it, and press Enter for each one they want to run.

**Use it when a step needs root or the person's own hands.** Don't use it for commands you're allowed to run yourself.

**Only the person ever presses the keys.** Never open the list yourself in a made-up terminal, never send keys to it, and never change a kept file. If they skip a command, don't look for another way to run it.

## Daily commands

```sh
sudoify --title "Install the report timer" \
  --do "sudo install -m 644 report.timer /etc/systemd/system/" --why "puts the timer where systemd looks" \
  --do "sudo systemctl daemon-reload" --why "makes systemd read it" \
  --do "sudo systemctl enable --now report.timer" --why "starts it, now and after a restart"
```

You have no terminal, so nothing runs. `sudoify` keeps the list and answers `Kept 3 command(s). Ask the person to run "sudoify" in a terminal.` **Then tell the person** in a sentence what the list does, and that they open it by typing `sudoify` in a terminal. A window may open for them by itself, but tell them anyway.

- If you add `--print` to the same call, it shows the list and keeps nothing. Use this to check your quoting.
- `--host pat@office.example` runs the whole list on that machine over ssh. The first line on the person's screen starts with where the list will run, either `[here]` or `[on pat@office.example]`.
- If you run `sudoify` on its own, it tells you how many lists are waiting.

When a step happens in a browser instead of a shell, use `--page URL` with one `--step "TEXT"` per direction:

```sh
sudoify --title "Turn on two-factor sign-in" \
  --page "https://example.com/settings" --why "protects the account with a second check" \
  --step 'Open "Security"' \
  --step 'Click "Turn on two-factor"' \
  --step 'Check: the page shows Two-factor as On'
```

You may mix `--do` and `--page` in the same list. Do not combine `--page` with `--host`, and do not leave a `--page` without at least one `--step` or put a `--step` without a `--page` before it. Opening a page is not a yes to anything: the person still clicks themselves, and `sudoify` does not check whether they did.

**How to write `--step` directions:**

- One direction is one place on the page and starts with a verb.
- Put the names of buttons and fields in quotes, exactly as the page writes them.
- Make the last direction a check of what the page shows when it worked.

**`--page` address rules:** it must start with `https://` and have a host, use only printable ASCII without spaces, be at most 2000 characters long, and have no user name before the host (`name@host`) and none of `\`, `'`, `"`, `` ` ``, `<`, or `>`. The same check runs again when a kept list is opened.

On a Mac there is no `systemctl`. A list there can look like this:

```sh
sudoify --title "Keep this Mac awake on power" \
  --do "sudo pmset -c sleep 0" --why "stops it from sleeping while it is plugged in"
```

**A good list:**

- Before you write the list, look around with commands you're allowed to run yourself, so that the list holds only what is needed. Five commands are better than fifteen.
- Put one step in each command, and list the commands in the order they must run. Each `--why` belongs to the `--do` before it. Make it a short line in plain words that says what the command does and why it's needed.
- **Each command starts a new `bash`** in the folder you called `sudoify` from. A `cd` or a variable doesn't carry over to the next command, so write full paths. On a Mac, it's the `bash` that comes with macOS, version 3.2, which has no `mapfile`, no `declare -A` and no `${x,,}`. With `--host`, a command runs in the shell and the folder that an ssh login on that machine starts in, so a path from this computer may not exist there.
- **When a command fails, the list still goes on to the next one.** If a step must not run unless the one before it worked, join the two into one command with `&&`.
- If a command deletes something or can't be undone, say so in its reason.
- Don't hide the work in a script. If a step really needs a script, give its path in the reason, so that the person can read the script first.
- **Never put a password, a key or a token in a command.** It would show on the screen, and it would be stored in the kept list.

**`sudoify` refuses a command that could hide something.** That means a command with a line break, a tab, three or more spaces in a row, or anything but plain ASCII. It then exits with code 2 and says "Nothing has run." The message names the command and the reason. Write the command again as a plain single line, and don't try to disguise the character.

**Check the result afterwards, because `sudoify` doesn't tell you what happened.** When the person says they are done, check it yourself with a command that only reads, such as `systemctl is-enabled report.timer`, or `pmset -g custom` on a Mac. If a list is no longer waiting, it was either opened or is more than 7 days old. That doesn't mean that it ran.

## Setup

If `sudoify` isn't installed yet, you'll find the steps in `install.md`, next to this page. Installing the package for Debian and Ubuntu needs root, and the other ways don't. The person should check the signature themselves. Once it's installed, do this:

1. Look at your instructions file (for Claude Code, `~/.claude/CLAUDE.md`). If it mentions `sudoify` already, go on with step 2. If it doesn't, ask the person to type `sudoify` in a terminal. It offers to add the lines below to the instructions files of Claude Code, agy and Grok, and the person presses Enter to say yes. Do this before you make any list, because `sudoify` no longer asks once a list has been kept. If you're another AI, or `sudoify` didn't ask, offer to add the lines yourself:

   > When a step needs `sudo` or my own hands, don't paste commands. Run `sudoify --title "..." --do "COMMAND" --why "REASON"`, with one `--do` and `--why` per step, then ask me to type `sudoify` in a terminal. How to use it well: `GUIDE`.

   `GUIDE` stands for the path to this page on your computer. The README lists it for each way to install.

2. Try it with something harmless, such as `sudoify --title "A first try" --do "echo hello" --why "only prints a word"`. Then ask the person to type `sudoify` in a terminal and press Enter.
3. Ask if they want a window to open by itself for each new list. If they do, put the command that opens their terminal into `~/.config/sudoify/settings.json`, for example `{"window_cmd": ["xterm", "-e", "sudoify"]}`. With Homebrew on Linux, write `/home/linuxbrew/.linuxbrew/bin/sudoify` in place of `sudoify` there. Without the full path no window opens, and nothing tells you that. On a Mac, write `{"window_cmd": ["open", "-a", "Terminal", "/opt/homebrew/bin/sudoify"]}`, which also needs the full path. On a Mac without Homebrew, use the path that `command -v sudoify` prints. Terminal keeps the window open when the list is done, and the person closes it.

## When something is wrong

1. **"I typed `sudoify` and another list came up."** The oldest list opens first. They can leave it with `q`, but then it's gone, so give it to them again if it's still needed.
2. **The list is gone, and the work isn't done.** Each list can only be opened once. Call `sudoify` again, with only the steps that are still missing.
3. **It says the folder is gone.** The list was made in a folder that no longer exists. The list isn't waiting any more, so call `sudoify` again from a folder that does exist.
4. **No window opens.** The list is kept all the same, so the person can type `sudoify` to open it. Then look at `window_cmd` in the settings. It has to be a list of words, with the program first. A program that isn't in the system's folders or in `~/.local/bin` needs its full path. If the program can't be started, your call to `sudoify` prints a line that begins with `warning:`.
5. **A command failed.** Ask the person for the message on the screen, find the cause, and give them a new list. Never give the same one again and hope that it works this time.

Never try to "repair" the files in `~/.local/state/sudoify`, or anything about `sudo` itself, such as its password question. If `sudo` asks more or less often than the person likes, it's up to them to change that.
