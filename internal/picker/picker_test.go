package picker_test

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"sudoify/internal/core"
	"sudoify/internal/picker"
	runfake "sudoify/internal/run/fake"
	"sudoify/internal/term"
	termfake "sudoify/internal/term/fake"
	"sudoify/internal/view"
)

type exitCodeError struct{ code int }

func (e exitCodeError) Error() string { return "exit" }
func (e exitCodeError) ExitCode() int { return e.code }

type deauthCtxRunner struct {
	*runfake.Runner
	deauthCtxErr error
}

func (r *deauthCtxRunner) Deauth(ctx context.Context) error {
	r.deauthCtxErr = ctx.Err()
	return r.Runner.Deauth(ctx)
}

func pastStartupClock() func() time.Time {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	calls := 0
	return func() time.Time {
		calls++
		return base.Add(time.Duration(calls) * 2 * time.Second)
	}
}

func TestPickerEnterRunsOnceMovesOnAndExits(t *testing.T) {
	ft := termfake.New(24, 80,
		term.KeyEnter, // run cmd 1
		term.KeyEnter, // continue after cmd 1
		term.KeyEnter, // run cmd 2
		term.KeyEnter, // continue after cmd 2 -> all done
	)
	fr := &runfake.Runner{}
	list := core.List{
		Title: "Demo",
		Items: []core.Item{
			{Do: "echo one", Why: "first"},
			{Do: "echo two", Why: "second"},
		},
	}

	err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()})
	if err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.Calls) != 2 {
		t.Fatalf("Calls = %d, want 2: %+v", len(fr.Calls), fr.Calls)
	}
	if fr.Calls[0].Item.Do != "echo one" || fr.Calls[1].Item.Do != "echo two" {
		t.Fatalf("unexpected calls: %+v", fr.Calls)
	}
	out := ft.String()
	for _, want := range []string{"$ echo one", "$ echo two", "✓ ok", "0 not run."} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	if ft.Restores != ft.RawCalls || ft.Restores < 1 {
		t.Fatalf("Restores=%d RawCalls=%d, want equal and >= 1", ft.Restores, ft.RawCalls)
	}
}

func TestPickerFailureIsMarkedAndReturnsErrFailed(t *testing.T) {
	ft := termfake.New(24, 80,
		term.KeyEnter,
		term.KeyEnter,
		term.KeyQuit,
	)
	fr := &runfake.Runner{RunErrs: []error{exitCodeError{code: 42}}}
	list := core.List{
		Title: "Fail test",
		Items: []core.Item{
			{Do: "false"},
			{Do: "echo skipped"},
		},
	}

	err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()})
	if !errors.Is(err, picker.ErrFailed) {
		t.Fatalf("picker.Run error = %v, want %v", err, picker.ErrFailed)
	}
	out := ft.String()
	for _, want := range []string{"✗ exit 42", "✗ 1. false", "  2. echo skipped", "1 not run."} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestPickerFinishedCommandRunsAgainOnlyOnR(t *testing.T) {
	ft := termfake.New(24, 80,
		term.KeyEnter, // run cmd 1
		term.KeyEnter, // continue -> moves to cmd 2
		term.KeyUp,    // back to cmd 1
		term.KeyEnter, // must NOT run; shows note
		term.KeyRerun, // runs cmd 1 again
		term.KeyEnter, // continue
		term.KeyQuit,
	)
	fr := &runfake.Runner{}
	list := core.List{
		Title: "Rerun",
		Items: []core.Item{
			{Do: "echo one"},
			{Do: "echo two"},
		},
	}

	err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()})
	if err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.Calls) != 2 {
		t.Fatalf("Calls = %d, want 2: %+v", len(fr.Calls), fr.Calls)
	}
	if !strings.Contains(ft.String(), "already done: press r to run it again") {
		t.Fatalf("output missing already-done note:\n%s", ft.String())
	}
}

func TestPickerSkipAndWrapAround(t *testing.T) {
	ft := termfake.New(24, 80,
		term.KeyUp,    // wraps from 0 to 2
		term.KeyEnter, // runs cmd 3
		term.KeyEnter, // continue -> wraps to 0
		term.KeySkip,  // skips cmd 1 -> moves to 1
		term.KeyDown,  // moves to 2
		term.KeyDown,  // wraps to 0
		term.KeyQuit,
	)
	fr := &runfake.Runner{}
	list := core.List{
		Title: "Wrap",
		Items: []core.Item{
			{Do: "echo one"},
			{Do: "echo two"},
			{Do: "echo three"},
		},
	}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Item.Do != "echo three" {
		t.Fatalf("Calls = %+v, want only echo three", fr.Calls)
	}
	out := ft.String()
	for _, want := range []string{"– 1. echo one", "  2. echo two", "✓ 3. echo three", "2 not run."} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestPickerEscapeAndCtrlCRunNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  term.Key
	}{
		{name: "esc", key: term.KeyEsc},
		{name: "quit_ctrlc", key: term.KeyQuit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ft := termfake.New(24, 80, tc.key)
			fr := &runfake.Runner{}
			list := core.List{
				Title: "Leave",
				Items: []core.Item{{Do: "sudo rm -rf /tmp/x"}},
			}
			if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
				t.Fatalf("picker.Run error = %v", err)
			}
			if len(fr.Calls) != 0 || fr.AuthCalls != 0 || fr.DeauthCalls != 0 {
				t.Fatalf("runner must not be called: %+v", fr)
			}
			if ft.Restores != ft.RawCalls || ft.Restores < 1 {
				t.Fatalf("Restores=%d RawCalls=%d", ft.Restores, ft.RawCalls)
			}
		})
	}
}

func TestPickerEditAcceptedRefusedAndResetsDone(t *testing.T) {
	ft := termfake.New(24, 80,
		term.KeyEnter, // run original
		term.KeyEnter, // continue
		term.KeyUp,    // back to cmd 1 (now OK)
		term.KeyEdit,  // refused edit (3 spaces)
		term.KeyEdit,  // accepted edit -> resets to Pending
		term.KeyEnter, // runs edited command
		term.KeyEnter, // continue
		term.KeyQuit,
	)
	ft.Edits = []string{
		"echo   bad",
		"echo edited",
	}
	fr := &runfake.Runner{}
	list := core.List{
		Title: "Edit",
		Items: []core.Item{
			{Do: "echo original"},
			{Do: "echo second"},
		},
	}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.Calls) != 2 {
		t.Fatalf("Calls = %+v, want 2 calls", fr.Calls)
	}
	if fr.Calls[0].Item.Do != "echo original" || fr.Calls[1].Item.Do != "echo edited" {
		t.Fatalf("Calls = %+v, want original then edited", fr.Calls)
	}
	if !strings.Contains(ft.String(), "edit refused:") {
		t.Fatalf("output missing refused edit note:\n%s", ft.String())
	}
}

type typeAheadTerm struct {
	*termfake.Terminal
	drainHook    func()
	keyHook      func()
	afterKeyHook func(term.Key)
}

func (t *typeAheadTerm) Drain() error {
	if t.drainHook != nil {
		t.drainHook()
	}
	return t.Terminal.Drain()
}

func (t *typeAheadTerm) Key() (term.Key, error) {
	if t.keyHook != nil {
		t.keyHook()
	}
	k, err := t.Terminal.Key()
	if err == nil && t.afterKeyHook != nil {
		t.afterKeyHook(k)
	}
	return k, err
}

type hookRunner struct {
	*runfake.Runner
	onRun func()
}

