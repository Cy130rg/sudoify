package picker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"sudoify/internal/check"
	"sudoify/internal/core"
	"sudoify/internal/run"
	"sudoify/internal/term"
	"sudoify/internal/view"
)

// ErrFailed is returned by Run when the picker ended normally and at least one
// command is marked failed. It is never joined with another error.
var ErrFailed = errors.New("one or more commands failed")

const (
	startupGuard = time.Second
	drawPrefix   = "\x1b[!p\x1b[0m\x1b(B\x0f\x1b[4l\x1b[?6l\x1b[?69l\x1b[r\x1b[?7l\x1b[2J\x1b[H"
)

// Options carries metadata and dependencies for a picker session.
type Options struct {
	// Waiting is the number of additional kept lists waiting behind this one.
	Waiting int
	// Now returns the current time for input guards. When nil, time.Now is used.
	Now func() time.Time
}

// Run displays list on t, reads single key presses, and executes approved
// commands through r.
//
// Contract:
//   - Uses check, view, term, and run only through what they export.
//   - Enters raw mode, drains buffered input, draws once, and discards every
//     key arriving within one second after that first drawing.
//   - Refuses to run the selected command if view.Rows reports it does not fit
//     whole on screen, or if the terminal size changed since the last draw.
//   - Before r.Run, r.Auth, and t.Edit, gives the terminal back with
//     restore(); afterwards calls t.Raw() again, then t.Drain(), then redraws.
//     A command must never run in raw mode, and bash cannot edit a long line
//     while line wrap is off.
//   - Calls t.Drain() after every command that ran, waits for Enter, and calls
//     t.Drain() again before moving on.
//   - A finished or skipped command runs again only on r.
//   - If r.Auth ran, r.Deauth runs when the picker ends, on every way out.
//   - For a kept list, shows when it was made, from which folder, and how many
//     more wait (opts.Waiting), and waits for Enter before leaving.
//   - Returns ErrFailed when exiting normally with any failed command.
func Run(ctx context.Context, list core.List, t term.Terminal, r run.Runner, opts Options) error {
	if len(list.Items) == 0 {
		return nil
	}

	items := make([]core.Item, len(list.Items))
	copy(items, list.Items)
	statuses := make([]core.Status, len(items))
	workList := list
	workList.Items = items

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	var currentRestore func()
	restoreTerminal := func() {
		if currentRestore != nil {
			fn := currentRestore
			currentRestore = nil
			fn()
		}
	}

	authed := false
	deauthed := false
	deauthIfNeeded := func() {
		if authed && !deauthed {
			deauthed = true
			_ = r.Deauth(context.WithoutCancel(ctx))
		}
	}

	defer func() {
		restoreTerminal()
		deauthIfNeeded()
	}()

	enterRawAndDrain := func() error {
		restore, err := t.Raw()
		currentRestore = restore
		if err != nil {
			return fmt.Errorf("enter raw mode: %w", err)
		}
		if err := t.Drain(); err != nil {
			return fmt.Errorf("drain input: %w", err)
		}
		return nil
	}

	selected := 0
	note := ""
	drawnRows := 0
	drawnCols := 0
	drawnFits := false

	draw := func() error {
		rows, cols, err := t.Size()
		if err != nil {
			return fmt.Errorf("read terminal size: %w", err)
		}
		state := view.State{
			List:     workList,
			Statuses: statuses,
			Selected: selected,
			Waiting:  opts.Waiting,
			Note:     note,
		}
		screen, err := view.Rows(state, rows, cols)
		if err != nil {
			return fmt.Errorf("render screen: %w", err)
		}
		drawnRows = rows
		drawnCols = cols
		drawnFits = screen.Fits
		if _, err := io.WriteString(t, drawPrefix+strings.Join(screen.Lines, "\n")); err != nil {
			return fmt.Errorf("write screen: %w", err)
		}
		return nil
	}

	if err := enterRawAndDrain(); err != nil {
		return err
	}
	if err := draw(); err != nil {
		return err
	}
	firstDrawAt := now()
	var pageReturnAt time.Time

loop:
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		k, err := t.Key()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("read key: %w", err)
		}

		if now().Sub(firstDrawAt) < startupGuard {
			continue
		}

		switch k {
		case term.KeyNone:
			continue
		case term.KeyUp:
			selected = (selected - 1 + len(items)) % len(items)
			note = ""
			if err := draw(); err != nil {
				return err
			}
		case term.KeyDown:
			selected = (selected + 1) % len(items)
			note = ""
			if err := draw(); err != nil {
				return err
			}
		case term.KeyQuit, term.KeyEsc:
			break loop
		case term.KeySkip:
			if statuses[selected] != core.Pending {
				note = "already done"
				if err := draw(); err != nil {
					return err
				}
				continue
			}
			statuses[selected] = core.Skipped
			note = ""
			next := nextPending(statuses, selected)
			if next < 0 {
				break loop
			}
			selected = next
			if err := draw(); err != nil {
				return err
			}
		case term.KeyEdit:
			if items[selected].IsPage() {
				note = "web page steps cannot be edited"
				if err := draw(); err != nil {
					return err
				}
				continue
			}
			restoreTerminal()
			_, _ = io.WriteString(t, "\n")
			edited, editErr := t.Edit("edit> ", items[selected].Do)
			rawDrainErr := enterRawAndDrain()
			if editErr != nil {
				return fmt.Errorf("edit command: %w", editErr)
			}
			if rawDrainErr != nil {
				return rawDrainErr
			}
			if edited != items[selected].Do {
				candItems := make([]core.Item, len(items))
				copy(candItems, items)
				candItems[selected].Do = edited
				cand := workList
				cand.Items = candItems
				if checkErr := check.List(cand); checkErr != nil {
					note = "edit refused: " + checkErr.Error()
				} else {
					items[selected].Do = edited
					statuses[selected] = core.Pending
					note = ""
				}
			}
			if err := draw(); err != nil {
				return err
			}
		case term.KeyEnter, term.KeyRerun:
			if k == term.KeyEnter && !pageReturnAt.IsZero() {
				if now().Sub(pageReturnAt) < startupGuard {
					continue
				}
				pageReturnAt = time.Time{}
			}
			isPage := items[selected].IsPage()
			if k == term.KeyEnter && statuses[selected] != core.Pending {
				if isPage {
					note = "already done: press r to open it again"
				} else {
					note = "already done: press r to run it again"
				}
				if err := draw(); err != nil {
					return err
				}
				continue
			}
			if k == term.KeyRerun && statuses[selected] == core.Pending {
				if isPage {
					note = "not opened yet: press Enter to open"
				} else {
					note = "not run yet: press Enter to run"
				}
				if err := draw(); err != nil {
					return err
				}
				continue
			}
			if !drawnFits {
				if isPage {
					note = "cannot open: page does not fit whole"
				} else {
					note = "cannot run: command does not fit whole"
				}
				if err := draw(); err != nil {
					return err
				}
				continue
			}

			curRows, curCols, err := t.Size()
			if err != nil {
				return fmt.Errorf("read terminal size: %w", err)
			}
			if curRows != drawnRows || curCols != drawnCols {
				if err := draw(); err != nil {
					return err
				}
				continue
			}
			checkState := view.State{
				List:     workList,
				Statuses: statuses,
				Selected: selected,
				Waiting:  opts.Waiting,
				Note:     note,
			}
			checkScreen, err := view.Rows(checkState, curRows, curCols)
			if err != nil {
				return fmt.Errorf("render screen: %w", err)
			}
			if !checkScreen.Fits {
				if err := draw(); err != nil {
					return err
				}
				continue
			}

			if isPage {
				newStatus, statusChanged, quit, nextNote, err := runPageStep(ctx, workList, statuses, selected, opts.Waiting, t, r, now)
				if err != nil {
					return err
				}
				if statusChanged {
					statuses[selected] = newStatus
				}
				if quit {
					break loop
				}
				note = nextNote
				if statuses[selected] == core.OK || statuses[selected] == core.Skipped {
					next := nextPending(statuses, selected)
					if next < 0 {
						break loop
					}
					selected = next
				}
				if err := draw(); err != nil {
					return err
				}
				if err := t.Drain(); err != nil {
					return fmt.Errorf("drain input: %w", err)
				}
				pageReturnAt = now()
				continue
			}

			pageReturnAt = time.Time{}
			restoreTerminal()

			if list.Host == "" && !authed && hasSudoWord(items[selected].Do) {
				_, _ = io.WriteString(t, "\n")
				if authErr := r.Auth(ctx); authErr != nil {
					if err := enterRawAndDrain(); err != nil {
						return err
					}
					note = "sudo auth failed"
					if err := draw(); err != nil {
						return err
					}
					continue
				}
				authed = true
			}

			if list.Host != "" {
				_, _ = fmt.Fprintf(t, "\n[%s] $ %s\n", list.Host, items[selected].Do)
			} else {
				_, _ = fmt.Fprintf(t, "\n$ %s\n", items[selected].Do)
			}

			runErr := r.Run(ctx, items[selected], list.Host)
			if runErr == nil {
				statuses[selected] = core.OK
				_, _ = io.WriteString(t, "✓ ok\n")
			} else {
				statuses[selected] = core.Failed
				if code := exitCode(runErr); code < 0 {
					_, _ = io.WriteString(t, "✗ stopped\n")
				} else {
					_, _ = fmt.Fprintf(t, "✗ exit %d\n", code)
				}
			}

			_, _ = io.WriteString(t, "Press Enter to continue...\n")
			if err := enterRawAndDrain(); err != nil {
				return err
			}

			quitAfterRun, err := waitForEnter(t)
			if err != nil {
				return err
			}
			if err := t.Drain(); err != nil {
				return fmt.Errorf("drain input: %w", err)
			}
			if quitAfterRun {
				break loop
			}

			note = ""
			next := nextPending(statuses, selected)
			if next < 0 {
				break loop
			}
			selected = next
			if err := draw(); err != nil {
				return err
			}
		}
	}

	restoreTerminal()
	deauthIfNeeded()

	notRun := 0
	anyFailed := false
	_, _ = io.WriteString(t, "\n")
	for i, item := range items {
		label := item.Do
		if item.IsPage() {
			label = "web page: " + item.Page
		}
		_, _ = fmt.Fprintf(t, "%s %d. %s\n", markForStatus(statuses[i]), i+1, label)
		switch statuses[i] {
		case core.Pending, core.Skipped:
			notRun++
		case core.Failed:
			anyFailed = true
		}
	}
	_, _ = fmt.Fprintf(t, "%d not run.\n", notRun)

	if !list.Made.IsZero() {
		_, _ = fmt.Fprintf(t, "%d more waiting.\nPress Enter to close...\n", opts.Waiting)
		if err := enterRawAndDrain(); err != nil {
			return err
		}
		_, err := waitForEnter(t)
		restoreTerminal()
		if err != nil {
			return err
		}
	}

	if anyFailed {
		return ErrFailed
	}
	return nil
}

