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

// PageState holds the data needed to render the directions screen for one web
// page step.
type PageState struct {
	// List is the list being shown.
	List core.List
	// Statuses holds the status of each item in List.Items.
	Statuses []core.Status
	// Item is the index of the page item inside List.Items.
	Item int
	// Current is the zero-based index of the direction awaiting Enter.
	Current int
	// Waiting is the number of additional kept lists waiting behind this one.
	Waiting int
	// OpenFailed reports whether starting the browser opener failed.
	OpenFailed bool
}

// Screen is the rendered output for one terminal size.
type Screen struct {
	// Lines holds the screen rows to display.
	Lines []string
	// Fits reports whether the place, the selected step, its reason, and any
	// page directions are displayed whole on screen.
	Fits bool
}

const (
	pageHeaderLabel  = "On the page:"
	pageSentNote     = "Sent to your browser. Nothing there? Open the address above yourself."
	pageFailedNote   = "The browser didn't start. Open the address above yourself."
	pageTooSmallNote = "Make the window larger to see every direction."
	pageNextKeys     = "Enter done, next | k back | r open page again | s skip | q quit"
	pageLastKeys     = "Enter all done | k back | r open page again | s skip | q quit"
	listPageKeys     = "Enter open page | s skip | j/k move | q quit"
	listPageDoneKeys = "r open page again | s skip | j/k move | q quit"
	listCmdKeys      = "Enter run | r rerun | s skip | e edit | j/k move | q quit"
	markSlotWidth    = 5 // matches displayWidth("  ✓ ") so every direction wraps identically across screens
)

