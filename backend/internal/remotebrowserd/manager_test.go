package remotebrowserd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/config"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

const testSecret = "test-private-browser-secret-value-123456789"
const testSession = rb.SessionsPath + "/browser_1"

func authorization(codex bool) rb.NavigateOAuthRequest {
	path, redirect, state := "/api/accounts/authorize", "http://127.0.0.1:6789/auth/callback", "siwc-state"
	if codex {
		path, redirect, state = "/oauth/authorize", "http://localhost:1455/auth/callback", "codex.new-state"
	}
	q := url.Values{"state": {state}, "redirect_uri": {redirect}}
	return rb.NavigateOAuthRequest{AuthURL: "https://auth.openai.com" + path + "?" + q.Encode(), RedirectURI: redirect, State: state}
}

func browserRequest() rb.CreateSessionRequest {
	auth := authorization(false)
	return rb.CreateSessionRequest{
		ID: "browser_1", AuthURL: auth.AuthURL, RedirectURI: auth.RedirectURI, State: auth.State,
		Locale: "ja-JP", Timezone: "Asia/Tokyo", AcceptLanguage: "ja-JP,ja;q=0.9",
		Viewport: rb.Viewport{Width: 1200, Height: 800},
	}
}

// mockWorker exercises both real WebSocket interfaces. Only Chromium and its
// process launch are replaced, so tests require neither a display nor network.
type mockWorker struct {
	t        *testing.T
	manager  *SessionManager
	server   *httptest.Server
	commands chan cdpEvent
	mu       sync.Mutex
	conn     *websocket.Conn
}

func newMockWorker(t *testing.T) *mockWorker {
	t.Helper()
	cfg := config.DefaultOpenAIRemoteBrowserConfig()
	cfg.MaxSessions = 1
	cfg.SharedSecret = testSecret
	w := &mockWorker{t: t, commands: make(chan cdpEvent, 128)}
	cdp := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(rw, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		w.mu.Lock()
		w.conn = conn
		w.mu.Unlock()
		for {
			var cmd cdpEvent
			if conn.ReadJSON(&cmd) != nil {
				return
			}
			select {
			case w.commands <- cmd:
			case <-t.Context().Done():
				return
			}
			w.mu.Lock()
			switch cmd.Method {
			case "Target.setAutoAttach":
				err = conn.WriteJSON(attached("main", "about:blank"))
			case "Fetch.enable":
				err = conn.WriteJSON(params{"id": cmd.ID, "sessionId": cmd.SessionID, "result": params{}})
			}
			w.mu.Unlock()
			if err != nil {
				return
			}
		}
	}))
	t.Cleanup(cdp.Close)
	w.manager = &SessionManager{
		cfg: cfg, version: "Mock Chromium", sessions: make(map[string]*session),
		open: func(ctx context.Context, req rb.CreateSessionRequest) (*websocket.Conn, func(), error) {
			conn, _, err := new(websocket.Dialer).DialContext(ctx, "ws"+strings.TrimPrefix(cdp.URL, "http"), nil)
			return conn, func() {}, err
		},
		unlock: func() error { return nil },
	}
	w.server = httptest.NewServer(w.manager.Handler())
	t.Cleanup(w.server.Close)
	t.Cleanup(w.manager.Close)
	return w
}

func (w *mockWorker) request(method, path string, body any, status int) []byte {
	w.t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		require.NoError(w.t, err)
	}
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.server.URL+path, bytes.NewReader(data))
	require.NoError(w.t, err)
	req.Header.Set(rb.SecretHeader, testSecret)
	resp, err := w.server.Client().Do(req)
	require.NoError(w.t, err)
	defer func() { _ = resp.Body.Close() }()
	result, err := io.ReadAll(resp.Body)
	require.NoError(w.t, err)
	require.Equal(w.t, status, resp.StatusCode, string(result))
	return result
}

func (w *mockWorker) start() *session {
	w.t.Helper()
	w.request("POST", rb.SessionsPath, browserRequest(), 200)
	s := w.manager.lookup("browser_1")
	require.NotNil(w.t, s)
	return s
}

