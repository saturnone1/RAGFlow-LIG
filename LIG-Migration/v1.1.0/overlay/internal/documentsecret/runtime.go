package documentsecret

import (
	"context"
	"errors"
	"os"
	"strings"

	"ragflow/internal/engine/kvrocks"
	"ragflow/internal/server"
)

var errSharedSecretUnavailable = errors.New("shared document encryption key is unavailable; check the persistent key store")

// fromRuntime preserves configured keys. A new deployment derives its document
// key from the same persistent secret used by every API and worker instance.
func fromRuntime(ctx context.Context) (*Keyring, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ring, err := resolveKeyring(os.Getenv, func() (string, error) {
		store := kvrocks.Get()
		if store == nil {
			return "", errSharedSecretUnavailable
		}
		return server.GetSecretKey(ctx, store)
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return ring, err
}

func resolveKeyring(getenv func(string) string, sharedSecret func() (string, error)) (*Keyring, error) {
	ring, err := fromEnvironment(getenv)
	if !errors.Is(err, ErrMissingKey) {
		return ring, err
	}
	secret, err := sharedSecret()
	if err != nil || strings.TrimSpace(secret) == "" {
		return nil, errSharedSecretUnavailable
	}
	return fromEnvironment(func(name string) string {
		if name == "RAGFLOW_SECRET_KEY" {
			return secret
		}
		return getenv(name)
	})
}