func (r *hookRunner) Run(ctx context.Context, item core.Item, host string) error {
	if r.onRun != nil {
		r.onRun()
	}
	return r.Runner.Run(ctx, item, host)
}

func TestPickerTypeAheadDuringRunStartsNothing(t *testing.T) {
	base := termfake.New(24, 80, term.KeyEnter)
	phase := 0
	ft := &typeAheadTerm{
		Terminal: base,
		keyHook: func() {
			if phase == 1 {
				t.Fatal("Key called before post-run Drain cleared type-ahead Enters")
			}
			if phase == 3 {
				t.Fatal("Key called before post-waitForEnter Drain cleared stray Enter")
			}
		},
		afterKeyHook: func(term.Key) {
			if phase == 2 {
				phase = 3
			}
		},
		drainHook: func() {
			switch phase {
			case 1:
				if len(base.Keys) != 5 {
					t.Fatalf("expected 5 buffered type-ahead Enters, got %d", len(base.Keys))
				}
				base.Keys = []term.Key{term.KeyEnter, term.KeyEnter}
				phase = 2
			case 3:
				if len(base.Keys) != 1 {
					t.Fatalf("expected 1 buffered stray Enter, got %d", len(base.Keys))
				}
				base.Keys = []term.Key{term.KeyQuit}
				phase = 4
			}
		},
	}
	fr := &hookRunner{
		Runner: &runfake.Runner{},
		onRun: func() {
			for i := 0; i < 5; i++ {
				base.Keys = append(base.Keys, term.KeyEnter)
			}
			phase = 1
		},
	}
	list := core.List{
		Title: "TypeAhead",
		Items: []core.Item{
			{Do: "echo one"},
			{Do: "echo two"},
		},
	}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if phase != 4 {
		t.Fatalf("phase = %d, want 4", phase)
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Item.Do != "echo one" {
		t.Fatalf("Calls = %+v, want 1 call to echo one (type-ahead Enters must start nothing)", fr.Calls)
	}
}

func TestPickerMultiKeyAndPasteStartNothing(t *testing.T) {
	ft := termfake.New(24, 80,
		term.ParseKey([]byte("\r\r")),
		term.ParseKey([]byte("echo hi\r")),
		term.KeyQuit,
	)
	fr := &runfake.Runner{}
	list := core.List{
		Title: "Paste",
		Items: []core.Item{{Do: "echo safe"}},
	}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("Calls = %+v, want 0", fr.Calls)
	}
}

type resizeOnKeyTerm struct {
	*termfake.Terminal
	onKey func(term.Key)
}

func (t *resizeOnKeyTerm) Key() (term.Key, error) {
	k, err := t.Terminal.Key()
	if err == nil && t.onKey != nil {
		t.onKey(k)
	}
	return k, err
}

func TestPickerTooLongAndShrinkPreventRun(t *testing.T) {
	longCmd := strings.Repeat("abcdefghij", 30)

	t.Run("too long blocks Enter and r", func(t *testing.T) {
		list := core.List{
			Title: "Small",
			Items: []core.Item{
				{Do: longCmd},
				{Do: "echo ok"},
			},
		}

		ft := termfake.New(5, 40,
			term.KeyEnter, // blocked
			term.KeyQuit,
		)
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("Calls = %+v, want 0", fr.Calls)
		}
		if !strings.Contains(ft.String(), "cannot run: command does not fit whole") {
			t.Fatalf("output missing fit-refusal note:\n%s", ft.String())
		}

		ft2 := termfake.New(5, 40,
			term.KeySkip,  // mark oversized item 0 as skipped, advance to item 1
			term.KeyUp,    // return to skipped oversized item 0
			term.KeyRerun, // blocked by fit check (not "not run yet")
			term.KeyQuit,
		)
		fr2 := &runfake.Runner{}
		if err := picker.Run(context.Background(), list, ft2, fr2, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr2.Calls) != 0 {
			t.Fatalf("Calls = %+v, want 0", fr2.Calls)
		}
		out2 := ft2.String()
		if !strings.Contains(out2, "cannot run: command does not fit whole") {
			t.Fatalf("output missing fit-refusal note:\n%s", out2)
		}
		if strings.Contains(out2, "not run yet") {
			t.Fatalf("r hit 'not run yet' instead of fit refusal:\n%s", out2)
		}
	})

	t.Run("window shrinks between draw and Enter", func(t *testing.T) {
		base := termfake.New(24, 80, term.KeyEnter, term.KeyQuit)
		shrunk := false
		ft := &resizeOnKeyTerm{
			Terminal: base,
			onKey: func(k term.Key) {
				if k == term.KeyEnter && !shrunk {
					shrunk = true
					base.Rows = 5
					base.Cols = 40
				}
			},
		}
		fr := &runfake.Runner{}
		list := core.List{Title: "Shrink", Items: []core.Item{{Do: longCmd}}}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("Calls = %+v, want 0 after shrink before Enter", fr.Calls)
		}
	})

	t.Run("window shrinks between draw and r", func(t *testing.T) {
		base := termfake.New(24, 80,
			term.KeyEnter, // run item 0
			term.KeyEnter, // continue -> item 1
			term.KeyUp,    // back to item 0
			term.KeyRerun, // shrink happens here
			term.KeyQuit,
		)
		shrunk := false
		ft := &resizeOnKeyTerm{
			Terminal: base,
			onKey: func(k term.Key) {
				if k == term.KeyRerun && !shrunk {
					shrunk = true
					base.Rows = 5
					base.Cols = 40
				}
			},
		}
		fr := &runfake.Runner{}
		list := core.List{
			Title: "ShrinkRerun",
			Items: []core.Item{
				{Do: longCmd},
				{Do: "echo ok"},
			},
		}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.Calls) != 1 {
			t.Fatalf("Calls = %+v, want 1 after shrink before r", fr.Calls)
		}
	})

	t.Run("host longer than line blocks Enter", func(t *testing.T) {
		ft := termfake.New(24, 24, term.KeyEnter, term.KeyQuit)
		fr := &runfake.Runner{}
		list := core.List{
			Title: "Deploy",
			Host:  "very-long-host.prod.example.internal",
			Items: []core.Item{{Do: "echo hi"}},
		}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("Calls = %+v, want 0 when host does not fit", fr.Calls)
		}
	})
}

