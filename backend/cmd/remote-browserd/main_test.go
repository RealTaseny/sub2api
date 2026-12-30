package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

func TestParseOptions(t *testing.T) {
	t.Setenv(prefix+"LISTEN", "0.0.0.0:1234")
	t.Setenv(prefix+"SHARED_SECRET", strings.Repeat("s", 32))
	t.Setenv(prefix+"CHROMIUM", "/opt/chrome")
	t.Setenv(prefix+"XVFB", "/opt/Xvfb")
	t.Setenv(prefix+"HEADLESS", "false")
	t.Setenv(prefix+"MAX_SESSIONS", "50")
	t.Setenv(prefix+"VIEWPORT_HEIGHT", "920")
	t.Setenv(prefix+"IDLE_TIMEOUT_SECONDS", "120")
	t.Setenv(prefix+"CHAIN_GRACE_SECONDS", "40")
	t.Setenv(prefix+"MAX_SESSION_DURATION_SECONDS", "500")
	t.Setenv(prefix+"DIAL_TIMEOUT_SECONDS", "3")
	opts, err := parseOptions([]string{"-healthcheck"})
	require.NoError(t, err)
	require.True(t, opts.health)
	require.Equal(t, "0.0.0.0:1234", opts.listen)
	require.Equal(t, strings.Repeat("s", 32), opts.cfg.SharedSecret)
	require.Equal(t, "/opt/chrome", opts.launch.Chromium)
	require.Equal(t, "/opt/Xvfb", opts.launch.Xvfb)
	require.False(t, opts.launch.Headless)
	require.NoError(t, opts.cfg.Normalize())
	require.Equal(t, 20, opts.cfg.MaxSessions)
	require.Equal(t, 920, opts.cfg.ViewportHeight)
	require.Equal(t, 120, opts.cfg.IdleTimeoutSeconds)
	require.Equal(t, 40, opts.cfg.ChainGraceSeconds)
	require.Equal(t, 500, opts.cfg.MaxSessionDurationSeconds)
	require.Equal(t, 3, opts.cfg.DialTimeoutSeconds)
	opts, err = parseOptions([]string{"-listen", "127.0.0.1:9090", "-secret", strings.Repeat("x", 32)})
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:9090", opts.listen)
	require.Equal(t, strings.Repeat("x", 32), opts.cfg.SharedSecret)
	t.Setenv(prefix+"MAX_SESSIONS", "invalid")
	_, err = parseOptions(nil)
	require.ErrorContains(t, err, "MAX_SESSIONS")
}

func TestHealthcheckOnlyUsesLoopbackAndNeverFollowsRedirects(t *testing.T) {
	var redirected atomic.Bool
	secret := strings.Repeat("a", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			redirected.Store(true)
		}
		if !rb.ValidSecret(r.Header.Get(rb.SecretHeader), secret) {
			http.Redirect(w, r, "/untrusted", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`{"max_sessions":2}`))
	}))
	defer server.Close()
	t.Setenv(prefix+"LISTEN", strings.Replace(server.Listener.Addr().String(), "127.0.0.1", "0.0.0.0", 1))
	t.Setenv(prefix+"SHARED_SECRET", secret)
	opts, err := parseOptions([]string{"-healthcheck"})
	require.NoError(t, err)
	require.NoError(t, run(t.Context(), opts))
	opts.cfg.SharedSecret = strings.Repeat("b", 32)
	require.Error(t, run(t.Context(), opts))
	require.False(t, redirected.Load())
	opts.listen = "0.0.0.0:9229@other.invalid"
	require.Error(t, run(t.Context(), opts))
}
