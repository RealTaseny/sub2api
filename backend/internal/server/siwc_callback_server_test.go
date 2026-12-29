package server

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSIWCCallbackIsolation(t *testing.T) {
	const host = "127.0.0.1:1455"
	calls := 0
	handler := siwcCallback(host, func(_ context.Context, input service.OpenAIExchangeCodeInput) error {
		calls++
		require.Equal(t, "one-time-secret", input.Code)
		require.Equal(t, "s", input.State)
		require.Equal(t, "client", input.ClientID)
		if input.Error != "" {
			return errors.New("sensitive error")
		}
		return nil
	})
	const callback = "/auth/callback?state=s&code=one-time-secret&client_id=client"
	for _, tt := range []struct {
		method string
		host   string
		path   string
		status int
	}{
		{"GET", "localhost:1455", callback, 404},
		{"GET", "127.0.0.1:8080", callback, 404},
		{"GET", host, "/auth/callback/", 404},
		{"GET", host, "/auth/%63allback?state=x", 404},
		{"POST", host, callback, 405},
		{"GET", host, callback + "&state=second", 400},
		{"GET", host, callback + "&code=second", 400},
		{"GET", host, callback + "&error=denied", 400},
		{"GET", host, callback, 200},
	} {
		req := httptest.NewRequest(tt.method, "http://"+tt.host+tt.path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, tt.status, w.Code)
		require.NotContains(t, w.Body.String(), "one-time-secret")
		require.NotContains(t, w.Body.String(), "sensitive error")
		require.False(t, strings.Contains(w.Body.String(), "https://"))
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
		require.Contains(t, w.Header().Get("Content-Security-Policy"), "default-src 'none'")
	}
	require.Equal(t, 2, calls)
}

func TestSIWCCallbackCompletesAfterTabCloses(t *testing.T) {
	const host = "127.0.0.1:1455"
	ctx, cancel := context.WithCancel(t.Context())
	req := httptest.NewRequest("GET", "http://"+host+"/auth/callback?state=state&code=code", nil).WithContext(ctx)
	handler := siwcCallback(host, func(ctx context.Context, input service.OpenAIExchangeCodeInput) error {
		cancel()
		require.NoError(t, ctx.Err())
		_, hasDeadline := ctx.Deadline()
		require.True(t, hasDeadline)
		return nil
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)
}

func TestCodexCallbackRequiresLocalhost(t *testing.T) {
	handler := siwcCallback("127.0.0.1:1455", func(ctx context.Context, input service.OpenAIExchangeCodeInput) error {
		require.Equal(t, "codex.opaque", input.State)
		return nil
	})
	for host, want := range map[string]int{"localhost:1455": 200, "127.0.0.1:1455": 404, "unknown:1455": 404} {
		req := httptest.NewRequest("GET", "http://"+host+"/auth/callback?code=sample&state=codex.opaque", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, want, w.Code)
		require.NotContains(t, w.Body.String(), "sample")
	}
}
