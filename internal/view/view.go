package view

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"sudoify/internal/core"
)

// State holds the data needed to render one frame of the picker.
type State struct {
	// List is the list being shown.
	List core.List
	// Statuses holds the status of each item in List.Items.
	Statuses []core.Status
	// Selected is the index of the currently highlighted item.
	Selected int
	// Waiting is the number of additional kept lists waiting behind this one.
	Waiting int
	// Note is an optional one-line status message shown above the key hints.
	Note string
}

// Screen is the rendered output for one terminal size.
type Screen struct {
	// Lines holds the screen rows to display.
	Lines []string
	// Fits reports whether the place, the selected command, and its reason are
	// displayed whole on screen.
	Fits bool
}

// Rows renders state for a screen of rows by cols characters.
//
// Contract:
//   - The title line always starts with the place ("[on HOST]" or "[here]")
//     before anything from the title, and the place is never cut; if it does
//     not fit whole on the line, Fits is false.
//   - The chosen command and its reason (or "(no reason given)" when empty)
//     are shown whole over as many lines as they need, with every character
//     kept.
//   - All other commands get one line and may end in "…".
//   - If the chosen command and its reason do not fit on screen together, Rows
//     says so instead of showing only part of them (Fits is false), cuts the
//     reason to one line, and the picker must not run the command.
//   - Title and note are cut to their one line; wide letters (any character
//     outside ASCII) take two places.
//   - If rows or cols is below 1, Rows returns no lines and Fits false.
func Rows(state State, rows, cols int) (Screen, error) {
	if rows < 1 || cols < 1 || len(state.List.Items) == 0 {
		return Screen{Lines: nil, Fits: false}, nil
	}

	items := state.List.Items
	sel := state.Selected
	if sel < 0 {
		sel = 0
	} else if sel >= len(items) {
		sel = len(items) - 1
	}

	header, placeFits := buildHeader(state, cols)
	note, keys := buildFooterTail(state, cols)

	// Reserve two rows for note and keys; the remaining rows hold the list and
	// the reason lines, so at least one row is needed for each.
	avail := rows - len(header) - 2
	if avail < 2 {
		lines := header
		if len(lines) > rows {
			lines = lines[:rows]
		}
		return Screen{Lines: lines, Fits: false}, nil
	}

	selPrefix := "> " + statusMark(state.Statuses, sel) + " "
	numAndCmd := fmt.Sprintf("%d. %s", sel+1, items[sel].Do)
	selLines, cmdOK := wrapWithPrefix(selPrefix, numAndCmd, cols)
	whyLines, whyOK := wrapReason(items[sel].Why, cols)

	cmdAndWhyFit := cmdOK && whyOK && len(selLines)+len(whyLines) <= avail
	if !cmdAndWhyFit {
		msg := fmt.Sprintf("%d. (too long to show whole here: make the window larger, or skip it)", sel+1)
		selLines = []string{truncate(selPrefix+msg, cols)}
		whyLines = []string{truncatedReason(items[sel].Why, cols)}
	}
	fits := placeFits && cmdAndWhyFit

	footer := make([]string, 0, len(whyLines)+2)
	footer = append(footer, whyLines...)
	footer = append(footer, note, keys)

	listRows := rows - len(header) - len(footer)

	rem := listRows - len(selLines)
	before := min(sel, rem/2)
	after := min(len(items)-1-sel, rem-before)
	extraBefore := min(sel-before, rem-before-after)
	start := sel - before - extraBefore
	end := sel + 1 + after

	listLines := make([]string, 0, listRows)
	for i := start; i < end; i++ {
		if i == sel {
			listLines = append(listLines, selLines...)
			continue
		}
		unselPrefix := "  " + statusMark(state.Statuses, i) + " "
		line := unselPrefix + fmt.Sprintf("%d. %s", i+1, items[i].Do)
		listLines = append(listLines, truncate(line, cols))
	}
	for len(listLines) < listRows {
		listLines = append(listLines, "")
	}

	lines := make([]string, 0, len(header)+len(listLines)+len(footer))
	lines = append(lines, header...)
	lines = append(lines, listLines...)
	lines = append(lines, footer...)

	return Screen{Lines: lines, Fits: fits}, nil
}