func TestPickerAuthAndDeauthLifecycle(t *testing.T) {
	t.Run("never without key press", func(t *testing.T) {
		ft := termfake.New(24, 80, term.KeyQuit)
		fr := &runfake.Runner{}
		list := core.List{Items: []core.Item{{Do: "sudo id"}}}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("error = %v", err)
		}
		if fr.AuthCalls != 0 || fr.DeauthCalls != 0 {
			t.Fatalf("Auth=%d Deauth=%d, want 0, 0", fr.AuthCalls, fr.DeauthCalls)
		}
	})

	t.Run("once for two sudo commands and deauth on finish", func(t *testing.T) {
		ft := termfake.New(24, 80,
			term.KeyEnter, term.KeyEnter,
			term.KeyEnter, term.KeyEnter,
		)
		fr := &runfake.Runner{}
		list := core.List{Items: []core.Item{
			{Do: "sudo first"},
			{Do: "/usr/bin/sudo second"},
		}}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("error = %v", err)
		}
		if fr.AuthCalls != 1 || fr.DeauthCalls != 1 {
			t.Fatalf("Auth=%d Deauth=%d, want 1, 1", fr.AuthCalls, fr.DeauthCalls)
		}
	})

	t.Run("word boundary skips sudoify", func(t *testing.T) {
		ft := termfake.New(24, 80, term.KeyEnter, term.KeyEnter)
		fr := &runfake.Runner{}
		list := core.List{Items: []core.Item{{Do: "echo sudoify /etc/sudoers"}}}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("error = %v", err)
		}
		if fr.AuthCalls != 0 || fr.DeauthCalls != 0 {
			t.Fatalf("Auth=%d Deauth=%d, want 0, 0", fr.AuthCalls, fr.DeauthCalls)
		}
	})

	t.Run("never with host", func(t *testing.T) {
		ft := termfake.New(24, 80, term.KeyEnter, term.KeyEnter)
		fr := &runfake.Runner{}
		list := core.List{Host: "alice@box.example", Items: []core.Item{{Do: "sudo id"}}}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("error = %v", err)
		}
		if fr.AuthCalls != 0 || fr.DeauthCalls != 0 {
			t.Fatalf("Auth=%d Deauth=%d, want 0, 0", fr.AuthCalls, fr.DeauthCalls)
		}
	})

	t.Run("auth failure runs nothing and skips deauth", func(t *testing.T) {
		ft := termfake.New(24, 80, term.KeyEnter, term.KeyQuit)
		fr := &runfake.Runner{AuthErr: errors.New("denied")}
		list := core.List{Items: []core.Item{{Do: "sudo id"}}}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("error = %v", err)
		}
		if fr.AuthCalls != 1 || fr.DeauthCalls != 0 || len(fr.Calls) != 0 {
			t.Fatalf("unexpected state: Auth=%d Deauth=%d Calls=%d", fr.AuthCalls, fr.DeauthCalls, len(fr.Calls))
		}
		if !strings.Contains(ft.String(), "sudo auth failed") {
			t.Fatalf("output missing sudo auth failed note:\n%s", ft.String())
		}
	})

	t.Run("deauth after quit and after error mid-session", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			keyErr  error
			cancel  bool
			wantErr error
		}{
			{name: "quit", wantErr: nil},
			{name: "error", keyErr: errors.New("boom")},
			{name: "ctx canceled", cancel: true, wantErr: context.Canceled},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				base := termfake.New(24, 80, term.KeyEnter, term.KeyEnter, term.KeyQuit)
				reads := 0
				ft := &resizeOnKeyTerm{
					Terminal: base,
					onKey: func(term.Key) {
						reads++
						if tc.keyErr != nil && reads == 2 {
							base.KeyErr = tc.keyErr
						}
						if tc.cancel && reads == 2 {
							cancel()
						}
					},
				}
				fr := &deauthCtxRunner{Runner: &runfake.Runner{}}
				list := core.List{Items: []core.Item{{Do: "sudo one"}, {Do: "echo two"}}}
				err := picker.Run(ctx, list, ft, fr, picker.Options{Now: pastStartupClock()})
				switch {
				case tc.keyErr != nil:
					if !errors.Is(err, tc.keyErr) {
						t.Fatalf("error = %v, want wrapping %v", err, tc.keyErr)
					}
				case tc.wantErr != nil:
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("error = %v, want wrapping %v", err, tc.wantErr)
					}
				default:
					if err != nil {
						t.Fatalf("error = %v, want nil", err)
					}
				}
				if fr.AuthCalls != 1 || fr.DeauthCalls != 1 {
					t.Fatalf("Auth=%d Deauth=%d, want 1, 1", fr.AuthCalls, fr.DeauthCalls)
				}
				if fr.deauthCtxErr != nil {
					t.Fatalf("Deauth received canceled context: %v", fr.deauthCtxErr)
				}
				if base.Restores != base.RawCalls || base.Restores < 1 {
					t.Fatalf("Restores=%d RawCalls=%d", base.Restores, base.RawCalls)
				}
			})
		}
	})
}

func TestPickerStoppedAndSkipAlreadyDone(t *testing.T) {
	t.Run("stopped when exit code below zero", func(t *testing.T) {
		ft := termfake.New(24, 80, term.KeyEnter, term.KeyEnter)
		fr := &runfake.Runner{RunErrs: []error{exitCodeError{code: -1}}}
		list := core.List{
			Title: "Stopped",
			Items: []core.Item{{Do: "sleep 10"}},
		}

		err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()})
		if !errors.Is(err, picker.ErrFailed) {
			t.Fatalf("picker.Run error = %v, want %v", err, picker.ErrFailed)
		}
		out := ft.String()
		if !strings.Contains(out, "✗ stopped") {
			t.Fatalf("output missing '✗ stopped':\n%s", out)
		}
		if strings.Contains(out, "✗ exit -1") {
			t.Fatalf("output must not contain '✗ exit -1':\n%s", out)
		}
	})

	t.Run("skip on failed command keeps failure and shows already done", func(t *testing.T) {
		ft := termfake.New(24, 80,
			term.KeyEnter, // run item 0 -> fail
			term.KeyEnter, // continue -> item 1
			term.KeyUp,    // back to failed item 0
			term.KeySkip,  // must not overwrite Failed
			term.KeyQuit,
		)
		fr := &runfake.Runner{RunErrs: []error{exitCodeError{code: 2}}}
		list := core.List{
			Title: "KeepFail",
			Items: []core.Item{
				{Do: "false"},
				{Do: "echo two"},
			},
		}

		err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()})
		if !errors.Is(err, picker.ErrFailed) {
			t.Fatalf("picker.Run error = %v, want %v", err, picker.ErrFailed)
		}
		out := ft.String()
		for _, want := range []string{"✗ 1. false", "already done"} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "– 1. false") {
			t.Fatalf("skip overwrote failed status:\n%s", out)
		}
	})

	t.Run("skip on already skipped command shows already done", func(t *testing.T) {
		ft := termfake.New(24, 80,
			term.KeySkip, // skip item 0 -> item 1
			term.KeyUp,   // back to skipped item 0
			term.KeySkip, // shows already done
			term.KeyQuit,
		)
		fr := &runfake.Runner{}
		list := core.List{
			Title: "AlreadySkipped",
			Items: []core.Item{
				{Do: "echo one"},
				{Do: "echo two"},
			},
		}

		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v, want nil", err)
		}
		out := ft.String()
		for _, want := range []string{"– 1. echo one", "already done"} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}
	})
}

func TestPickerRestoresTerminalOnErrors(t *testing.T) {
	cases := []struct {
		name string
		prep func(*termfake.Terminal)
	}{
		{name: "size err", prep: func(ft *termfake.Terminal) { ft.SizeErr = errors.New("size") }},
		{name: "drain err", prep: func(ft *termfake.Terminal) { ft.DrainErr = errors.New("drain") }},
		{name: "key err", prep: func(ft *termfake.Terminal) { ft.KeyErr = errors.New("key") }},
		{name: "edit err", prep: func(ft *termfake.Terminal) { ft.Keys = []term.Key{term.KeyEdit}; ft.EditErr = errors.New("edit") }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ft := termfake.New(24, 80)
			tc.prep(ft)
			fr := &runfake.Runner{}
			list := core.List{Items: []core.Item{{Do: "echo hi"}}}
			err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()})
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if ft.Restores != ft.RawCalls || ft.Restores < 1 {
				t.Fatalf("Restores=%d RawCalls=%d, want equal and >= 1", ft.Restores, ft.RawCalls)
			}
		})
	}
}