func runPageStep(ctx context.Context, list core.List, statuses []core.Status, itemIdx, waiting int, t term.Terminal, r run.Runner, now func() time.Time) (newStatus core.Status, statusChanged bool, quit bool, note string, retErr error) {
	item := list.Items[itemIdx]
	stepIdx := 0
	openFailed := false
	pageRows := 0
	pageCols := 0
	pageFits := false
	leftPage := false
	var drawMu sync.Mutex

	drawAtLocked := func(rows, cols int) error {
		state := view.PageState{
			List:       list,
			Statuses:   statuses,
			Item:       itemIdx,
			Current:    stepIdx,
			Waiting:    waiting,
			OpenFailed: openFailed,
		}
		screen, err := view.PageRows(state, rows, cols)
		if err != nil {
			return fmt.Errorf("render page screen: %w", err)
		}
		pageRows = rows
		pageCols = cols
		pageFits = screen.Fits
		if _, err := io.WriteString(t, drawPrefix+strings.Join(screen.Lines, "\n")); err != nil {
			return fmt.Errorf("write screen: %w", err)
		}
		return nil
	}

	drawPage := func() error {
		rows, cols, err := t.Size()
		if err != nil {
			return fmt.Errorf("read terminal size: %w", err)
		}
		drawMu.Lock()
		defer drawMu.Unlock()
		return drawAtLocked(rows, cols)
	}

	var stopCh chan struct{}
	var watchDone chan struct{}
	stopWatch := func(leaving bool) {
		if leaving {
			drawMu.Lock()
			leftPage = true
			drawMu.Unlock()
		}
		if stopCh != nil {
			close(stopCh)
			<-watchDone
			stopCh = nil
			watchDone = nil
		}
	}
	startWatch := func(ch <-chan error) {
		if ch == nil {
			return
		}
		sc := make(chan struct{})
		wd := make(chan struct{})
		stopCh = sc
		watchDone = wd
		go func() {
			defer close(wd)
			select {
			case err, ok := <-ch:
				if !ok || err == nil {
					return
				}
				drawMu.Lock()
				if !leftPage && pageRows > 0 && pageCols > 0 {
					openFailed = true
					_ = drawAtLocked(pageRows, pageCols)
				}
				drawMu.Unlock()
			case <-sc:
			}
		}()
	}
	defer stopWatch(true)

	openErrCh, openErr := r.Open(item.Page)
	openFailed = openErr != nil

	if err := drawPage(); err != nil {
		return 0, false, false, "", err
	}
	if err := t.Drain(); err != nil {
		return 0, false, false, "", fmt.Errorf("drain input: %w", err)
	}
	openedAt := now()
	if openErr == nil {
		startWatch(openErrCh)
	}

	for {
		if err := ctx.Err(); err != nil {
			return 0, false, false, "", err
		}
		k, err := t.Key()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, false, true, "", nil
			}
			return 0, false, false, "", fmt.Errorf("read key: %w", err)
		}

		switch k {
		case term.KeyNone, term.KeyDown, term.KeyEdit:
			continue
		case term.KeyUp:
			drawMu.Lock()
			if stepIdx == 0 {
				drawMu.Unlock()
				continue
			}
			stepIdx--
			drawMu.Unlock()
			if err := drawPage(); err != nil {
				return 0, false, false, "", err
			}
		case term.KeyQuit, term.KeyEsc:
			return 0, false, true, "", nil
		case term.KeySkip:
			drawMu.Lock()
			leftPage = true
			skippedAfter := stepIdx
			drawMu.Unlock()
			return core.Skipped, true, false, fmt.Sprintf("Step %d skipped after %d of %d directions.", itemIdx+1, skippedAfter, len(item.Steps)), nil
		case term.KeyRerun:
			curRows, curCols, err := t.Size()
			if err != nil {
				return 0, false, false, "", fmt.Errorf("read terminal size: %w", err)
			}
			drawMu.Lock()
			checkScreen, err := view.PageRows(view.PageState{
				List:       list,
				Statuses:   statuses,
				Item:       itemIdx,
				Current:    stepIdx,
				Waiting:    waiting,
				OpenFailed: openFailed,
			}, curRows, curCols)
			if err != nil {
				drawMu.Unlock()
				return 0, false, false, "", fmt.Errorf("render page screen: %w", err)
			}
			if !checkScreen.Fits {
				drawErr := drawAtLocked(curRows, curCols)
				drawMu.Unlock()
				if drawErr != nil {
					return 0, false, false, "", drawErr
				}
				continue
			}
			drawMu.Unlock()

			stopWatch(false)
			ch, oErr := r.Open(item.Page)
			drawMu.Lock()
			openFailed = oErr != nil
			drawErr := drawAtLocked(curRows, curCols)
			drawMu.Unlock()
			if drawErr != nil {
				return 0, false, false, "", drawErr
			}
			if err := t.Drain(); err != nil {
				return 0, false, false, "", fmt.Errorf("drain input: %w", err)
			}
			openedAt = now()
			if oErr == nil {
				startWatch(ch)
			}
		case term.KeyEnter:
			if now().Sub(openedAt) < startupGuard {
				continue
			}
			curRows, curCols, err := t.Size()
			if err != nil {
				return 0, false, false, "", fmt.Errorf("read terminal size: %w", err)
			}
			drawMu.Lock()
			needRedraw := !pageFits || curRows != pageRows || curCols != pageCols
			if needRedraw {
				drawErr := drawAtLocked(curRows, curCols)
				drawMu.Unlock()
				if drawErr != nil {
					return 0, false, false, "", drawErr
				}
				continue
			}
			if stepIdx == len(item.Steps)-1 {
				leftPage = true
				drawMu.Unlock()
				return core.OK, true, false, "", nil
			}
			stepIdx++
			drawErr := drawAtLocked(curRows, curCols)
			drawMu.Unlock()
			if drawErr != nil {
				return 0, false, false, "", drawErr
			}
		}
	}
}

