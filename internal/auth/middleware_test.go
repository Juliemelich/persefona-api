package auth

import (
	"context"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/staff"
)

func TestContextWithStaffRoundTrips(t *testing.T) {
	if _, ok := StaffFromContext(context.Background()); ok {
		t.Fatal("empty context must not carry a staff member")
	}

	want := &staff.Staff{ID: 3}
	got, ok := StaffFromContext(ContextWithStaff(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("expected %+v, got %+v (%v)", want, got, ok)
	}
}
