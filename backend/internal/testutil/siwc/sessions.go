// Package siwc supplies isolated authorization storage without importing the
// service layer, so both internal service and HTTP tests can use the same store.
package siwc

import (
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func NewSessionStore(t *testing.T) *openai.SessionStore {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store, err := openai.NewSessionStore(client, strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	return store
}
