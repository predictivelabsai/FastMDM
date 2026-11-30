package store

import (
	"context"
	"strings"
)

// Open returns a memory store when url is empty, otherwise Postgres.
func Open(ctx context.Context, url string, migrate bool) (Store, error) {
	if strings.TrimSpace(url) == "" {
		return NewMemory(), nil
	}
	return OpenPostgres(ctx, url, migrate)
}
