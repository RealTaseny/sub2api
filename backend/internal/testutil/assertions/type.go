//go:build unit || integration

// Package assertions contains test assertions shared by the HTTP and database suites.
package assertions

import "testing"

// As reports a mismatched type at the call site without printing sensitive payloads.
func As[T any](t testing.TB, value any) T {
	t.Helper()
	typed, ok := value.(T)
	if !ok {
		t.Fatalf("unexpected type %T, expected %T", value, *new(T))
	}
	return typed
}