func TestPickerStartupDrainAndOneSecondGuard(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	current := base
	now := func() time.Time { return current }

	inner := termfake.New(24, 80, term.KeyEnter) // waiting BEFORE Raw()
	comb := &startupTestTerm{
		Terminal: inner,
		onDrain: func(n int) {
			if n == 1 {
				// Discard pre-start Enter, then queue one early Enter (+500ms) and one valid Enter (+1500ms).
				inner.Keys = []term.Key{term.KeyEnter, term.KeyEnter, term.KeyEnter}
			}
		},
		onKey: func(n int) {
			switch n {
			case 1:
				current = base.Add(500 * time.Millisecond)
			default:
				current = base.Add(1500 * time.Millisecond)
			}
		},
	}

	fr := &runfake.Runner{}
	list := core.List{
		Title: "Startup",
		Items: []core.Item{{Do: "echo one"}, {Do: "echo two"}},
	}

	if err := picker.Run(context.Background(), list, comb, fr, picker.Options{Now: now}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Item.Do != "echo one" {
		t.Fatalf("Calls = %+v, want exactly 1 call to echo one", fr.Calls)
	}
}

type startupTestTerm struct {
	*termfake.Terminal
	drainN  int
	keyN    int
	onDrain func(int)
	onKey   func(int)
}

func (s *startupTestTerm) Drain() error {
	s.drainN++
	if s.onDrain != nil {
		s.onDrain(s.drainN)
	}
	return s.Terminal.Drain()
}

func (s *startupTestTerm) Key() (term.Key, error) {
	k, err := s.Terminal.Key()
	if err == nil {
		s.keyN++
		if s.onKey != nil {
			s.onKey(s.keyN)
		}
	}
	if errors.Is(err, io.EOF) {
		return term.KeyNone, io.EOF
	}
	return k, err
}

type recordingWriteTerm struct {
	*termfake.Terminal
	writes []string
}

func (r *recordingWriteTerm) Write(p []byte) (int, error) {
	r.writes = append(r.writes, string(p))
	return r.Terminal.Write(p)
}

func TestPickerDrawResetsTerminalState(t *testing.T) {
	const wantPrefix = "\x1b[!p\x1b[0m\x1b(B\x0f\x1b[4l\x1b[?6l\x1b[?69l\x1b[r\x1b[?7l\x1b[2J\x1b[H"

	base := termfake.New(24, 80,
		term.KeyDown,  // redraw
		term.KeyUp,    // redraw
		term.KeyEnter, // run echo one
		term.KeyEnter, // continue -> redraw for echo two (1/2 done)
		term.KeyQuit,  // exit
	)
	ft := &recordingWriteTerm{Terminal: base}
	fr := &runfake.Runner{}
	list := core.List{
		Title: "ResetTest",
		Items: []core.Item{
			{Do: "echo one"},
			{Do: "echo two"},
		},
	}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Item.Do != "echo one" {
		t.Fatalf("Calls = %+v, want 1 call to echo one", fr.Calls)
	}

	var drawWrites []string
	var drawIndices []int
	pressEnterIdx := -1
	for i, w := range ft.writes {
		if w == "Press Enter to continue...\n" {
			pressEnterIdx = i
		}
		if strings.Contains(w, "\x1b[2J") || strings.Contains(w, "[here] ResetTest") {
			drawWrites = append(drawWrites, w)
			drawIndices = append(drawIndices, i)
		}
	}

	if len(drawWrites) != 4 {
		t.Fatalf("got %d draw writes, want 4: %q", len(drawWrites), drawWrites)
	}
	for i, w := range drawWrites {
		if !strings.HasPrefix(w, wantPrefix) {
			t.Fatalf("draw write %d does not start with reset sequence:\ngot:  %q\nwant prefix: %q", i, w, wantPrefix)
		}
	}
	if pressEnterIdx < 0 || drawIndices[3] <= pressEnterIdx {
		t.Fatalf("expected 4th draw write (idx %d) after Press Enter prompt (idx %d)", drawIndices[3], pressEnterIdx)
	}
	if !strings.Contains(drawWrites[3], "1/2 done") || !strings.Contains(drawWrites[3], "2. echo two") {
		t.Fatalf("4th draw write missing post-run state: %q", drawWrites[3])
	}
}

type authOrderTerm struct {
	*termfake.Terminal
	writes         []string
	restoredOnLast bool
}

func (a *authOrderTerm) Write(p []byte) (int, error) {
	a.writes = append(a.writes, string(p))
	a.restoredOnLast = a.Restores == a.RawCalls
	return a.Terminal.Write(p)
}

type authHookRunner struct {
	*runfake.Runner
	onAuth func()
}

func (r *authHookRunner) Auth(ctx context.Context) error {
	if r.onAuth != nil {
		r.onAuth()
	}
	return r.Runner.Auth(ctx)
}

func TestPickerWritesNewlineBeforeAuth(t *testing.T) {
	ft := &authOrderTerm{Terminal: termfake.New(24, 80, term.KeyEnter, term.KeyEnter)}
	var (
		called              bool
		outAtAuth           string
		writesAtAuth        []string
		restoredAtAuth      bool
		restoredOnLastWrite bool
	)
	fr := &authHookRunner{
		Runner: &runfake.Runner{},
		onAuth: func() {
			called = true
			outAtAuth = ft.String()
			writesAtAuth = append([]string(nil), ft.writes...)
			restoredAtAuth = ft.Restores == ft.RawCalls
			restoredOnLastWrite = ft.restoredOnLast
		},
	}
	list := core.List{
		Title: "Sudo",
		Items: []core.Item{{Do: "sudo id"}},
	}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if !called || fr.AuthCalls != 1 {
		t.Fatalf("called=%v AuthCalls=%d, want true and 1", called, fr.AuthCalls)
	}
	if !restoredAtAuth {
		t.Fatalf("terminal was not restored before Auth")
	}
	if !restoredOnLastWrite {
		t.Fatalf("last write before Auth happened before restoreTerminal()")
	}
	if len(writesAtAuth) < 2 || writesAtAuth[len(writesAtAuth)-1] != "\n" {
		t.Fatalf("last write before Auth = %q, want %q", writesAtAuth, "\n")
	}
	if !strings.HasSuffix(outAtAuth, "\n") || strings.HasSuffix(outAtAuth, "\n\n") {
		t.Fatalf("output at Auth must end with exactly one newline, got %q", outAtAuth)
	}
}

func TestPickerNoSudoOutputUnchanged(t *testing.T) {
	const drawPrefix = "\x1b[!p\x1b[0m\x1b(B\x0f\x1b[4l\x1b[?6l\x1b[?69l\x1b[r\x1b[?7l\x1b[2J\x1b[H"

	ft := &recordingWriteTerm{Terminal: termfake.New(24, 80, term.KeyEnter, term.KeyEnter)}
	fr := &runfake.Runner{}
	list := core.List{
		Title: "Plain",
		Items: []core.Item{{Do: "echo one"}},
	}

	screen, err := view.Rows(view.State{
		List:     list,
		Statuses: []core.Status{core.Pending},
	}, 24, 80)
	if err != nil {
		t.Fatalf("view.Rows error = %v", err)
	}
	wantDraw := drawPrefix + strings.Join(screen.Lines, "\n")
	wantWrites := []string{
		wantDraw,
		"\n$ echo one\n",
		"✓ ok\n",
		"Press Enter to continue...\n",
		"\n",
		"✓ 1. echo one\n",
		"0 not run.\n",
	}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if fr.AuthCalls != 0 || fr.DeauthCalls != 0 {
		t.Fatalf("AuthCalls=%d DeauthCalls=%d, want 0, 0", fr.AuthCalls, fr.DeauthCalls)
	}
	if !reflect.DeepEqual(ft.writes, wantWrites) {
		t.Fatalf("writes mismatch:\ngot:  %q\nwant: %q", ft.writes, wantWrites)
	}
	if ft.String() != strings.Join(wantWrites, "") {
		t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", ft.String(), strings.Join(wantWrites, ""))
	}
}

func samplePageList() core.List {
	return core.List{
		Title: "Guides: protect main",
		Items: []core.Item{
			{
				Page: "https://example.com/settings",
				Why:  "nobody can delete main or push over it",
				Steps: []string{
					`Click "New ruleset"`,
					`Type a name: main`,
					`Set "Enforcement status" to Active`,
					`Click "Add target"`,
					`Tick "Restrict deletions"`,
					`Click "Create"`,
					`Check: list shows main as Active`,
				},
			},
			{
				Do:  "git push origin main",
				Why: "send commit",
			},
		},
	}
}

func TestPickerPageHappyPathAndKeys(t *testing.T) {
	base := termfake.New(24, 80,
		term.KeyEnter, // open page (Screen 2, dir 0)
		term.KeyUp,    // on dir 1: does nothing (must not change stepIdx or redraw)
		term.KeyDown,  // j/Down: does nothing
		term.KeyEnter, // tick dir 1 -> dir 2
		term.KeyEnter, // tick dir 2 -> dir 3
		term.KeyUp,    // k back -> dir 2
		term.KeyEnter, // tick dir 2 -> dir 3
		term.KeyEnter, // tick dir 3 -> dir 4
		term.KeyEnter, // tick dir 4 -> dir 5
		term.KeyEnter, // tick dir 5 -> dir 6
		term.KeyEnter, // tick dir 6 -> dir 7 (Enter all done)
		term.KeyEnter, // tick dir 7 -> straight to list (Screen 4), step 2 selected
		term.KeyEnter, // run step 2
		term.KeyEnter, // continue -> done
	)
	ft := &recordingWriteTerm{Terminal: base}
	fr := &runfake.Runner{}
	list := samplePageList()

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	// After Screen 1 (write 0) and Screen 2 (write 1), write 2 must be the tick of dir 1.
	if len(ft.writes) < 3 || !strings.Contains(ft.writes[2], `  ✓ 1. Click "New ruleset"`) {
		t.Fatalf("write 2 (right after Up/Down on dir 1 then Enter) must tick dir 1; got:\n%q", ft.writes[2])
	}
	if len(fr.OpenCalls) != 1 || fr.OpenCalls[0] != "https://example.com/settings" {
		t.Fatalf("OpenCalls = %+v, want [https://example.com/settings]", fr.OpenCalls)
	}
	if fr.AuthCalls != 0 || fr.DeauthCalls != 0 {
		t.Fatalf("Auth=%d Deauth=%d, want 0, 0", fr.AuthCalls, fr.DeauthCalls)
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Item.Do != "git push origin main" {
		t.Fatalf("Calls = %+v, want only git push origin main", fr.Calls)
	}

	out := ft.String()
	for _, want := range []string{
		"Sent to your browser. Nothing there? Open the address above yourself.",
		"Enter done, next | k back | r open page again | s skip | q quit",
		"  ✓ 1. Click \"New ruleset\"",
		"  ✓ 2. Type a name: main",
		"Enter all done | k back | r open page again | s skip | q quit",
		"1/2 done",
		"  ✓ 1. web page: https://example.com/settings",
		">   2. git push origin main",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}

	// Verify there was NO "Press Enter to continue..." between the last direction and Screen 4.
	var lastAllDoneIdx, screen4Idx, pressEnterIdx int
	lastAllDoneIdx, screen4Idx, pressEnterIdx = -1, -1, -1
	for i, w := range ft.writes {
		if strings.Contains(w, "Enter all done") {
			lastAllDoneIdx = i
		}
		if strings.Contains(w, "  ✓ 1. web page: https://example.com/settings") {
			if screen4Idx < 0 {
				screen4Idx = i
			}
		}
		if strings.Contains(w, "Press Enter to continue...") {
			pressEnterIdx = i
		}
	}
	if lastAllDoneIdx < 0 || screen4Idx <= lastAllDoneIdx {
		t.Fatalf("expected Screen 4 (%d) after Enter all done (%d)", screen4Idx, lastAllDoneIdx)
	}
	if pressEnterIdx >= 0 && pressEnterIdx < screen4Idx {
		t.Fatalf("unexpected Press Enter prompt (%d) before Screen 4 (%d)", pressEnterIdx, screen4Idx)
	}
}

func TestPickerPageSkipHalfwayAndReopenFromListAndScreen2(t *testing.T) {
	list := samplePageList()
	ft := &recordingWriteTerm{Terminal: termfake.New(24, 80,
		term.KeyRerun, // pending page step: must NOT open
		term.KeyEnter, // open page
		term.KeyRerun, // open page again from Screen 2
		term.KeyEnter, // tick dir 1 -> dir 2
		term.KeyEnter, // tick dir 2 -> dir 3 (2 done)
		term.KeySkip,  // skip halfway -> Screen 4 with note
		term.KeyUp,    // move back to skipped step 1
		term.KeyEnter, // already done: must NOT open
		term.KeyRerun, // open page again from direction 1, nothing ticked
		term.KeyQuit,  // quit
	)}
	fr := &runfake.Runner{}

	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if len(fr.OpenCalls) != 3 {
		t.Fatalf("OpenCalls = %d, want 3: %+v", len(fr.OpenCalls), fr.OpenCalls)
	}
	out := ft.String()
	for _, want := range []string{
		"not opened yet: press Enter to open",
		"Step 1 skipped after 2 of 7 directions.",
		"  – 1. web page: https://example.com/settings",
		"r open page again | s skip | j/k move | q quit",
		"already done: press r to open it again",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	// Last page draw (after KeyRerun from Screen 4) must start at direction 1 with nothing ticked.
	var lastPageDraw string
	for _, w := range ft.writes {
		if strings.Contains(w, "Sent to your browser.") {
			lastPageDraw = w
		}
	}
	if !strings.Contains(lastPageDraw, `>   1. Click "New ruleset"`) || strings.Contains(lastPageDraw, "  ✓ 1.") {
		t.Fatalf("reopened page must start at direction 1 with nothing ticked:\n%s", lastPageDraw)
	}
}

func TestPickerPageQuitAndEditIgnored(t *testing.T) {
	t.Run("quit on screen 2 counts as not done and calls deauth", func(t *testing.T) {
		list := core.List{
			Title: "AuthAndPage",
			Items: []core.Item{
				{Do: "sudo true"},
				{Page: "https://example.com/settings", Steps: []string{"Click", "Check"}},
			},
		}
		ft := termfake.New(24, 80,
			term.KeyEnter, // run sudo true -> auth
			term.KeyEnter, // continue -> page step
			term.KeyEdit,  // ignored on page step
			term.KeyEnter, // open page
			term.KeyQuit,  // quit on Screen 2
		)
		ft.Edits = []string{"should-not-be-used"}
		fr := &runfake.Runner{}

		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if fr.AuthCalls != 1 || fr.DeauthCalls != 1 {
			t.Fatalf("Auth=%d Deauth=%d, want 1, 1", fr.AuthCalls, fr.DeauthCalls)
		}
		out := ft.String()
		for _, want := range []string{
			"web page steps cannot be edited",
			"  2. web page: https://example.com/settings",
			"1 not run.",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}
	})
}

type asyncPageTerm struct {
	*termfake.Terminal
	mu         sync.Mutex
	failedSeen chan struct{}
	once       sync.Once
	onKey      func(term.Key)
}

func (a *asyncPageTerm) Write(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.Contains(string(p), "The browser didn't start. Open the address above yourself.") {
		a.once.Do(func() { close(a.failedSeen) })
	}
	return a.Terminal.Write(p)
}

func (a *asyncPageTerm) Key() (term.Key, error) {
	k, err := a.Terminal.Key()
	if err == nil && a.onKey != nil {
		a.onKey(k)
	}
	return k, err
}

func TestPickerPageOpenFailureImmediateAndAsync(t *testing.T) {
	list := samplePageList()

	t.Run("immediate start error shows screen 5", func(t *testing.T) {
		ft := termfake.New(24, 80, term.KeyEnter, term.KeyQuit)
		fr := &runfake.Runner{OpenErr: errors.New("not found")}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if !strings.Contains(ft.String(), "The browser didn't start. Open the address above yourself.") {
			t.Fatalf("output missing Screen 5 note:\n%s", ft.String())
		}
	})

	t.Run("async error redraws screen 5 without key press", func(t *testing.T) {
		errCh := make(chan error, 1)
		failedSeen := make(chan struct{})
		base := termfake.New(24, 80, term.KeyEnter, term.KeyQuit)
		ft := &asyncPageTerm{
			Terminal:   base,
			failedSeen: failedSeen,
		}
		keyCalls := 0
		ft.onKey = func(k term.Key) {
			keyCalls++
			if keyCalls == 2 {
				// Simulate async error arriving while user is reading Screen 2.
				errCh <- errors.New("exit 1")
				close(errCh)
				select {
				case <-failedSeen:
				case <-time.After(2 * time.Second):
					t.Error("timed out waiting for Screen 5 redraw after async open error")
				}
			}
		}
		fr := &runfake.Runner{OpenCh: errCh}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		ft.mu.Lock()
		out := ft.String()
		ft.mu.Unlock()
		if !strings.Contains(out, "The browser didn't start. Open the address above yourself.") {
			t.Fatalf("output missing async Screen 5 note:\n%s", out)
		}
	})
}

func TestPickerPageDoubleEnterDiscarded(t *testing.T) {
	base := termfake.New(24, 80, term.KeyEnter)
	phase := 0
	ft := &typeAheadTerm{
		Terminal: base,
		drainHook: func() {
			// Drain #1 is startup drain; Drain #2 is right after drawing Screen 2.
			if phase == 1 {
				if len(base.Keys) != 1 || base.Keys[0] != term.KeyEnter {
					t.Fatalf("expected buffered second Enter before Screen 2 drain, got %+v", base.Keys)
				}
				base.Keys = []term.Key{term.KeyQuit}
				phase = 2
			}
		},
		keyHook: func() {
			if phase == 1 {
				t.Fatal("Key called before Screen 2 Drain discarded double Enter")
			}
		},
	}
	fr := &openHookRunner{
		Runner: &runfake.Runner{},
		onOpen: func() {
			base.Keys = append(base.Keys, term.KeyEnter)
			phase = 1
		},
	}
	list := samplePageList()
	if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
		t.Fatalf("picker.Run error = %v", err)
	}
	if phase != 2 {
		t.Fatalf("phase = %d, want 2", phase)
	}
	if strings.Contains(base.String(), "  ✓ 1.") {
		t.Fatalf("double Enter ticked direction 1:\n%s", base.String())
	}
}

type openHookRunner struct {
	*runfake.Runner
	onOpen func()
}

func (r *openHookRunner) Open(rawURL string) (<-chan error, error) {
	if r.onOpen != nil {
		r.onOpen()
	}
	return r.Runner.Open(rawURL)
}

func TestPickerPageTooSmallAndShrink(t *testing.T) {
	list := samplePageList()

	t.Run("too small in list opens nothing", func(t *testing.T) {
		ft := termfake.New(8, 80, term.KeyEnter, term.KeyQuit)
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.OpenCalls) != 0 {
			t.Fatalf("OpenCalls = %+v, want 0", fr.OpenCalls)
		}
		if !strings.Contains(ft.String(), "cannot open: page does not fit whole") {
			t.Fatalf("output missing page fit refusal note:\n%s", ft.String())
		}
	})

	t.Run("shrink while directions are up ticks nothing until enlarged", func(t *testing.T) {
		base := termfake.New(24, 80,
			term.KeyEnter, // open page (Screen 2)
			term.KeyEnter, // shrink happens before handling -> redraws Screen 6, does NOT tick
			term.KeyEnter, // still small -> ticks nothing
			term.KeyEnter, // enlarge happens before handling -> redraws Screen 2, does NOT tick
			term.KeyEnter, // now fits -> ticks dir 1 -> dir 2
			term.KeyQuit,
		)
		keyN := 0
		ft := &resizeOnKeyTerm{
			Terminal: base,
			onKey: func(k term.Key) {
				keyN++
				switch keyN {
				case 2:
					base.Rows = 8
				case 4:
					base.Rows = 24
				}
			},
		}
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		out := base.String()
		if !strings.Contains(out, "Make the window larger to see every direction.") {
			t.Fatalf("output missing resize note:\n%s", out)
		}
		// Only direction 1 should have been ticked (not 2 or 3).
		if !strings.Contains(out, `  ✓ 1. Click "New ruleset"`) {
			t.Fatalf("expected direction 1 to be ticked after enlarging:\n%s", out)
		}
		if strings.Contains(out, "  ✓ 2.") {
			t.Fatalf("direction 2 must not be ticked while small or during resize redraw:\n%s", out)
		}
	})

	t.Run("rerun while directions screen is too small does not reopen", func(t *testing.T) {
		base := termfake.New(24, 80,
			term.KeyEnter, // open page at 24x80 (Open call 1)
			term.KeyRerun, // shrink to 8x80 before handling -> redraws Screen 6, must NOT reopen
			term.KeyRerun, // enlarge to 24x80 before handling -> reopens (Open call 2)
			term.KeyQuit,
		)
		keyN := 0
		ft := &resizeOnKeyTerm{
			Terminal: base,
			onKey: func(k term.Key) {
				keyN++
				switch keyN {
				case 2:
					base.Rows = 8
				case 3:
					base.Rows = 24
				}
			},
		}
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.OpenCalls) != 2 {
			t.Fatalf("OpenCalls = %d, want 2: %+v", len(fr.OpenCalls), fr.OpenCalls)
		}
		if !strings.Contains(base.String(), "Make the window larger to see every direction.") {
			t.Fatalf("output missing resize note:\n%s", base.String())
		}
	})
}

