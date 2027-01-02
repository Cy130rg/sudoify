package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"sudoify/internal/check"
	"sudoify/internal/core"
	"sudoify/internal/keep"
	"sudoify/internal/picker"
	cmdrun "sudoify/internal/run"
	"sudoify/internal/settings"
	"sudoify/internal/tellai"
	"sudoify/internal/term"
)

var version = "dev"

const (
	exitOK      = 0
	exitFail    = 1
	exitRefused = 2

	nothingRanLine = "Nothing has run."
)

type deps struct {
	stdin        io.Reader
	stdout       io.Writer
	stderr       io.Writer
	isTTY        func() bool
	openTerm     func() term.Terminal
	runner       cmdrun.Runner
	keepDir      string
	settingsPath string
	homeDir      string
	progPath     string
	euid         int
	environ      func() []string
	getwd        func() (string, error)
	chdir        func(string) error
	now          func() time.Time
	startWindow  func(cmd, env []string) error
}

func defaultDeps() deps {
	home, _ := os.UserHomeDir()
	var argv0 string
	if len(os.Args) > 0 {
		argv0 = os.Args[0]
	}
	return deps{
		stdin:  os.Stdin,
		stdout: os.Stdout,
		stderr: os.Stderr,
		isTTY: func() bool {
			return term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout)
		},
		openTerm: func() term.Terminal {
			return term.New(os.Stdin, os.Stdout)
		},
		runner: &cmdrun.Exec{
			In:  os.Stdin,
			Out: os.Stdout,
			Err: os.Stderr,
		},
		homeDir:     home,
		progPath:    tellai.ProgramPath(argv0, os.Getenv("PATH")),
		euid:        os.Geteuid(),
		environ:     os.Environ,
		getwd:       os.Getwd,
		chdir:       os.Chdir,
		now:         time.Now,
		startWindow: startWindow,
	}
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], defaultDeps()))
}

type parsedArgs struct {
	title   string
	host    string
	items   []core.Item
	print   bool
	help    bool
	version bool
}

func newFlagSet(out *parsedArgs, listFlagSeen *bool) *flag.FlagSet {
	var hasWhy bool
	var curIsPage bool

	fs := flag.NewFlagSet("sudoify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	fs.Func("title", "title for the list", func(v string) error {
		*listFlagSeen = true
		out.title = v
		return nil
	})
	fs.Func("host", "remote ssh host", func(v string) error {
		if v == "" {
			return errors.New("--host must not be empty")
		}
		*listFlagSeen = true
		out.host = v
		return nil
	})
	fs.Func("do", "command to propose", func(v string) error {
		*listFlagSeen = true
		out.items = append(out.items, core.Item{Do: v})
		hasWhy = false
		curIsPage = false
		return nil
	})
	fs.Func("page", "web page address to open", func(v string) error {
		if v == "" {
			return errors.New("--page must not be empty")
		}
		*listFlagSeen = true
		out.items = append(out.items, core.Item{Page: v})
		hasWhy = false
		curIsPage = true
		return nil
	})
	fs.Func("why", "reason for the preceding --do or --page", func(v string) error {
		*listFlagSeen = true
		if len(out.items) == 0 {
			return errors.New("--why requires a preceding --do or --page")
		}
		if hasWhy {
			return errors.New("duplicate --why for the same step")
		}
		out.items[len(out.items)-1].Why = v
		hasWhy = true
		return nil
	})
	fs.Func("step", "direction for the preceding --page", func(v string) error {
		*listFlagSeen = true
		if len(out.items) == 0 || !curIsPage {
			return errors.New("--step requires a preceding --page")
		}
		out.items[len(out.items)-1].Steps = append(out.items[len(out.items)-1].Steps, v)
		return nil
	})
	fs.BoolFunc("print", "print the list and run nothing", func(v string) error {
		if v != "" && v != "true" && v != "false" && v != "1" && v != "0" {
			return fmt.Errorf("invalid value %q for --print", v)
		}
		*listFlagSeen = true
		out.print = v == "" || v == "true" || v == "1"
		return nil
	})
	fs.BoolVar(&out.version, "version", false, "print version and exit")

	return fs
}