func buildHeader(state State, cols int) ([]string, bool) {
	items := state.List.Items
	done := 0
	for i := range items {
		if i < len(state.Statuses) && state.Statuses[i] == core.OK {
			done++
		}
	}

	place := "[here]"
	if state.List.Host != "" {
		place = "[on " + state.List.Host + "]"
	}
	title := state.List.Title
	if title == "" {
		title = "sudoify"
	}
	progress := fmt.Sprintf("%d/%d done", done, len(items))

	placeW := displayWidth(place)
	titleW := displayWidth(title)
	progW := displayWidth(progress)

	var top string
	placeFits := true
	if placeW > cols {
		placeFits = false
		top = truncate("(window too narrow)", cols)
	} else if placeW+1+titleW+2+progW <= cols {
		top = place + " " + title + "  " + progress
	} else if availTitle := cols - placeW - 3 - progW; availTitle >= 3 {
		top = place + " " + truncate(title, availTitle) + "  " + progress
	} else if placeW+2+progW <= cols {
		top = place + "  " + progress
	} else {
		top = place
	}

	header := []string{top}
	if !state.List.Made.IsZero() {
		kept := fmt.Sprintf(
			"Kept %s | %d more waiting | from %s",
			state.List.Made.UTC().Format("2006-01-02 15:04 UTC"),
			state.Waiting,
			escapeASCII(state.List.From),
		)
		header = append(header, truncate(kept, cols))
	}
	return header, placeFits
}

func buildFooterTail(state State, cols int) (string, string) {
	note := truncate(escapeUnsafe(state.Note), cols)
	keys := truncate("Enter run | r rerun | s skip | e edit | j/k move | q quit", cols)
	return note, keys
}

const noReasonText = "(no reason given)"

func reasonText(reason string) string {
	if reason == "" {
		return noReasonText
	}
	return reason
}

func wrapReason(reason string, cols int) ([]string, bool) {
	return wrapWithPrefix("Why: ", reasonText(reason), cols)
}

func truncatedReason(reason string, cols int) string {
	return truncate("Why: "+reasonText(reason), cols)
}

func statusMark(statuses []core.Status, idx int) string {
	if idx < 0 || idx >= len(statuses) {
		return " "
	}
	switch statuses[idx] {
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

func runeWidth(r rune) int {
	if r >= 0x20 && r <= 0x7e {
		return 1
	}
	return 2
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

func truncate(s string, cols int) string {
	if cols <= 0 {
		return ""
	}
	if displayWidth(s) <= cols {
		return s
	}
	if cols < 2 {
		var b strings.Builder
		w := 0
		for _, r := range s {
			rw := runeWidth(r)
			if w+rw > cols {
				break
			}
			b.WriteRune(r)
			w += rw
		}
		return b.String()
	}
	limit := cols - 2
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runeWidth(r)
		if w+rw > limit {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteRune('…')
	return b.String()
}

func wrapWithPrefix(prefix, text string, cols int) ([]string, bool) {
	pw := displayWidth(prefix)
	if pw >= cols {
		return nil, false
	}
	var lines []string
	var cur strings.Builder
	cur.WriteString(prefix)
	w := pw

	for _, r := range text {
		rw := runeWidth(r)
		if rw > cols {
			return nil, false
		}
		if w+rw > cols {
			lines = append(lines, cur.String())
			cur.Reset()
			w = 0
		}
		cur.WriteRune(r)
		w += rw
	}
	lines = append(lines, cur.String())
	return lines, true
}

func escapeASCII(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&b, `\x%02x`, s[i])
			i++
			continue
		}
		if r >= 0x20 && r <= 0x7e {
			b.WriteByte(byte(r))
		} else {
			q := strconv.QuoteRuneToASCII(r)
			b.WriteString(q[1 : len(q)-1])
		}
		i += size
	}
	return b.String()
}

func escapeUnsafe(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&b, `\x%02x`, s[i])
			i++
			continue
		}
		if unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			q := strconv.QuoteRuneToASCII(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}
