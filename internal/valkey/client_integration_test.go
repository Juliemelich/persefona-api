//go:build integration

package valkey

import (
	"context"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/testenv"
)

// Run with: make test-integration
func TestPing(t *testing.T) {
	client := testenv.Valkey(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Ping(ctx, client); err != nil {
		t.Fatalf("ping: %v", err)
	}
}