func itemLabel(item core.Item) string {
	if item.IsPage() {
		return "web page: " + item.Page
	}
	return item.Do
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
	note, keys := buildFooterTail(state, sel, cols)

	// Reserve two rows for note and keys; the remaining rows hold the list and
	// the reason/direction lines, so at least one row is needed for each.
	avail := rows - len(header) - 2
	if avail < 2 {
		lines := header
		if len(lines) > rows {
			lines = lines[:rows]
		}
		return Screen{Lines: lines, Fits: false}, nil
	}

	selPrefix := "> " + statusMark(state.Statuses, sel) + " "
	numAndItem := fmt.Sprintf("%d. %s", sel+1, itemLabel(items[sel]))
	selLines, itemOK := wrapWithPrefix(selPrefix, numAndItem, cols)
	whyLines, whyOK := wrapReason(items[sel].Why, cols)

	var footer []string
	var itemAndDetailsFit bool
	if items[sel].IsPage() {
		labelOK := displayWidth(pageHeaderLabel) <= cols
		dirLines, dirsOK := wrapDirections(items[sel].Steps, -1, cols)
		itemAndDetailsFit = itemOK && whyOK && labelOK && dirsOK && len(selLines)+len(whyLines)+1+len(dirLines) <= avail
		if itemAndDetailsFit {
			footer = make([]string, 0, len(whyLines)+1+len(dirLines)+2)
			footer = append(footer, whyLines...)
			footer = append(footer, pageHeaderLabel)
			footer = append(footer, dirLines...)
			footer = append(footer, note, keys)
		} else {
			msg := fmt.Sprintf("%d. (too long to show whole here: make the window larger, or skip it)", sel+1)
			selLines = []string{truncate(selPrefix+msg, cols)}
			whyLines = []string{truncatedReason(items[sel].Why, cols)}
			footer = make([]string, 0, len(whyLines)+2)
			footer = append(footer, whyLines...)
			footer = append(footer, note, keys)
		}
	} else {
		itemAndDetailsFit = itemOK && whyOK && len(selLines)+len(whyLines) <= avail
		if !itemAndDetailsFit {
			msg := fmt.Sprintf("%d. (too long to show whole here: make the window larger, or skip it)", sel+1)
			selLines = []string{truncate(selPrefix+msg, cols)}
			whyLines = []string{truncatedReason(items[sel].Why, cols)}
		}
		footer = make([]string, 0, len(whyLines)+2)
		footer = append(footer, whyLines...)
		footer = append(footer, note, keys)
	}
	fits := placeFits && itemAndDetailsFit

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
		line := unselPrefix + fmt.Sprintf("%d. %s", i+1, itemLabel(items[i]))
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

// PageRows renders the interactive directions screen for a web page step.
//
// Contract:
//   - Shows the header, the full URL, the reason, "On the page:", all
//     directions (with check marks for completed directions and ">" on the
//     current one), the browser status note, and the keys line.
//   - Directions wrap identically to Rows because every mark reserves the same
//     width (markSlotWidth).
//   - When rows are short, blank lines are dropped first so anything that fits
//     whole in Rows also fits whole in PageRows.
//   - If the place, URL, reason, label, or any direction does not fit whole,
//     PageRows returns Fits false and displays "Make the window larger to see
//     every direction.".
//   - If rows or cols is below 1, or Item is not a page item with directions,
//     PageRows returns no lines and Fits false.
func PageRows(state PageState, rows, cols int) (Screen, error) {
	if rows < 1 || cols < 1 || state.Item < 0 || state.Item >= len(state.List.Items) {
		return Screen{Lines: nil, Fits: false}, nil
	}
	item := state.List.Items[state.Item]
	if !item.IsPage() || len(item.Steps) == 0 {
		return Screen{Lines: nil, Fits: false}, nil
	}

	cur := state.Current
	if cur < 0 {
		cur = 0
	} else if cur >= len(item.Steps) {
		cur = len(item.Steps) - 1
	}

	header, placeFits := buildHeader(State{
		List:     state.List,
		Statuses: state.Statuses,
		Waiting:  state.Waiting,
	}, cols)

	keysText := pageNextKeys
	if cur == len(item.Steps)-1 {
		keysText = pageLastKeys
	}
	keys := truncate(keysText, cols)

	noteText := pageSentNote
	if state.OpenFailed {
		noteText = pageFailedNote
	}
	note := truncate(noteText, cols)

	urlLines, urlOK := wrapWithPrefix("", item.Page, cols)
	whyLines, whyOK := wrapReason(item.Why, cols)
	labelOK := displayWidth(pageHeaderLabel) <= cols
	dirLines, dirsOK := wrapDirections(item.Steps, cur, cols)

	nonBlank := len(header) + len(urlLines) + len(whyLines) + 1 + len(dirLines) + 2
	fits := placeFits && urlOK && whyOK && labelOK && dirsOK && nonBlank <= rows
	if !fits {
		tooSmall := truncate(pageTooSmallNote, cols)
		switch {
		case rows == 1:
			return Screen{Lines: []string{tooSmall}, Fits: false}, nil
		case rows == 2:
			return Screen{Lines: []string{tooSmall, keys}, Fits: false}, nil
		case rows < len(header)+2:
			return Screen{Lines: []string{header[0], tooSmall, keys}, Fits: false}, nil
		default:
			lines := make([]string, 0, rows)
			lines = append(lines, header...)
			for len(lines) < rows-2 {
				lines = append(lines, "")
			}
			lines = append(lines, tooSmall, keys)
			return Screen{Lines: lines, Fits: false}, nil
		}
	}

	spare := rows - nonBlank
	afterHeader := 0
	afterWhy := 0
	beforeNote := 0
	switch {
	case spare >= 3:
		afterHeader = 1
		afterWhy = 1
		beforeNote = spare - 2
	case spare == 2:
		afterHeader = 1
		beforeNote = 1
	case spare == 1:
		beforeNote = 1
	}

	lines := make([]string, 0, rows)
	lines = append(lines, header...)
	for range afterHeader {
		lines = append(lines, "")
	}
	lines = append(lines, urlLines...)
	lines = append(lines, whyLines...)
	for range afterWhy {
		lines = append(lines, "")
	}
	lines = append(lines, pageHeaderLabel)
	lines = append(lines, dirLines...)
	for range beforeNote {
		lines = append(lines, "")
	}
	lines = append(lines, note, keys)
	return Screen{Lines: lines, Fits: true}, nil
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

func buildFooterTail(state State, sel int, cols int) (string, string) {
	note := truncate(escapeUnsafe(state.Note), cols)
	keysText := listCmdKeys
	if sel >= 0 && sel < len(state.List.Items) && state.List.Items[sel].IsPage() {
		status := core.Pending
		if sel < len(state.Statuses) {
			status = state.Statuses[sel]
		}
		if status == core.Pending {
			keysText = listPageKeys
		} else {
			keysText = listPageDoneKeys
		}
	}
	keys := truncate(keysText, cols)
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

func wrapDirections(steps []string, current int, cols int) ([]string, bool) {
	var all []string
	for i, step := range steps {
		mark := "    "
		if current >= 0 {
			switch {
			case i < current:
				mark = "  ✓ "
			case i == current:
				mark = ">   "
			}
		}
		numStr := fmt.Sprintf("%d. ", i+1)
		lines, ok := wrapDirection(mark, numStr, step, cols)
		if !ok {
			return nil, false
		}
		all = append(all, lines...)
	}
	return all, true
}

func wrapDirection(mark, numStr, text string, cols int) ([]string, bool) {
	maxW := cols - (markSlotWidth + len(numStr))
	if maxW < 1 {
		return nil, false
	}
	indent := strings.Repeat(" ", 4+len(numStr))

	var lines []string
	var cur strings.Builder
	cur.WriteString(mark)
	cur.WriteString(numStr)
	curW := 0

	chunks := splitKeepSpace(text)
	for _, chunk := range chunks {
		cw := displayWidth(chunk)
		if curW > 0 && curW+cw > maxW {
			lines = append(lines, cur.String())
			cur.Reset()
			cur.WriteString(indent)
			curW = 0
		}
		if cw <= maxW {
			cur.WriteString(chunk)
			curW += cw
			continue
		}
		for _, r := range chunk {
			rw := runeWidth(r)
			if rw > maxW {
				return nil, false
			}
			if curW > 0 && curW+rw > maxW {
				lines = append(lines, cur.String())
				cur.Reset()
				cur.WriteString(indent)
				curW = 0
			}
			cur.WriteRune(r)
			curW += rw
		}
	}
	lines = append(lines, cur.String())
	return lines, true
}

func splitKeepSpace(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			out = append(out, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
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
