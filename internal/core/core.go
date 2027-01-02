package core

import "time"

// Item is one step proposed for approval together with the reason it exists:
// either a shell command (Do) or a web page (Page) with ordered directions (Steps).
type Item struct {
	// Do is the exact command string shown to the person and passed to the shell.
	Do string
	// Why explains why the step is needed.
	Why string
	// Page is an https URL to open in the browser when this item is a page step.
	Page string
	// Steps holds the ordered directions to tick off on Page.
	Steps []string
}

// IsPage reports whether the item opens a web page instead of running a command.
func (i Item) IsPage() bool {
	return i.Page != ""
}

// List is a batch of commands presented together for one-by-one approval.
type List struct {
	// Title describes the list as a whole.
	Title string
	// Host is empty for the local machine, or a remote host target for ssh.
	Host string
	// From is the working directory from which sudoify was called when kept.
	From string
	// Items holds the commands in presentation order.
	Items []Item
	// Made records when the list was saved to the waiting directory.
	Made time.Time
}

// Status tracks the state of one Item inside a picker session.
type Status int

const (
	// Pending indicates the command has not been run or skipped yet.
	Pending Status = iota
	// OK indicates the command ran and exited with status zero.
	OK
	// Failed indicates the command ran and exited with a non-zero status.
	Failed
	// Skipped indicates the person chose to skip the command.
	Skipped
)

// String returns a lowercase label for the status.
func (s Status) String() string {
	switch s {
	case Pending:
		return "pending"
	case OK:
		return "ok"
	case Failed:
		return "failed"
	case Skipped:
		return "skipped"
	default:
		return "unknown"
	}
}
