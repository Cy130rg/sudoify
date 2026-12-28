package fake_test

import (
	"context"
	"errors"
	"testing"

	"sudoify/internal/core"
	"sudoify/internal/run/fake"
)

func TestRunner(t *testing.T) {
	wantErr := errors.New("boom")
	r := &fake.Runner{
		RunErrs:   []error{nil, wantErr},
		AuthErr:   wantErr,
		DeauthErr: wantErr,
	}
	ctx := context.Background()

	if err := r.Run(ctx, core.Item{Do: "echo 1"}, ""); err != nil {
		t.Fatalf("first Run error = %v, want nil", err)
	}
	if err := r.Run(ctx, core.Item{Do: "echo 2"}, "user@host"); !errors.Is(err, wantErr) {
		t.Fatalf("second Run error = %v, want %v", err, wantErr)
	}
	if len(r.Calls) != 2 || r.Calls[1].Host != "user@host" || r.Calls[1].Item.Do != "echo 2" {
		t.Fatalf("unexpected Calls: %+v", r.Calls)
	}

	if err := r.Auth(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("Auth error = %v, want %v", err, wantErr)
	}
	if err := r.Deauth(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("Deauth error = %v, want %v", err, wantErr)
	}
	if r.AuthCalls != 1 || r.DeauthCalls != 1 {
		t.Fatalf("AuthCalls=%d DeauthCalls=%d, want 1 and 1", r.AuthCalls, r.DeauthCalls)
	}
}