func parseArgs(args []string) (parsedArgs, error) {
	var out parsedArgs
	var listFlagSeen bool

	fs := newFlagSet(&out, &listFlagSeen)

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return parsedArgs{help: true}, nil
		}
		return parsedArgs{}, quoteFlagError(err)
	}
	if fs.NArg() > 0 {
		return parsedArgs{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if out.version && listFlagSeen {
		return parsedArgs{}, errors.New("--version cannot be combined with list flags")
	}
	return out, nil
}

func quoteFlagError(err error) error {
	msg := err.Error()
	const (
		notDefined = "flag provided but not defined: "
		needsArg   = "flag needs an argument: "
	)
	if rest, ok := strings.CutPrefix(msg, notDefined); ok {
		return fmt.Errorf("unknown flag %q", rest)
	}
	if rest, ok := strings.CutPrefix(msg, needsArg); ok {
		return fmt.Errorf("flag %q needs an argument", rest)
	}
	return fmt.Errorf("invalid arguments: %q", msg)
}

func writeRefusal(w io.Writer, msg string) {
	_, _ = fmt.Fprintf(w, "%s\n%s\n", msg, nothingRanLine)
}

func writeUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `sudoify hands you your AI's commands as a list, each with its reason.
Nothing runs until you press Enter on it.

  sudoify                       open the next list that waits for you
  sudoify --do CMD --why TEXT   make a list; from an AI it is kept for you
  sudoify --version             print the version

To make a list:
  --title TEXT   a title for the list
  --do CMD       a command, one --do for each
  --page URL     a web page to open instead of a command (https only)
  --step TEXT    what to do on that page, one --step for each thing
  --why TEXT     the reason, after its --do or --page
  --host HOST    run the whole list on that machine over ssh; not with --page
  --print        show the list and run nothing

Try it, this changes nothing:

  sudoify --title "Try sudoify" \
    --do "date" --why "shows the time" \
    --do "df -h ~" --why "shows how much room is left" \
    --page "https://example.com" --why "a step can be a web page" \
    --step "Look at the page" \
    --step "Come back here and press Enter"
`)
}

func printList(w io.Writer, list core.List) {
	if list.Title != "" {
		_, _ = fmt.Fprintf(w, "%s\n", list.Title)
	}
	if list.Host != "" {
		_, _ = fmt.Fprintf(w, "Host: %s\n", list.Host)
	}
	for i, item := range list.Items {
		if item.IsPage() {
			_, _ = fmt.Fprintf(w, "%d. web page: %s\n", i+1, item.Page)
			if item.Why != "" {
				_, _ = fmt.Fprintf(w, "   %s\n", item.Why)
			}
			for j, step := range item.Steps {
				_, _ = fmt.Fprintf(w, "   %d. %s\n", j+1, step)
			}
			continue
		}
		_, _ = fmt.Fprintf(w, "%d. %s\n", i+1, item.Do)
		if item.Why != "" {
			_, _ = fmt.Fprintf(w, "   %s\n", item.Why)
		}
	}
}

func resolveKeepDir(d deps) (string, error) {
	if d.keepDir != "" {
		return d.keepDir, nil
	}
	return keep.DefaultDir()
}

func resolveSettingsPath(d deps) (string, error) {
	if d.settingsPath != "" {
		return d.settingsPath, nil
	}
	return settings.DefaultPath()
}