func waitForEnter(t term.Terminal) (quit bool, err error) {
	for {
		k, err := t.Key()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return true, nil
			}
			return false, fmt.Errorf("read key: %w", err)
		}
		switch k {
		case term.KeyEnter:
			return false, nil
		case term.KeyQuit, term.KeyEsc:
			return true, nil
		}
	}
}

func nextPending(statuses []core.Status, from int) int {
	n := len(statuses)
	for offset := 1; offset <= n; offset++ {
		idx := (from + offset) % n
		if statuses[idx] == core.Pending {
			return idx
		}
	}
	return -1
}

func markForStatus(s core.Status) string {
	switch s {
	case core.OK:
		return "✓"
	case core.Failed:
		return "✗"
	case core.Skipped:
		return "–"
	default:
		return " "
	}
}

func exitCode(err error) int {
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) {
		return ec.ExitCode()
	}
	return 1
}

func hasSudoWord(cmd string) bool {
	const word = "sudo"
	for i := 0; i <= len(cmd)-len(word); {
		idx := strings.Index(cmd[i:], word)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + len(word)
		leftOK := start == 0 || !isWordByte(cmd[start-1])
		rightOK := end == len(cmd) || !isWordByte(cmd[end])
		if leftOK && rightOK {
			return true
		}
		i = start + 1
	}
	return false
}

func isWordByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}
