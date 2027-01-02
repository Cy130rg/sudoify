package core_test

import (
	"testing"
	"time"

	"sudoify/internal/core"
)

func TestStatusString(t *testing.T) {
	tests := []struct {
		status core.Status
		want   string
	}{
		{core.Pending, "pending"},
		{core.OK, "ok"},
		{core.Failed, "failed"},
		{core.Skipped, "skipped"},
		{core.Status(99), "unknown"},
	}
	for _, tc := range tests {
		if got := tc.status.String(); got != tc.want {
			t.Errorf("Status(%d).String() = %q, want %q", tc.status, got, tc.want)
		}
	}
}

func TestTypes(t *testing.T) {
	var zero core.List
	if zero.Host != "" || len(zero.Items) != 0 || !zero.Made.IsZero() {
		t.Fatalf("unexpected zero List: %+v", zero)
	}

	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	list := core.List{
		Title: "Check service",
		Host:  "user@host",
		From:  "/srv/app",
		Items: []core.Item{{Do: "echo ok", Why: "verify output"}},
		Made:  now,
	}
	if list.Title != "Check service" || list.Host != "user@host" || list.From != "/srv/app" {
		t.Fatalf("unexpected List fields: %+v", list)
	}
	if len(list.Items) != 1 || list.Items[0].Do != "echo ok" || list.Items[0].Why != "verify output" {
		t.Fatalf("unexpected List.Items: %+v", list.Items)
	}
	if !list.Made.Equal(now) {
		t.Fatalf("List.Made = %v, want %v", list.Made, now)
	}
	if (core.Item{}).IsPage() {
		t.Fatal("zero Item.IsPage() = true, want false")
	}
	if (core.Item{Do: "echo ok"}).IsPage() {
		t.Fatal("command Item.IsPage() = true, want false")
	}
	page := core.Item{
		Page:  "https://example.com/settings",
		Why:   "update setting",
		Steps: []string{"Click \"Save\""},
	}
	if !page.IsPage() {
		t.Fatal("page Item.IsPage() = false, want true")
	}
}
