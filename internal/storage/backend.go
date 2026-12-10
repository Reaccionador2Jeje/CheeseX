package storage

import (
	"context"
	"io"
	"net/http"
)

// Backend is the object-storage contract used by CheeseX Hosting.
// Implementations must keep site versions isolated and switch the active
// version only after its index document has been verified.
type Backend interface {
	Put(ctx context.Context, site, version, relativePath, contentType string, source io.Reader) (int64, error)
	Publish(ctx context.Context, site, version string) error
	ActiveVersion(ctx context.Context, site string) (string, error)
	http.Handler
}