type concurrentOpenErrTerm struct {
	*termfake.Terminal
	mu      sync.Mutex
	keyN    int
	armSize bool
	onKey   func(int, term.Key)
	onSize  func()
}

func (c *concurrentOpenErrTerm) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Terminal.Write(p)
}

func (c *concurrentOpenErrTerm) Key() (term.Key, error) {
	k, err := c.Terminal.Key()
	if err == nil {
		c.keyN++
		if c.onKey != nil {
			c.onKey(c.keyN, k)
		}
	}
	return k, err
}

func (c *concurrentOpenErrTerm) Size() (int, int, error) {
	if c.armSize {
		c.armSize = false
		if c.onSize != nil {
			c.onSize()
		}
	}
	return c.Terminal.Size()
}

func TestPickerPageConcurrentOpenErrorOnCompleteAndSkip(t *testing.T) {
	list := core.List{
		Title: "Race check",
		Items: []core.Item{
			{
				Page:  "https://example.com/settings",
				Steps: []string{"Check"},
			},
			{
				Do: "echo next",
			},
		},
	}

	t.Run("complete while openErrCh fires", func(t *testing.T) {
		for i := 0; i < 50; i++ {
			errCh := make(chan error)
			base := termfake.New(24, 80, term.KeyEnter, term.KeyEnter, term.KeyQuit)
			ft := &concurrentOpenErrTerm{Terminal: base}
			ft.onKey = func(n int, k term.Key) {
				if n == 2 && k == term.KeyEnter {
					ft.armSize = true
				}
			}
			ft.onSize = func() {
				errCh <- errors.New("exit 1")
				close(errCh)
			}
			fr := &runfake.Runner{OpenCh: errCh}
			if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
				t.Fatalf("iteration %d: picker.Run error = %v", i, err)
			}
			out := ft.String()
			want := "✓ 1. web page: https://example.com/settings"
			if !strings.Contains(out, want) {
				t.Fatalf("iteration %d: output missing %q:\n%s", i, want, out)
			}
		}
	})

	t.Run("skip while openErrCh fires", func(t *testing.T) {
		for i := 0; i < 10; i++ {
			errCh := make(chan error)
			base := termfake.New(24, 80, term.KeyEnter, term.KeySkip, term.KeyQuit)
			ft := &concurrentOpenErrTerm{Terminal: base}
			ft.onKey = func(n int, k term.Key) {
				if n == 2 && k == term.KeySkip {
					errCh <- errors.New("exit 1")
					close(errCh)
					time.Sleep(time.Millisecond)
				}
			}
			fr := &runfake.Runner{OpenCh: errCh}
			if err := picker.Run(context.Background(), list, ft, fr, picker.Options{Now: pastStartupClock()}); err != nil {
				t.Fatalf("iteration %d: picker.Run error = %v", i, err)
			}
			out := ft.String()
			want := "Step 1 skipped after 0 of 1 directions."
			if !strings.Contains(out, want) {
				t.Fatalf("iteration %d: output missing %q:\n%s", i, want, out)
			}
		}
	})
}