func (w *mockWorker) socket() *websocket.Conn {
	w.t.Helper()
	conn, _, err := new(websocket.Dialer).DialContext(w.t.Context(), "ws"+strings.TrimPrefix(w.server.URL, "http")+testSession+"/ws", http.Header{rb.SecretHeader: []string{testSecret}})
	require.NoError(w.t, err)
	w.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestManagerHTTPAuthorizationAndCapacity(t *testing.T) {
	w := newMockWorker(t)
	for _, path := range []string{"/healthz", rb.SessionsPath, testSession + "/ws", testSession + "/navigate-oauth", testSession + "/await-chain"} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", w.server.URL+path, nil)
		require.NoError(t, err)
		req.Header.Set(rb.SecretHeader, testSecret+"x")
		resp, err := w.server.Client().Do(req)
		require.NoError(t, err)
		require.Equal(t, 401, resp.StatusCode)
		_ = resp.Body.Close()
	}
	req := browserRequest()
	req.ProxyURL = "http://user:password@example.org:8080"
	req.AuthURL = "https://auth.openai.com.evil.invalid/"
	data := w.request("POST", rb.SessionsPath, req, 400)
	require.NotContains(t, string(data), "password")
	req = browserRequest()
	req.ExpiresAt = time.Now().Unix() - 1
	w.request("POST", rb.SessionsPath, req, 400)
	req = browserRequest()
	req.AcceptLanguage = "en\r\nX-Private: bad"
	w.request("POST", rb.SessionsPath, req, 400)
	start := time.Now().Unix()
	var response rb.CreateSessionResponse
	require.NoError(t, json.Unmarshal(w.request("POST", rb.SessionsPath, browserRequest(), 200), &response))
	require.Equal(t, "browser_1", response.ID)
	require.GreaterOrEqual(t, response.ExpiresAt, start+600)
	w.request("GET", testSession, nil, 204)
	var health rb.HealthResponse
	require.NoError(t, json.Unmarshal(w.request("GET", "/healthz", nil, 200), &health))
	require.Equal(t, 1, health.ActiveSessions)
	require.Equal(t, 1, health.MaxSessions)
	require.Equal(t, "Mock Chromium", health.ChromiumVersion)
	req = browserRequest()
	w.request("POST", rb.SessionsPath, req, 409)
	req.ID = "browser_2"
	w.request("POST", rb.SessionsPath, req, 429)
	w.request("POST", testSession+"/await-chain", nil, 409)
	w.request("POST", testSession+"/navigate-oauth", authorization(true), 409)
	w.request("DELETE", testSession, nil, 204)
	w.request("GET", testSession, nil, 404)
	w.request("DELETE", testSession, nil, 204)
	w.manager.Close()
	w.request("POST", rb.SessionsPath, req, 503)
}

func TestManagerReservesWhileStartingAndCancelsOnShutdown(t *testing.T) {
	w := newMockWorker(t)
	launching := make(chan struct{})
	w.manager.open = func(ctx context.Context, _ rb.CreateSessionRequest) (*websocket.Conn, func(), error) {
		close(launching)
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	finished := make(chan error, 1)
	go func() {
		_, err := w.manager.create(t.Context(), browserRequest())
		finished <- err
	}()
	select {
	case <-launching:
	case <-time.After(2 * time.Second):
		t.Fatal("browser launch did not start")
	}
	req := browserRequest()
	req.ID = "another"
	_, err := w.manager.create(t.Context(), req)
	require.ErrorIs(t, err, errCapacity)
	w.manager.Close()
	require.ErrorIs(t, <-finished, errUnavailable)
	require.Nil(t, w.manager.lookup("browser_1"))
}

func TestManagerDeadlines(t *testing.T) {
	for _, reason := range []string{"idle", "lifetime", "grace"} {
		t.Run(reason, func(t *testing.T) {
			w := newMockWorker(t)
			if reason == "lifetime" {
				w.manager.cfg.MaxSessionDurationSeconds = 1
			}
			s := w.start()
			client := w.socket()
			require.Equal(t, "ready", readEvent(t, client, "status").Status)
			readEvent(t, client, "meta")
			if reason == "idle" {
				require.NoError(t, s.do(t.Context(), func(c *controller) error {
					c.deadline = time.Now().Add(100 * time.Millisecond)
					return nil
				}))
				require.NoError(t, client.WriteJSON(rb.ClientMessage{Type: "ping"}))
				readEvent(t, client, "pong")
			}
			if reason == "grace" {
				require.NoError(t, s.do(t.Context(), func(c *controller) error {
					c.grace = 150 * time.Millisecond
					return nil
				}))
				w.pause("main", authorization(false).RedirectURI+"?state=siwc-state&code=ok")
				readEvent(t, client, "oauth_callback")
				w.request("POST", testSession+"/await-chain", nil, 204)
			}
			select {
			case <-s.done:
			case <-time.After(2500 * time.Millisecond):
				t.Fatal("session not reclaimed")
			}
			require.Nil(t, w.manager.lookup("browser_1"))
			_, _, err := client.ReadMessage()
			require.True(t, websocket.IsCloseError(err, rb.WorkerSessionEnded), "expected session expiration close, got %v", err)
		})
	}
}
