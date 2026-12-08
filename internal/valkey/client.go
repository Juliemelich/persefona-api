package valkey

import (
	"context"
	"log/slog"
	"os"

	vk "github.com/valkey-io/valkey-go"

	"github.com/Juliemelich/persefona-api/internal/config"
)

// NewClient creates a new Valkey client and returns a pointer to it.
func NewClient(cfg *config.Config) vk.Client {
	options := vk.ClientOption{InitAddress: []string{cfg.ValkeyAddress}}
	if cfg.ValkeyUsername != "" {
		options.Username = cfg.ValkeyUsername
	}
	if cfg.ValkeyPassword != "" {
		options.Password = cfg.ValkeyPassword
	}

	client, err := vk.NewClient(options)
	if err != nil {
		slog.Error("Failed to create valkey client", slog.Any("error", err))
		os.Exit(1)
	}

	slog.Info("Valkey connection established.")

	return client
}

// Ping sends PING on the existing client and returns its error. It honors ctx.
func Ping(ctx context.Context, client vk.Client) error {
	return client.Do(ctx, client.B().Ping().Build()).Error()
}
