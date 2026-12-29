//go:build e2e

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func e2eSetting(t *testing.T, key string) string {
	t.Helper()
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		t.Skipf("%s is required for this external test", key)
	}
	return value
}

func e2eRequest(t *testing.T, method, path, credential string, payload any) *http.Response {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		body = bytes.NewReader(raw)
	}
	base := strings.TrimRight(e2eSetting(t, "BASE_URL"), "/")
	// Cleanup of temporary keys may run after t.Context's cancellation.
	req, err := http.NewRequestWithContext(context.Background(), method, base+path, body)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	client := http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	require.NoError(t, err)
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("%s %s returned HTTP %d", method, path, resp.StatusCode)
	}
	return resp
}

func e2eJSON(t *testing.T, method, path, credential string, payload any) []byte {
	t.Helper()
	resp := e2eRequest(t, method, path, credential, payload)
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.True(t, json.Valid(b), "expected a JSON response from %s", path)
	return b
}
