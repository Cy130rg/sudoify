package view_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sudoify/internal/core"
	"sudoify/internal/view"
)

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if r >= 0x20 && r <= 0x7e {
			w++
		} else {
			w += 2
		}
	}
	return w
}

func joinedSelected(t *testing.T, lines []string) string {
	t.Helper()
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "> ") {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("no selected line found in %q", lines)
	}
	var b strings.Builder
	// Strip the 4-character pending prefix ">   ".
	first := lines[start]
	if !strings.HasPrefix(first, ">   ") {
		t.Fatalf("unexpected selected prefix in %q", first)
	}
	b.WriteString(strings.TrimPrefix(first, ">   "))
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		if line == "" || strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "Why:") || strings.HasPrefix(line, "Enter run") {
			break
		}
		b.WriteString(line)
	}
	return b.String()
}

func makeCommand300(token string) string {
	return strings.Repeat(token, 300/len(token)+1)[:300]
}

func TestRowsLongCommandWholeSecondOfThree(t *testing.T) {
	cmd := makeCommand300("abc1234567")
	state := view.State{
		List: core.List{
			Title: "Deploy",
			Host:  "alice@box.example",
			Items: []core.Item{
				{Do: "echo first", Why: "one"},
				{Do: cmd, Why: "second"},
				{Do: "echo third", Why: "three"},
			},
		},
		Statuses: []core.Status{core.Pending, core.Pending, core.Pending},
		Selected: 1,
	}

	screen, err := view.Rows(state, 15, 40)
	if err != nil {
		t.Fatalf("Rows error = %v", err)
	}
	if !screen.Fits {
		t.Fatalf("Fits = false, want true; lines=%q", screen.Lines)
	}
	for i, line := range screen.Lines {
		if w := displayWidth(line); w > 40 {
			t.Fatalf("line %d width %d > 40: %q", i, w, line)
		}
	}
	want := "2. " + cmd
	if got := joinedSelected(t, screen.Lines); got != want {
		t.Fatalf("joined selected = %q (len %d), want %q (len %d)", got, len(got), want, len(want))
	}
	if !strings.HasPrefix(screen.Lines[0], "[on alice@box.example] ") {
		t.Fatalf("header = %q, want [on alice@box.example] prefix", screen.Lines[0])
	}
	if !strings.Contains(screen.Lines[0], "0/3 done") {
		t.Fatalf("header = %q, want progress", screen.Lines[0])
	}
}

func TestRowsLongCommandNumber31Of31In12Rows(t *testing.T) {
	cmd := makeCommand300("0123456789")
	items := make([]core.Item, 31)
	statuses := make([]core.Status, 31)
	for i := range items {
		items[i] = core.Item{Do: fmt.Sprintf("echo item %d", i+1)}
		statuses[i] = core.Pending
	}
	items[30] = core.Item{Do: cmd, Why: "last"}

	for _, cols := range []int{40, 80} {
		t.Run(fmt.Sprintf("cols_%d", cols), func(t *testing.T) {
			state := view.State{
				List:     core.List{Title: "Many", Items: items},
				Statuses: statuses,
				Selected: 30,
			}
			screen, err := view.Rows(state, 12, cols)
			if err != nil {
				t.Fatalf("Rows error = %v", err)
			}
			if !screen.Fits {
				t.Fatalf("Fits = false, want true; lines=%q", screen.Lines)
			}
			for i, line := range screen.Lines {
				if w := displayWidth(line); w > cols {
					t.Fatalf("line %d width %d > %d: %q", i, w, cols, line)
				}
			}
			want := "31. " + cmd
			if got := joinedSelected(t, screen.Lines); got != want {
				t.Fatalf("joined selected = %q, want %q", got, want)
			}
		})
	}
}

func TestRowsTooLongDoesNotShowCommandText(t *testing.T) {
	token := "UNIQUE_PAYLOAD_XYZ"
	cmd := makeCommand300(token)
	state := view.State{
		List: core.List{
			Title: "Tight",
			Items: []core.Item{{Do: cmd, Why: "won't fit"}},
		},
		Statuses: []core.Status{core.Pending},
		Selected: 0,
	}

	screen, err := view.Rows(state, 5, 40)
	if err != nil {
		t.Fatalf("Rows error = %v", err)
	}
	if screen.Fits {
		t.Fatalf("Fits = true, want false")
	}
	all := strings.Join(screen.Lines, "\n")
	if strings.Contains(all, token) {
		t.Fatalf("screen leaked command text %q:\n%s", token, all)
	}
	if !strings.Contains(all, "too long") {
		t.Fatalf("screen missing too-long message:\n%s", all)
	}
	for i, line := range screen.Lines {
		if w := displayWidth(line); w > 40 {
			t.Fatalf("line %d width %d > 40: %q", i, w, line)
		}
	}
}

