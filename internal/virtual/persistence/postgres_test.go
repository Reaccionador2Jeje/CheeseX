package persistence

import (
	"context"
	"testing"
)

func TestEmptyDatabaseURLRejected(t *testing.T) {
	_, err := Open(context.Background(), "")
	if err == nil { t.Fatal("expected missing DATABASE_URL error") }
}