func runNoArgs(ctx context.Context, d deps) int {
	dir, err := resolveKeepDir(d)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "error: %v\n", err)
		return exitFail
	}

	if !d.isTTY() {
		n, err := keep.Count(dir)
		if err != nil {
			_, _ = fmt.Fprintf(d.stderr, "error: %v\n", err)
			return exitFail
		}
		_, _ = fmt.Fprintf(d.stdout, "%d list(s) waiting.\n", n)
		return exitOK
	}

	list, more, ok, err := keep.Next(dir)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "error: %v\n", err)
		return exitFail
	}
	if !ok {
		_, _ = fmt.Fprintln(d.stdout, "No lists waiting. Your AI makes them; to try one yourself: sudoify --help")
		if d.euid != 0 && keepDirMissing(dir) {
			if !tellai.Offer(d.homeDir, d.progPath, d.stdin, d.stdout, d.stderr) {
				return exitFail
			}
		}
		return exitOK
	}
	if err := check.List(list); err != nil {
		writeRefusal(d.stderr, fmt.Sprintf("refused: %v", err))
		return exitRefused
	}
	if list.Host == "" {
		if list.From == "" || !filepath.IsAbs(list.From) {
			writeRefusal(d.stderr, fmt.Sprintf("refused: invalid folder %s", strconv.QuoteToASCII(list.From)))
			return exitRefused
		}
		if err := d.chdir(list.From); err != nil {
			var cause error = err
			var pathErr *os.PathError
			if errors.As(err, &pathErr) && pathErr.Err != nil {
				cause = pathErr.Err
			}
			writeRefusal(d.stderr, fmt.Sprintf("refused: cannot enter folder %s: %v", strconv.QuoteToASCII(list.From), cause))
			return exitRefused
		}
	}
	if err := picker.Run(ctx, list, d.openTerm(), d.runner, picker.Options{Waiting: more, Now: d.now}); err != nil {
		if errors.Is(err, picker.ErrFailed) {
			return exitFail
		}
		_, _ = fmt.Fprintf(d.stderr, "error: %v\n", err)
		return exitFail
	}
	return exitOK
}

func run(ctx context.Context, args []string, d deps) int {
	if len(args) == 0 {
		return runNoArgs(ctx, d)
	}

	p, err := parseArgs(args)
	if err != nil {
		writeRefusal(d.stderr, err.Error())
		return exitRefused
	}
	if p.help {
		writeUsage(d.stdout)
		return exitOK
	}
	if p.version {
		_, _ = fmt.Fprintf(d.stdout, "sudoify %s\n", version)
		return exitOK
	}

	list := core.List{
		Title: p.title,
		Host:  p.host,
		Items: p.items,
	}

	if err := check.List(list); err != nil {
		writeRefusal(d.stderr, fmt.Sprintf("refused: %v", err))
		return exitRefused
	}

	if p.print {
		printList(d.stdout, list)
		return exitOK
	}

	if d.isTTY() {
		if err := picker.Run(ctx, list, d.openTerm(), d.runner, picker.Options{Now: d.now}); err != nil {
			if errors.Is(err, picker.ErrFailed) {
				return exitFail
			}
			_, _ = fmt.Fprintf(d.stderr, "error: %v\n", err)
			return exitFail
		}
		return exitOK
	}

	return keepList(list, d)
}

func keepList(list core.List, d deps) int {
	dir, err := resolveKeepDir(d)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "error: %v\n", err)
		return exitFail
	}
	from, err := d.getwd()
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "error: get working directory: %v\n", err)
		return exitFail
	}
	list.From = from
	list.Made = d.now()

	if err := keep.Save(dir, list); err != nil {
		_, _ = fmt.Fprintf(d.stderr, "error: %v\n", err)
		return exitFail
	}
	_, _ = fmt.Fprintf(d.stdout, "Kept %d command(s). Ask the person to run \"sudoify\" in a terminal.\n", len(list.Items))

	cfgPath, err := resolveSettingsPath(d)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "warning: %s\n", oneLine(err.Error()))
		return exitOK
	}
	cfg, err := settings.Load(cfgPath)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "warning: %s\n", oneLine(err.Error()))
		return exitOK
	}
	if len(cfg.WindowCmd) > 0 {
		if err := d.startWindow(cfg.WindowCmd, settings.WindowEnv(d.environ())); err != nil {
			_, _ = fmt.Fprintf(d.stderr, "warning: %s\n", oneLine(err.Error()))
			return exitOK
		}
	}
	return exitOK
}

func keepDirMissing(dir string) bool {
	_, err := os.Lstat(dir)
	return errors.Is(err, os.ErrNotExist)
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
