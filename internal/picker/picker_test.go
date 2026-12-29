package picker_test

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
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
		if calls == 1 {
			return base
		}
		return base.Add(2 * time.Second)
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
