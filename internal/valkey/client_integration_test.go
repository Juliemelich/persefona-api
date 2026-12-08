//go:build integration

package valkey

import (
	"context"
	"os"
	"testing"
	"time"

	vk "github.com/valkey-io/valkey-go"
)

// Run with: VALKEY_ADDRESS=localhost:6380 go test -tags integration ./internal/valkey/...
func TestPing(t *testing.T) {
	addr := os.Getenv("VALKEY_ADDRESS")
	if addr == "" {
		t.Skip("VALKEY_ADDRESS not set")
	}
	client, err := vk.NewClient(vk.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatalf("valkey: %v", err)
	}
	t.Cleanup(client.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Ping(ctx, client); err != nil {
		t.Fatalf("ping: %v", err)
	}
}