func TestRowsNoRoom(t *testing.T) {
	state := view.State{
		List: core.List{
			Title: "Example",
			Items: []core.Item{{Do: "echo hi", Why: "say hello"}},
		},
		Statuses: []core.Status{core.Pending},
		Selected: 0,
	}

	cases := []struct {
		name string
		rows int
		cols int
	}{
		{name: "zero rows", rows: 0, cols: 80},
		{name: "negative rows", rows: -3, cols: 80},
		{name: "zero cols", rows: 24, cols: 0},
		{name: "negative cols", rows: 24, cols: -10},
		{name: "both zero", rows: 0, cols: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			screen, err := view.Rows(state, tc.rows, tc.cols)
			if err != nil {
				t.Fatalf("Rows(%d, %d) error = %v", tc.rows, tc.cols, err)
			}
			if screen.Fits || len(screen.Lines) != 0 {
				t.Fatalf("Rows(%d, %d) = %+v, want empty lines and Fits=false", tc.rows, tc.cols, screen)
			}
		})
	}
}

func TestRowsWideRunesMarksAndKeptFolderEscaping(t *testing.T) {
	made := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)
	state := view.State{
		List: core.List{
			Title: "日本語タイトル長い長い長い",
			From:  "/srv/app\n\x1b[31mred",
			Made:  made,
			Items: []core.Item{
				{Do: "echo one", Why: "理由とても長いテキストとても長いテキスト"},
				{Do: "echo two", Why: "two"},
				{Do: "echo three", Why: "three"},
				{Do: "echo four with a very long command line to force ellipsis truncation", Why: "four"},
				{Do: "echo five", Why: "five"},
			},
		},
		Statuses: []core.Status{core.OK, core.Failed, core.Skipped, core.Pending, core.Pending},
		Selected: 0,
		Waiting:  2,
		Note:     "注意メモ\x1b[2J長いテキスト長いテキスト",
	}

	screen, err := view.Rows(state, 12, 36)
	if err != nil {
		t.Fatalf("Rows error = %v", err)
	}
	for i, line := range screen.Lines {
		if w := displayWidth(line); w > 36 {
			t.Fatalf("line %d width %d > 36: %q", i, w, line)
		}
		if strings.Contains(line, "\x1b") {
			t.Fatalf("line %d contains raw ESC: %q", i, line)
		}
	}

	joined := strings.Join(screen.Lines, "\n")
	for _, want := range []string{"1/5 done", "✓", "✗", "–", "…", "2026-05-01 12:30 UTC"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("screen missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(screen.Lines[1], "\n") {
		t.Fatalf("kept header must be one line, got %q", screen.Lines[1])
	}

	wide, err := view.Rows(state, 12, 120)
	if err != nil {
		t.Fatalf("wide Rows error = %v", err)
	}
	if strings.Contains(wide.Lines[1], "\x1b") || strings.Contains(wide.Lines[1], "\n") {
		t.Fatalf("wide kept header has raw control chars: %q", wide.Lines[1])
	}
	if !strings.Contains(wide.Lines[1], "2 more waiting") {
		t.Fatalf("wide kept header = %q, want waiting count", wide.Lines[1])
	}
	if !strings.Contains(wide.Lines[1], `/srv/app\n\x1b[31mred`) {
		t.Fatalf("wide kept header = %q, want escaped folder path", wide.Lines[1])
	}
}

