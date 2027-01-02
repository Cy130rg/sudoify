package fake

import (
	"context"

	"sudoify/internal/core"
	"sudoify/internal/run"
)

// Call records one invocation of Runner.Run.
type Call struct {
	Item core.Item
	Host string
}

// Runner is an in-memory run.Runner that records every call.
type Runner struct {
	// Calls holds every item and host passed to Run in order.
	Calls []Call
	// OpenCalls holds every URL passed to Open in order.
	OpenCalls []string
	// AuthCalls counts calls to Auth.
	AuthCalls int
	// DeauthCalls counts calls to Deauth.
	DeauthCalls int

	// Optional error and channel hooks.
	RunErr    error
	RunErrs   []error
	OpenErr   error
	OpenErrs  []error
	OpenCh    <-chan error
	OpenChs   []<-chan error
	AuthErr   error
	DeauthErr error
}

var _ run.Runner = (*Runner)(nil)

// Run appends the call to Calls and returns the next error from RunErrs, or
// RunErr when RunErrs is empty.
func (r *Runner) Run(ctx context.Context, item core.Item, host string) error {
	_ = ctx
	r.Calls = append(r.Calls, Call{Item: item, Host: host})
	if len(r.RunErrs) > 0 {
		err := r.RunErrs[0]
		r.RunErrs = r.RunErrs[1:]
		return err
	}
	return r.RunErr
}

// Open appends rawURL to OpenCalls, returns the next error from OpenErrs (or
// OpenErr), or returns the next channel from OpenChs (or OpenCh).
func (r *Runner) Open(rawURL string) (<-chan error, error) {
	r.OpenCalls = append(r.OpenCalls, rawURL)
	if len(r.OpenErrs) > 0 {
		err := r.OpenErrs[0]
		r.OpenErrs = r.OpenErrs[1:]
		if err != nil {
			return nil, err
		}
	} else if r.OpenErr != nil {
		return nil, r.OpenErr
	}
	if len(r.OpenChs) > 0 {
		ch := r.OpenChs[0]
		r.OpenChs = r.OpenChs[1:]
		return ch, nil
	}
	return r.OpenCh, nil
}

// Auth increments AuthCalls and returns AuthErr.
func (r *Runner) Auth(ctx context.Context) error {
	_ = ctx
	r.AuthCalls++
	return r.AuthErr
}

// Deauth increments DeauthCalls and returns DeauthErr.
func (r *Runner) Deauth(ctx context.Context) error {
	_ = ctx
	r.DeauthCalls++
	return r.DeauthErr
}