func TestPickerPageEnterGuard(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	pageList := core.List{
		Title: "Guard",
		Items: []core.Item{
			{
				Page:  "https://example.com/settings",
				Steps: []string{"First dir", "Second dir"},
			},
			{
				Do: "echo next",
			},
		},
	}
	oneStepPageList := core.List{
		Title: "Guard",
		Items: []core.Item{
			{
				Page:  "https://example.com/settings",
				Steps: []string{"Only dir"},
			},
			{
				Do: "echo next",
			},
		},
	}

	t.Run("directions screen ignores Enter at 0.9s after open and r, works at 1.1s, no wait between directions", func(t *testing.T) {
		current := base
		now := func() time.Time { return current }
		inner := termfake.New(24, 80,
			term.KeyEnter, // 1: open page at +2s
			term.KeyEnter, // 2: +0.9s after open -> ignored
			term.KeyRerun, // 3: +0.95s after open -> works immediately, resets guard to +0.95s
			term.KeyEnter, // 4: +0.9s after rerun -> ignored
			term.KeyEnter, // 5: +1.1s after rerun -> ticks dir 1
			term.KeyEnter, // 6: +0s after dir 1 -> ticks dir 2 with no wait
			term.KeyQuit,  // 7: quit from list
		)
		ft := &startupTestTerm{
			Terminal: inner,
			onKey: func(n int) {
				switch n {
				case 1:
					current = base.Add(2 * time.Second)
				case 2:
					current = base.Add(2900 * time.Millisecond)
				case 3:
					if strings.Contains(inner.String(), "  ✓ 1. First dir") {
						t.Error("key 2 (+0.9s after open) ticked dir 1")
					}
					current = base.Add(2950 * time.Millisecond)
				case 4:
					current = base.Add(3850 * time.Millisecond)
				case 5:
					if strings.Contains(inner.String(), "  ✓ 1. First dir") {
						t.Error("key 4 (+0.9s after r) ticked dir 1")
					}
					current = base.Add(4050 * time.Millisecond)
				case 6:
					if !strings.Contains(inner.String(), "  ✓ 1. First dir") {
						t.Error("key 5 (+1.1s after r) did not tick dir 1")
					}
					current = base.Add(4050 * time.Millisecond)
				case 7:
					if !strings.Contains(inner.String(), "  ✓ 1. web page:") {
						t.Error("key 6 (+0s after dir 1) did not tick dir 2")
					}
				}
			},
		}
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), pageList, ft, fr, picker.Options{Now: now}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.OpenCalls) != 2 {
			t.Fatalf("OpenCalls = %d, want 2 (initial open + immediate r)", len(fr.OpenCalls))
		}
		out := inner.String()
		for _, want := range []string{
			"  ✓ 1. First dir",
			"  ✓ 1. web page: https://example.com/settings",
			">   2. echo next",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}
		// Verify key 2 (+0.9s after open) and key 4 (+0.9s after rerun) did not tick dir 1.
		// Check count of "  ✓ 1. First dir" draws: only draw after key 5 should contain it.
		if got := strings.Count(out, "  ✓ 1. First dir"); got != 1 {
			t.Fatalf("expected dir 1 ticked exactly once, got %d draws:\n%s", got, out)
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("unexpected command runs: %+v", fr.Calls)
		}
	})

	t.Run("directions screen s and q work at once", func(t *testing.T) {
		t.Run("s skips at 0s", func(t *testing.T) {
			current := base
			now := func() time.Time { return current }
			inner := termfake.New(24, 80, term.KeyEnter, term.KeySkip, term.KeyQuit)
			ft := &startupTestTerm{
				Terminal: inner,
				onKey: func(n int) {
					if n == 1 {
						current = base.Add(2 * time.Second)
					}
					// Key 2 (s) stays at exact same timestamp (+0s).
				},
			}
			fr := &runfake.Runner{}
			if err := picker.Run(context.Background(), pageList, ft, fr, picker.Options{Now: now}); err != nil {
				t.Fatalf("picker.Run error = %v", err)
			}
			if !strings.Contains(inner.String(), "Step 1 skipped after 0 of 2 directions.") {
				t.Fatalf("s did not skip at 0s:\n%s", inner.String())
			}
		})

		t.Run("q quits at 0s", func(t *testing.T) {
			current := base
			now := func() time.Time { return current }
			inner := termfake.New(24, 80, term.KeyEnter, term.KeyQuit)
			ft := &startupTestTerm{
				Terminal: inner,
				onKey: func(n int) {
					if n == 1 {
						current = base.Add(2 * time.Second)
					}
					// Key 2 (q) stays at exact same timestamp (+0s).
				},
			}
			fr := &runfake.Runner{}
			if err := picker.Run(context.Background(), pageList, ft, fr, picker.Options{Now: now}); err != nil {
				t.Fatalf("picker.Run error = %v", err)
			}
			if len(fr.Calls) != 0 || strings.Contains(inner.String(), "  ✓ 1. First dir") {
				t.Fatalf("q did not quit cleanly at 0s:\n%s", inner.String())
			}
		})
	})

	t.Run("back in list after page done drains and ignores Enter at 0.9s, works at 1.1s", func(t *testing.T) {
		current := base
		now := func() time.Time { return current }
		inner := termfake.New(24, 80,
			term.KeyEnter, // 1: open page at +2s
			term.KeyEnter, // 2: tick only dir at +4s -> returns to list (+ Drain #3)
			term.KeyEnter, // 3: +0.9s after list draw -> ignored
			term.KeyEnter, // 4: +1.1s after list draw -> runs step 2
			term.KeyEnter, // 5: continue after step 2 -> done
		)
		ft := &startupTestTerm{
			Terminal: inner,
			onKey: func(n int) {
				switch n {
				case 1:
					current = base.Add(2 * time.Second)
				case 2:
					current = base.Add(4 * time.Second)
				case 3:
					current = base.Add(4900 * time.Millisecond)
				case 4:
					current = base.Add(5100 * time.Millisecond)
				}
			},
		}
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), oneStepPageList, ft, fr, picker.Options{Now: now}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if ft.drainN < 3 {
			t.Fatalf("drainN = %d, want >= 3 (startup, page open, list return)", ft.drainN)
		}
		if len(fr.Calls) != 1 || fr.Calls[0].Item.Do != "echo next" {
			t.Fatalf("Calls = %+v, want single echo next run", fr.Calls)
		}
		// Check that after key 3 (+0.9s) and before key 4 (+1.1s), the command wasn't triggered.
		// Verify Drain #3 happened before key 3.
		if got := strings.Count(inner.String(), "$ echo next"); got != 1 {
			t.Fatalf("expected echo next once, got %d:\n%s", got, inner.String())
		}
	})

	t.Run("back in list after page done with premature Enter only", func(t *testing.T) {
		current := base
		now := func() time.Time { return current }
		inner := termfake.New(24, 80,
			term.KeyEnter, // 1: open page at +2s
			term.KeyEnter, // 2: tick only dir at +4s -> returns to list (+ Drain #3)
			term.KeyEnter, // 3: +0.9s after list draw -> ignored
			term.KeyQuit,  // 4: quit at +0.9s
		)
		ft := &startupTestTerm{
			Terminal: inner,
			onKey: func(n int) {
				switch n {
				case 1:
					current = base.Add(2 * time.Second)
				case 2:
					current = base.Add(4 * time.Second)
				case 3:
					current = base.Add(4900 * time.Millisecond)
				}
			},
		}
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), oneStepPageList, ft, fr, picker.Options{Now: now}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("Enter at 0.9s after page done ran command: %+v", fr.Calls)
		}
		if ft.drainN != 3 {
			t.Fatalf("drainN = %d, want 3 (startup, page open, list return)", ft.drainN)
		}
	})

	t.Run("back in list after page skipped drains and ignores Enter at 0.9s, works at 1.1s", func(t *testing.T) {
		current := base
		now := func() time.Time { return current }
		inner := termfake.New(24, 80,
			term.KeyEnter, // 1: open page at +2s
			term.KeySkip,  // 2: skip at +2s -> returns to list (+ Drain #3)
			term.KeyEnter, // 3: +0.9s after list draw -> ignored
			term.KeyQuit,  // 4: quit at +0.9s
		)
		ft := &startupTestTerm{
			Terminal: inner,
			onKey: func(n int) {
				switch n {
				case 1:
					current = base.Add(2 * time.Second)
				case 3:
					current = base.Add(2900 * time.Millisecond)
				}
			},
		}
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), oneStepPageList, ft, fr, picker.Options{Now: now}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("Enter at 0.9s after page skip ran command: %+v", fr.Calls)
		}
		if ft.drainN != 3 {
			t.Fatalf("drainN = %d, want 3 (startup, page open, list return)", ft.drainN)
		}

		// Now verify Enter at 1.1s after page skip runs step 2.
		current = base
		inner2 := termfake.New(24, 80,
			term.KeyEnter, // 1: open page at +2s
			term.KeySkip,  // 2: skip at +2s -> returns to list
			term.KeyEnter, // 3: +1.1s after list draw -> runs step 2
			term.KeyEnter, // 4: continue
		)
		ft2 := &startupTestTerm{
			Terminal: inner2,
			onKey: func(n int) {
				switch n {
				case 1:
					current = base.Add(2 * time.Second)
				case 3:
					current = base.Add(3100 * time.Millisecond)
				}
			},
		}
		fr2 := &runfake.Runner{}
		if err := picker.Run(context.Background(), oneStepPageList, ft2, fr2, picker.Options{Now: now}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr2.Calls) != 1 || fr2.Calls[0].Item.Do != "echo next" {
			t.Fatalf("Enter at 1.1s after page skip: Calls = %+v, want echo next", fr2.Calls)
		}
	})

	t.Run("back in list after page step s and q work at once", func(t *testing.T) {
		t.Run("s skips step 2 at 0s", func(t *testing.T) {
			current := base
			now := func() time.Time { return current }
			inner := termfake.New(24, 80,
				term.KeyEnter, // 1: open page at +2s
				term.KeyEnter, // 2: complete page at +4s
				term.KeySkip,  // 3: skip step 2 at +4s (0s after list draw)
			)
			ft := &startupTestTerm{
				Terminal: inner,
				onKey: func(n int) {
					switch n {
					case 1:
						current = base.Add(2 * time.Second)
					case 2:
						current = base.Add(4 * time.Second)
					}
				},
			}
			fr := &runfake.Runner{}
			if err := picker.Run(context.Background(), oneStepPageList, ft, fr, picker.Options{Now: now}); err != nil {
				t.Fatalf("picker.Run error = %v", err)
			}
			if len(fr.Calls) != 0 || !strings.Contains(inner.String(), "1 not run.") {
				t.Fatalf("s did not work at 0s after page return:\n%s", inner.String())
			}
		})

		t.Run("q quits at 0s", func(t *testing.T) {
			current := base
			now := func() time.Time { return current }
			inner := termfake.New(24, 80,
				term.KeyEnter, // 1: open page at +2s
				term.KeyEnter, // 2: complete page at +4s
				term.KeyQuit,  // 3: quit at +4s (0s after list draw)
			)
			ft := &startupTestTerm{
				Terminal: inner,
				onKey: func(n int) {
					switch n {
					case 1:
						current = base.Add(2 * time.Second)
					case 2:
						current = base.Add(4 * time.Second)
					}
				},
			}
			fr := &runfake.Runner{}
			if err := picker.Run(context.Background(), oneStepPageList, ft, fr, picker.Options{Now: now}); err != nil {
				t.Fatalf("picker.Run error = %v", err)
			}
			if len(fr.Calls) != 0 || !strings.Contains(inner.String(), "1 not run.") {
				t.Fatalf("q did not work at 0s after page return:\n%s", inner.String())
			}
		})
	})

	t.Run("do steps unchanged with no 1s wait between them", func(t *testing.T) {
		current := base
		now := func() time.Time { return current }
		doList := core.List{
			Title: "Do only",
			Items: []core.Item{{Do: "echo one"}, {Do: "echo two"}},
		}
		inner := termfake.New(24, 80, term.KeyEnter, term.KeyEnter, term.KeyEnter, term.KeyEnter)
		ft := &startupTestTerm{
			Terminal: inner,
			onKey: func(n int) {
				if n == 1 {
					current = base.Add(2 * time.Second)
				}
				// Keys 2, 3, 4 all happen at exact same timestamp (+0s).
			},
		}
		fr := &runfake.Runner{}
		if err := picker.Run(context.Background(), doList, ft, fr, picker.Options{Now: now}); err != nil {
			t.Fatalf("picker.Run error = %v", err)
		}
		if len(fr.Calls) != 2 {
			t.Fatalf("Calls = %d, want 2 with no 1s wait between --do steps", len(fr.Calls))
		}
	})
}