func TestRowsPlacePrefixAlwaysFirstAndNeverCut(t *testing.T) {
	t.Run("long title keeps host whole at 50 cols", func(t *testing.T) {
		state := view.State{
			List: core.List{
				Title: "Tidy up the temporary folder on this laptop, nothing else is touched",
				Host:  "prod.example",
				Items: []core.Item{
					{Do: "echo one"},
					{Do: "echo two"},
				},
			},
			Statuses: []core.Status{core.Pending, core.Pending},
			Selected: 0,
		}
		screen, err := view.Rows(state, 12, 50)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if !screen.Fits {
			t.Fatalf("Fits = false, want true; lines=%q", screen.Lines)
		}
		if !strings.HasPrefix(screen.Lines[0], "[on prod.example] ") {
			t.Fatalf("header = %q, want [on prod.example] prefix", screen.Lines[0])
		}
		if !strings.Contains(screen.Lines[0], "0/2 done") {
			t.Fatalf("header = %q, want progress", screen.Lines[0])
		}
		for i, line := range screen.Lines {
			if w := displayWidth(line); w > 50 {
				t.Fatalf("line %d width %d > 50: %q", i, w, line)
			}
		}
	})

	t.Run("local list with fake host in title starts with here", func(t *testing.T) {
		state := view.State{
			List: core.List{
				Title: "Tidy up (on test.example)",
				Items: []core.Item{{Do: "echo one"}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		screen, err := view.Rows(state, 12, 60)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if !screen.Fits {
			t.Fatalf("Fits = false, want true; lines=%q", screen.Lines)
		}
		if !strings.HasPrefix(screen.Lines[0], "[here] ") {
			t.Fatalf("header = %q, want [here] prefix", screen.Lines[0])
		}
	})

	t.Run("narrow width drops progress before cutting place", func(t *testing.T) {
		state := view.State{
			List: core.List{
				Title: "Deploy",
				Host:  "prod.example",
				Items: []core.Item{
					{Do: "echo one"},
					{Do: "echo two"},
				},
			},
			Statuses: []core.Status{core.Pending, core.Pending},
			Selected: 0,
		}
		screen, err := view.Rows(state, 12, 20)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if screen.Lines[0] != "[on prod.example]" {
			t.Fatalf("header = %q, want %q", screen.Lines[0], "[on prod.example]")
		}
		for i, line := range screen.Lines {
			if w := displayWidth(line); w > 20 {
				t.Fatalf("line %d width %d > 20: %q", i, w, line)
			}
		}
	})

	t.Run("host longer than line gives Fits false and never cuts place", func(t *testing.T) {
		state := view.State{
			List: core.List{
				Title: "Deploy",
				Host:  "very-long-host.prod.example.internal",
				Items: []core.Item{{Do: "echo hi"}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		screen, err := view.Rows(state, 12, 24)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if screen.Fits {
			t.Fatalf("Fits = true, want false; lines=%q", screen.Lines)
		}
		for i, line := range screen.Lines {
			if w := displayWidth(line); w > 24 {
				t.Fatalf("line %d width %d > 24: %q", i, w, line)
			}
		}
		if strings.Contains(screen.Lines[0], "very-long-host") {
			t.Fatalf("header = %q, must not show cut host", screen.Lines[0])
		}
	})
}

func joinedReason(t *testing.T, lines []string) (string, int) {
	t.Helper()
	if len(lines) < 3 {
		t.Fatalf("screen has %d lines, want at least 3 for footer: %q", len(lines), lines)
	}
	end := len(lines) - 2
	start := -1
	for i := 0; i < end; i++ {
		if strings.HasPrefix(lines[i], "Why: ") {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("no reason line starting with %q before footer tail in %q", "Why: ", lines)
	}
	var b strings.Builder
	b.WriteString(strings.TrimPrefix(lines[start], "Why: "))
	for i := start + 1; i < end; i++ {
		b.WriteString(lines[i])
	}
	return b.String(), end - start
}

func TestRowsLongReasonWrapsWholeIn24x60(t *testing.T) {
	reason := "removes the old report folders that the timer no longer writes to; careful: this can't be undone, look into them first"
	state := view.State{
		List: core.List{
			Title: "Clean up old report folders and keep the rest of the system untouched",
			Items: []core.Item{
				{Do: "rm -rf /var/reports/old", Why: reason},
				{Do: "echo second item with a very long command line to ensure it stays on one line", Why: "other"},
			},
		},
		Statuses: []core.Status{core.Pending, core.Pending},
		Selected: 0,
		Note:     "status note that is deliberately longer than sixty columns to confirm it stays cut to one line",
	}

	screen, err := view.Rows(state, 24, 60)
	if err != nil {
		t.Fatalf("Rows error = %v", err)
	}
	if !screen.Fits {
		t.Fatalf("Fits = false, want true; lines=%q", screen.Lines)
	}
	if len(screen.Lines) != 24 {
		t.Fatalf("len(Lines) = %d, want 24", len(screen.Lines))
	}
	for i, line := range screen.Lines {
		if w := displayWidth(line); w > 60 {
			t.Fatalf("line %d width %d > 60: %q", i, w, line)
		}
	}

	got, lineCount := joinedReason(t, screen.Lines)
	if got != reason {
		t.Fatalf("joined reason = %q, want %q", got, reason)
	}
	if lineCount <= 1 {
		t.Fatalf("reason used %d line(s), want wrapped over multiple lines", lineCount)
	}
	if !strings.HasSuffix(screen.Lines[len(screen.Lines)-2], "…") {
		t.Fatalf("note = %q, want truncated to one line with ellipsis", screen.Lines[len(screen.Lines)-2])
	}
	if !strings.Contains(screen.Lines[0], "…") {
		t.Fatalf("title = %q, want truncated to one line with ellipsis", screen.Lines[0])
	}
}

func TestRowsCommandAndReasonDoNotFitTogether(t *testing.T) {
	t.Run("each fits alone but not together", func(t *testing.T) {
		token := "CMD_SECRET_TOKEN_"
		cmd := strings.Repeat(token, 11)[:173]           // 3 lines at 80 cols (prefix ">   1. " = 7)
		reason := strings.Repeat("why1234567", 18)[:175] // 3 lines at 80 cols (prefix "Why: " = 5)
		tooLongMsg := "(too long to show whole here: make the window larger, or skip it)"

		// With an empty reason at 8x80, avail is 5 and the 3-line command fits with 1 reason line.
		aloneState := view.State{
			List: core.List{
				Title: "Tight",
				Items: []core.Item{{Do: cmd, Why: ""}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		aloneScreen, err := view.Rows(aloneState, 8, 80)
		if err != nil {
			t.Fatalf("alone Rows error = %v", err)
		}
		if !aloneScreen.Fits {
			t.Fatalf("command alone Fits = false at 8x80, want true; lines=%q", aloneScreen.Lines)
		}

		// With a 3-line reason at 8x80, 3 + 3 = 6 > avail(5), so they do not fit together.
		state := view.State{
			List: core.List{
				Title: "Tight",
				Items: []core.Item{{Do: cmd, Why: reason}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		screen, err := view.Rows(state, 8, 80)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if screen.Fits {
			t.Fatalf("Fits = true, want false; lines=%q", screen.Lines)
		}
		if len(screen.Lines) > 8 {
			t.Fatalf("len(Lines) = %d, want <= 8; lines=%q", len(screen.Lines), screen.Lines)
		}
		for i, line := range screen.Lines {
			if w := displayWidth(line); w > 80 {
				t.Fatalf("line %d width %d > 80: %q", i, w, line)
			}
		}
		all := strings.Join(screen.Lines, "\n")
		if strings.Contains(all, token) {
			t.Fatalf("screen leaked command text %q:\n%s", token, all)
		}
		if !strings.Contains(all, tooLongMsg) {
			t.Fatalf("screen missing too-long message %q:\n%s", tooLongMsg, all)
		}
		whyLine := screen.Lines[len(screen.Lines)-3]
		if !strings.HasPrefix(whyLine, "Why: ") || !strings.HasSuffix(whyLine, "…") {
			t.Fatalf("fallback reason line = %q, want single truncated line starting with %q and ending with ellipsis", whyLine, "Why: ")
		}
		if prev := screen.Lines[len(screen.Lines)-4]; strings.Contains(prev, "why1234567") {
			t.Fatalf("reason leaked onto line above footer: %q", prev)
		}

		// With 1 more row (9x80), avail is 6 == 3 + 3, so both command and reason fit whole.
		fitScreen, err := view.Rows(state, 9, 80)
		if err != nil {
			t.Fatalf("fit Rows error = %v", err)
		}
		if !fitScreen.Fits {
			t.Fatalf("Fits = false at 9x80, want true; lines=%q", fitScreen.Lines)
		}
		if len(fitScreen.Lines) != 9 {
			t.Fatalf("len(Lines) = %d, want 9", len(fitScreen.Lines))
		}
		if got := joinedSelected(t, fitScreen.Lines); got != "1. "+cmd {
			t.Fatalf("joined selected = %q, want %q", got, "1. "+cmd)
		}
		if got, _ := joinedReason(t, fitScreen.Lines); got != reason {
			t.Fatalf("joined reason = %q, want %q", got, reason)
		}
	})

	t.Run("narrow width where reason prefix cannot wrap", func(t *testing.T) {
		token := "SHORT_CMD"
		state := view.State{
			List: core.List{
				Title: "T",
				Items: []core.Item{{Do: token, Why: "explain"}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		screen, err := view.Rows(state, 10, 5)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if screen.Fits {
			t.Fatalf("Fits = true at cols=5, want false; lines=%q", screen.Lines)
		}
		if len(screen.Lines) > 10 {
			t.Fatalf("len(Lines) = %d, want <= 10", len(screen.Lines))
		}
		for i, line := range screen.Lines {
			if w := displayWidth(line); w > 5 {
				t.Fatalf("line %d width %d > 5: %q", i, w, line)
			}
		}
		if joined := strings.Join(screen.Lines, ""); strings.Contains(joined, token) {
			t.Fatalf("screen leaked command text %q in %q", token, screen.Lines)
		}
		if got, want := screen.Lines[len(screen.Lines)-3], "Why…"; got != want {
			t.Fatalf("fallback reason line = %q, want %q", got, want)
		}
	})

	t.Run("tiny row counts never overflow", func(t *testing.T) {
		state := view.State{
			List: core.List{
				Title: "T",
				Items: []core.Item{{Do: "echo hi", Why: strings.Repeat("reason ", 20)}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		for rows := 1; rows <= 4; rows++ {
			screen, err := view.Rows(state, rows, 40)
			if err != nil {
				t.Fatalf("Rows(%d, 40) error = %v", rows, err)
			}
			if screen.Fits {
				t.Fatalf("Rows(%d, 40) Fits = true, want false", rows)
			}
			if len(screen.Lines) > rows {
				t.Fatalf("Rows(%d, 40) returned %d lines, want <= %d", rows, len(screen.Lines), rows)
			}
		}
	})
}

func TestRowsWideReasonWrapsWithinWindow(t *testing.T) {
	reason := "古いレポートのフォルダを削除します。この操作は元に戻せません。先に中身を確認してください。"
	for _, cols := range []int{30, 21, 6} {
		t.Run(fmt.Sprintf("cols_%d", cols), func(t *testing.T) {
			rows := 24
			state := view.State{
				List: core.List{
					Title: "Wide",
					Items: []core.Item{{Do: "ls", Why: reason}},
				},
				Statuses: []core.Status{core.Pending},
				Selected: 0,
			}
			screen, err := view.Rows(state, rows, cols)
			if err != nil {
				t.Fatalf("Rows error = %v", err)
			}
			if !screen.Fits {
				t.Fatalf("Fits = false at cols=%d, want true; lines=%q", cols, screen.Lines)
			}
			if len(screen.Lines) != rows {
				t.Fatalf("len(Lines) = %d, want %d", len(screen.Lines), rows)
			}
			for i, line := range screen.Lines {
				if w := displayWidth(line); w > cols {
					t.Fatalf("line %d width %d > %d: %q", i, w, cols, line)
				}
			}
			got, lineCount := joinedReason(t, screen.Lines)
			if got != reason {
				t.Fatalf("joined reason = %q, want %q", got, reason)
			}
			if lineCount <= 1 {
				t.Fatalf("reason used %d line(s), want multiple lines", lineCount)
			}
		})
	}
}

func TestRowsEmptyReasonShowsPlaceholder(t *testing.T) {
	t.Run("when command fits", func(t *testing.T) {
		items := make([]core.Item, 7)
		statuses := make([]core.Status, 7)
		for i := range items {
			items[i] = core.Item{Do: fmt.Sprintf("echo item %d", i+1), Why: ""}
			statuses[i] = core.Pending
		}
		state := view.State{
			List: core.List{
				Title: "Empty",
				Items: items,
			},
			Statuses: statuses,
			Selected: 0,
			Note:     "ready",
		}
		screen, err := view.Rows(state, 10, 40)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if !screen.Fits {
			t.Fatalf("Fits = false, want true")
		}
		if len(screen.Lines) != 10 {
			t.Fatalf("len(Lines) = %d, want 10", len(screen.Lines))
		}
		if got, want := screen.Lines[len(screen.Lines)-3], "Why: (no reason given)"; got != want {
			t.Fatalf("empty reason line = %q, want %q", got, want)
		}
		if prev := screen.Lines[len(screen.Lines)-4]; !strings.Contains(prev, "6. echo item 6") {
			t.Fatalf("line above empty reason = %q, want item 6 (no blank list padding)", prev)
		}
		if note := screen.Lines[len(screen.Lines)-2]; note != "ready" {
			t.Fatalf("note line = %q, want %q", note, "ready")
		}
	})

	t.Run("when command has a reason", func(t *testing.T) {
		state := view.State{
			List: core.List{
				Title: "With reason",
				Items: []core.Item{{Do: "sudo systemctl daemon-reload", Why: "reload unit files"}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		screen, err := view.Rows(state, 8, 60)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if !screen.Fits {
			t.Fatalf("Fits = false, want true; lines=%q", screen.Lines)
		}
		if got, want := screen.Lines[len(screen.Lines)-3], "Why: reload unit files"; got != want {
			t.Fatalf("reason line = %q, want %q", got, want)
		}
		if strings.Contains(strings.Join(screen.Lines, "\n"), "(no reason given)") {
			t.Fatalf("screen unexpectedly contains placeholder: %q", screen.Lines)
		}
	})

	t.Run("when command does not fit", func(t *testing.T) {
		items := []core.Item{
			{Do: makeCommand300("abcdef0123"), Why: ""},
			{Do: "echo item 2", Why: ""},
			{Do: "echo item 3", Why: ""},
			{Do: "echo item 4", Why: ""},
		}
		state := view.State{
			List: core.List{
				Title: "Empty",
				Items: items,
			},
			Statuses: []core.Status{core.Pending, core.Pending, core.Pending, core.Pending},
			Selected: 0,
			Note:     "ready",
		}
		screen, err := view.Rows(state, 6, 40)
		if err != nil {
			t.Fatalf("Rows error = %v", err)
		}
		if screen.Fits {
			t.Fatalf("Fits = true, want false")
		}
		if len(screen.Lines) != 6 {
			t.Fatalf("len(Lines) = %d, want 6", len(screen.Lines))
		}
		if got, want := screen.Lines[len(screen.Lines)-3], "Why: (no reason given)"; got != want {
			t.Fatalf("empty reason line = %q, want %q", got, want)
		}
		if prev := screen.Lines[len(screen.Lines)-4]; !strings.Contains(prev, "2. echo item 2") {
			t.Fatalf("line above empty reason = %q, want item 2 (no blank list padding)", prev)
		}
		if note := screen.Lines[len(screen.Lines)-2]; note != "ready" {
			t.Fatalf("note line = %q, want %q", note, "ready")
		}
	})

	t.Run("empty reason wraps and counts toward Fits", func(t *testing.T) {
		// Prefix ">   1. " has width 7; 83 'a's wraps to 3 lines at cols=40 (33 + 40 + 10).
		cmd := strings.Repeat("a", 83)
		state := view.State{
			List: core.List{
				Title: "Tight",
				Items: []core.Item{{Do: cmd, Why: ""}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}

		// At 6x40, avail = 6 - 1 - 2 = 3; 3 command lines + 1 reason line = 4 > 3.
		tight, err := view.Rows(state, 6, 40)
		if err != nil {
			t.Fatalf("Rows(6, 40) error = %v", err)
		}
		if tight.Fits {
			t.Fatalf("Rows(6, 40) Fits = true, want false; lines=%q", tight.Lines)
		}
		if got, want := tight.Lines[len(tight.Lines)-3], "Why: (no reason given)"; got != want {
			t.Fatalf("Rows(6, 40) reason line = %q, want %q", got, want)
		}

		// At 7x40, avail = 7 - 1 - 2 = 4; 3 + 1 == 4.
		fit, err := view.Rows(state, 7, 40)
		if err != nil {
			t.Fatalf("Rows(7, 40) error = %v", err)
		}
		if !fit.Fits {
			t.Fatalf("Rows(7, 40) Fits = false, want true; lines=%q", fit.Lines)
		}
		if got := joinedSelected(t, fit.Lines); got != "1. "+cmd {
			t.Fatalf("joined selected = %q, want %q", got, "1. "+cmd)
		}
		if got, want := fit.Lines[len(fit.Lines)-3], "Why: (no reason given)"; got != want {
			t.Fatalf("Rows(7, 40) reason line = %q, want %q", got, want)
		}

		// At cols=15, "Why: (no reason given)" (22 cols) wraps across 2 lines.
		narrowState := view.State{
			List: core.List{
				Title: "Narrow",
				Items: []core.Item{{Do: "echo hi", Why: ""}},
			},
			Statuses: []core.Status{core.Pending},
			Selected: 0,
		}
		narrowTight, err := view.Rows(narrowState, 5, 15)
		if err != nil {
			t.Fatalf("Rows(5, 15) error = %v", err)
		}
		if narrowTight.Fits {
			t.Fatalf("Rows(5, 15) Fits = true, want false; lines=%q", narrowTight.Lines)
		}
		for i, line := range narrowTight.Lines {
			if w := displayWidth(line); w > 15 {
				t.Fatalf("Rows(5, 15) line %d width %d > 15: %q", i, w, line)
			}
		}
		if got, want := narrowTight.Lines[len(narrowTight.Lines)-3], "Why: (no reas…"; got != want {
			t.Fatalf("Rows(5, 15) fallback reason line = %q, want %q", got, want)
		}

		narrowFit, err := view.Rows(narrowState, 6, 15)
		if err != nil {
			t.Fatalf("Rows(6, 15) error = %v", err)
		}
		if !narrowFit.Fits {
			t.Fatalf("Rows(6, 15) Fits = false, want true; lines=%q", narrowFit.Lines)
		}
		for i, line := range narrowFit.Lines {
			if w := displayWidth(line); w > 15 {
				t.Fatalf("Rows(6, 15) line %d width %d > 15: %q", i, w, line)
			}
		}
		gotWhy, whyLineCount := joinedReason(t, narrowFit.Lines)
		if gotWhy != "(no reason given)" || whyLineCount != 2 {
			t.Fatalf("Rows(6, 15) reason = (%q, %d lines), want (%q, 2 lines)", gotWhy, whyLineCount, "(no reason given)")
		}

		veryNarrow, err := view.Rows(narrowState, 10, 5)
		if err != nil {
			t.Fatalf("Rows(10, 5) error = %v", err)
		}
		if veryNarrow.Fits {
			t.Fatalf("Rows(10, 5) Fits = true, want false; lines=%q", veryNarrow.Lines)
		}
		if got, want := veryNarrow.Lines[len(veryNarrow.Lines)-3], "Why…"; got != want {
			t.Fatalf("Rows(10, 5) fallback reason line = %q, want %q", got, want)
		}
	})
}

func TestRowsDoneCountOnlyCountsOK(t *testing.T) {
	tests := []struct {
		name      string
		statuses  []core.Status
		wantCount string
		wantMarks []string
	}{
		{
			name:      "one ok one skipped one failed one waiting",
			statuses:  []core.Status{core.OK, core.Skipped, core.Failed, core.Pending},
			wantCount: "1/4 done",
			wantMarks: []string{"✓", "–", "✗"},
		},
		{
			name:      "skipped failed and waiting only",
			statuses:  []core.Status{core.Skipped, core.Failed, core.Pending},
			wantCount: "0/3 done",
			wantMarks: []string{"–", "✗"},
		},
		{
			name:      "two ok one skipped one failed",
			statuses:  []core.Status{core.OK, core.OK, core.Skipped, core.Failed},
			wantCount: "2/4 done",
			wantMarks: []string{"✓", "–", "✗"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := make([]core.Item, len(tc.statuses))
			for i := range items {
				items[i] = core.Item{Do: fmt.Sprintf("echo item %d", i+1), Why: "reason"}
			}
			screen, err := view.Rows(view.State{
				List:     core.List{Title: "Status", Items: items},
				Statuses: tc.statuses,
				Selected: 0,
			}, 10, 60)
			if err != nil {
				t.Fatalf("Rows error = %v", err)
			}
			if !strings.Contains(screen.Lines[0], tc.wantCount) {
				t.Fatalf("header = %q, want %q", screen.Lines[0], tc.wantCount)
			}
			joined := strings.Join(screen.Lines, "\n")
			for _, mark := range tc.wantMarks {
				if !strings.Contains(joined, mark) {
					t.Fatalf("screen missing mark %q:\n%s", mark, joined)
				}
			}
		})
	}
}
