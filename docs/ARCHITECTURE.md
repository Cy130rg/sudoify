# Architecture

`sudoify` keeps one invariant above all others: **what the person sees is exactly what runs, and nothing runs without a key press.**

## Packages

| Package | Responsibility | Must never |
| --- | --- | --- |
| `cmd/sudoify` | Parses arguments, validates every list first, dispatches to `--print`, picker, or waiting list + optional `window_cmd` (in `window.go`: resolved in clean `PATH`, started with `Setsid: true` and `/dev/null` stdio without waiting; failures print one line and exit 0) | Bypass `check.List`, print refused input raw, resolve `window_cmd` via caller `PATH`, or use a shell for `window_cmd` |
| `internal/core` | `Item` (with `Do`, `Why`, `Page`, `Steps`, `IsPage`), `List`, `Status` | Import `os` or `os/exec`, perform I/O |
| `internal/check` | Pure validation of a `core.List` (non-empty list, non-empty printable ASCII commands without 3+ spaces, valid `https://` page URLs without userinfo or refused chars and with at least one direction, UTF-8 title/reasons/directions without Cc/Cf/Zl/Zp, strict host format, no `--page` with `--host`) | Perform I/O or accept unvalidated lists |
| `internal/view` | Pure layout for a terminal size; `Rows` wraps the chosen command or page step, its reason, and directions whole (or reports `Fits` false); `PageRows` renders the interactive directions screen with consistent mark widths and drops blank lines first when tight; truncates other items, title, and note to one line with `…`, counts non-ASCII as 2 columns, escapes non-ASCII `From` | Perform I/O or report `Fits` true when the chosen command, page address, reason, or directions are cut |
| `internal/term` | `Terminal` interface, `IsTerminal` (`stty -g`), `HoldInterrupt` (`signal.Notify`), and `stty` + `/bin/bash` (`/bin/zsh` `vared` on macOS) implementation (`j`/`k` and arrows) | Return a key from multi-key/pasted reads (drain with `min 0 time 1`), use `signal.Ignore`, interpolate edited text into shell code, leave raw mode unrestored |
| `internal/term/fake` | In-memory `term.Terminal` for tests | Import `os/exec` or touch a real terminal |
| `internal/run` | `Runner` interface and `Exec` (`/bin/bash -p -c CMD`, `ssh -t HOST -- CMD`, detached `xdg-open` / `/usr/bin/open` with single URL arg and 2 s error watch, `sudo -v`, `sudo -k`), holding SIGINT via `term.HoldInterrupt` during `Run` and `Auth` | Read, ask for, or see a password; pass a URL through a shell |
| `internal/run/fake` | Recording in-memory `run.Runner` for tests | Execute subprocesses |
| `internal/keep` | Waiting lists in `$XDG_STATE_HOME/sudoify` (ignoring relative `XDG_STATE_HOME`) or `~/.local/state/sudoify` (0700 dir, 0600 files, atomic rename, exclusive folder `flock` in `Next`, 7-day expiry, 1 MiB limit, non-mutating `Count`) | Create world-readable files, repair insecure or symlink dirs, follow symlinks, leak file contents in errors, call `check`, or open expired lists |
| `internal/picker` | Interactive draw / read key / act loop with 1-second startup guard, lazy local `sudo -v` auth, size re-check before run/open/tick, detached page opening with one-by-one direction ticking, and summary | Reach past exported APIs, run an unshown command, open a page or tick a direction that does not fit whole, run `Run`/`Auth`/`Edit` in raw mode, skip `Drain`, skip `Deauth` |
| `internal/tellai` | On a no-argument start in a terminal with nothing waiting, no folder for kept lists yet and not as root: names the instructions files of Claude Code, agy and Grok that don't mention `sudoify`, shows the text with the full path to `for-your-ai.md`, and appends it after a yes (new files 0600, links followed) | Rewrite or truncate a file, replace a link, print what is in an instructions file, or write a relative guide path |
| `internal/settings` | Optional `settings.json` (`window_cmd` only) and `WindowEnv` allowlist (includes `XDG_STATE_HOME`, `XDG_CONFIG_HOME`) | Pass caller `PATH` or shell hooks to `window_cmd`, ignore unknown keys |
| `scripts/release` | Builds reproducible `linux/amd64`, `linux/arm64`, and `darwin/arm64` archives with `sudoify`, `install.sh`, `README.md`, `LICENSE`, `NOTICE`, `THIRD_PARTY_LICENSES`, and user docs (`docs/install.md`, `docs/for-your-ai.md`, `docs/guide.md`), reproducible Debian packages (`sudoify_amd64.deb`, `sudoify_arm64.deb`) from the Linux binaries, plus `SHA256SUMS` | Embed or use signing keys, follow symlinks on source files, write into the source tree, emit non-zero timestamps or host owners in archives or packages, put maintainer scripts or `install.sh` in packages, call `dpkg-deb` |

## One command from arguments to the shell

```text
args (--title, --host, --do, --page, --step, --why, --print)
  |
  v
cmd/sudoify: parseArgs  (flag.NewFlagSet; unknown/leftover args quoted with %q; exit 2)
  |
  v
internal/check: List    (pure validation; fails closed with exit 2 + "Nothing has run.")
  |
  +--> --print --------> print title, host, commands, reasons; exit 0
  |
  +--> no terminal ----> internal/keep: Save (0600 in 0700 dir, sibling temp + rename)
  |                      optional internal/settings: Load + WindowEnv (incl. XDG_STATE_HOME, XDG_CONFIG_HOME)
  |                      -> resolve window_cmd in clean PATH, start with Setsid: true and /dev/null stdio (no wait; failure prints one line, exit 0)
  |                      print "Kept N command(s). Ask the person to run \"sudoify\" in a terminal."
  |                      (later, no-arg `sudoify` in a terminal calls keep.Next, check.List again,
  |                       and chdir(From) when Host is empty; bad From exits 2 + "Nothing has run.")
  |
  v
internal/picker: Run
  |  startup: Raw() -> Drain() -> draw(); discard all keys arriving within 1 s of first draw
  |  loop:
  |    internal/term: Size            (re-read each draw and again before running)
  |    internal/view: Rows            (chosen command and its reason shown whole, or Fits=false -> refuse to run)
  |    internal/term: Write / Key     (up to 8 bytes; non-single-key drains until quiet 0.1 s -> KeyNone)
  |    on Enter (or 'r' for finished/skipped), or 'e' (Edit):
  |      restore()                    (never run commands, auth, or line edit in raw mode / wrap-off)
  |      if local sudo command on first Enter/r: internal/run: Auth (sudo -v, once)
  |      print "$ CMD" (or "[HOST] $ CMD"), internal/run: Run (holds SIGINT via term.HoldInterrupt)
  |      print "✓ ok" or "✗ exit N"
  |      internal/term: Edit          (holds SIGINT via term.HoldInterrupt; validated with check.List)
  |      Raw()                        (re-enter raw mode)
  |      internal/term: Drain         (min 0 time 1; wait for Enter after run, then Drain again)
  |  on every exit:
  |    term restore()                 (idempotent; old stty state + ESC[?7h)
  |    if Auth ran: internal/run: Deauth (sudo -k)
  |  on normal exit:
  |    print each command with mark + "N not run." (kept lists wait for Enter)
  |    return ErrFailed (exit 1, no "error:" line) if any command failed, else nil (exit 0)
```
