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
	// AuthCalls counts calls to Auth.
	AuthCalls int
	// DeauthCalls counts calls to Deauth.
	DeauthCalls int

	// Optional error hooks.
	RunErr    error
	RunErrs   []error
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
