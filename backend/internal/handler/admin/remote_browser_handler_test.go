package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func browserTestAdmin(c *gin.Context, id int64) {
	c.Set("auth_method", service.AuditAuthMethodJWT)
	c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
	c.Request = c.Request.WithContext(openai.WithSessionAdmin(c.Request.Context(), id))
}

func TestRemoteBrowserRequiresFullAdminJWT(t *testing.T) {
	h := new(RemoteBrowserHandler)
	for _, handler := range []gin.HandlerFunc{h.Status, h.Create, h.Attach, h.Close, h.WebSocket} {
		for _, kind := range []string{"anonymous", "user", "full-key", "scoped-key", "mixed-key", "no-user"} {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/", strings.NewReader("{}"))
			if kind != "anonymous" {
				browserTestAdmin(c, 7)
			}
			switch kind {
			case "user":
				c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
			case "full-key":
				c.Set("auth_method", service.AuditAuthMethodAdminAPIKey)
			case "scoped-key":
				c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{KeyID: "key-1"}))
			case "mixed-key":
				c.Request.Header.Set("X-API-Key", "adm_sc_test")
			case "no-user":
				browserTestAdmin(c, 0)
			}
			handler(c)
			require.Equal(t, http.StatusForbidden, w.Code, kind)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		}
	}
}

func TestRemoteBrowserRejectsUntrustedTargets(t *testing.T) {
	h := new(RemoteBrowserHandler)
	for property, handler := range map[string]gin.HandlerFunc{"session_id": h.Create, "codex_session_id": h.Attach} {
		for _, field := range []string{"auth_url", "redirect_uri", "proxy_url", "proxy_id", "password", "state", "account_id", "admin_user_id"} {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{%q:"pending",%q:"private-marker"}`, property, field)))
			browserTestAdmin(c, 7)
			handler(c)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.NotContains(t, w.Body.String(), "private-marker")
		}
	}
}

func TestRemoteBrowserWSOrigins(t *testing.T) {
	saved := opsWSProxyConfig
	t.Cleanup(func() { opsWSProxyConfig = saved })
	opsWSProxyConfig = OpsWSProxyConfig{TrustProxy: true, OriginPolicy: OriginPolicyStrict, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}
	for _, tc := range []struct {
		origin, host, peer, forwarded string
		ok                            bool
	}{
		{"http://localhost:5173", "localhost:8080", "127.0.0.1:1234", "", true},
		{"https://admin.example.org", "sub2api:8080", "127.0.0.1:1234", "admin.example.org", true},
		{"https://admin.example.org", "sub2api:8080", "203.0.113.1:1234", "admin.example.org", false},
		{"https://evil.example.org", "admin.example.org", "127.0.0.1:1234", "", false},
		{"https://x@admin.example.org", "admin.example.org", "127.0.0.1:1234", "", false},
		{"", "admin.example.org", "127.0.0.1:1234", "", false},
	} {
		req := httptest.NewRequest("GET", "http://localhost/ws", nil)
		req.Host, req.RemoteAddr = tc.host, tc.peer
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-Forwarded-Host", tc.forwarded)
		require.Equal(t, tc.ok, upgrader.CheckOrigin(req), tc.origin)
	}
}

type browserTestIssuer struct {
	siwcHandlerIssuer
	exchanged atomic.Int32
}

func (i *browserTestIssuer) ExchangeCode(_ context.Context, session *openai.OAuthSession, code, client string) (*openai.TokenResponse, error) {
	if code != "private-grant" || client != "issued" || session.CodeVerifier != "private-pkce" {
		return nil, openai.ErrSIWCInvalidIdentity
	}
	i.exchanged.Add(1)
	scope := openai.SIWCScopes
	return &openai.TokenResponse{AccessToken: "private-access", RefreshToken: "private-refresh", IDToken: "server-id", Scope: &scope, ExpiresIn: 3600}, nil
}

func TestRemoteBrowserWSOnlyRelaysPublicEventsAndClaimsOnce(t *testing.T) {
	cfg := new(config.Config)
	conf := config.DefaultOpenAIRemoteBrowserConfig()
	conf.Enabled = true
	conf.SharedSecret = strings.Repeat("q", 32)
	ctx := openai.WithSessionAdmin(t.Context(), 7)
	rd := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: rd.Addr()})
	defer client.Close()
	store, err := openai.NewSessionStore(client, strings.Repeat("k", 32))
	require.NoError(t, err)
	auth := &openai.OAuthSession{AdminUserID: 7, CreatedAt: time.Now(), ClientID: openai.SIWCDynamicClient, ExtAgentHostID: "host",
		State: "private-state", Nonce: "private-nonce", CodeVerifier: "private-pkce", RedirectURI: "http://127.0.0.1:1455/auth/callback"}
	auth.AuthURL = auth.AuthorizationURL("test", "")
	oauthID, err := store.Create(ctx, auth)
	require.NoError(t, err)
	callback := rb.ServerMessage{Type: "oauth_callback", Code: "private-grant", ClientID: "issued", State: auth.State, Issuer: openai.SIWCIssuer}
	var connects atomic.Int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rb.ValidSecret(r.Header.Get(rb.SecretHeader), conf.SharedSecret) || r.Header.Get("Sec-WebSocket-Protocol") != "" {
			t.Error("worker authentication mismatch")
			w.WriteHeader(403)
			return
		}
		switch {
		case r.URL.Path == rb.SessionsPath:
			var req rb.CreateSessionRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.AuthURL != auth.AuthURL || req.State != auth.State || req.ProxyURL != "" {
				t.Error("worker did not get authoritative pending session")
				w.WriteHeader(400)
				return
			}
			_ = json.NewEncoder(w).Encode(rb.CreateSessionResponse{ID: req.ID, ExpiresAt: req.ExpiresAt})
		case strings.HasSuffix(r.URL.Path, "/ws"):
			up := websocket.Upgrader{}
			ws, err := up.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer ws.Close()
			n := connects.Add(1)
			if n == 3 {
				_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(rb.WorkerSessionEnded, "closed"), time.Now().Add(time.Second))
				return
			}
			if n == 1 {
				_ = ws.WriteJSON(gin.H{"type": "meta", "url": "https://user:password@auth.openai.com/log-in?code=private-grant#secret", "title": "Login", "code": "private-grant", "refresh_token": "private-refresh", "proxy_url": "private-proxy"})
				_ = ws.WriteMessage(websocket.BinaryMessage, rb.EncodeFrame(21, []byte{0xff, 0xd8, 0xff, 0xd9}))
				var ack rb.ClientMessage
				_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
				if ws.ReadJSON(&ack) != nil || ack.Type != "frame_ack" || ack.FrameSeq != 21 {
					t.Error("missing frame acknowledgement")
					return
				}
			}
			_ = ws.WriteJSON(callback)
			_ = ws.WriteJSON(gin.H{"type": "private", "code": "private-grant"})
			_ = ws.WriteJSON(gin.H{"type": "pong", "state": "private-state"})
			_, _, _ = ws.ReadMessage()
		default:
			w.WriteHeader(204)
		}
	}))
	defer worker.Close()
	conf.Endpoint = worker.URL
	cfg.OpenAI.RemoteBrowser = conf
	issuer := &browserTestIssuer{siwcHandlerIssuer: siwcHandlerIssuer{expectedNonce: auth.Nonce}}
	refresh := service.NewOAuthRefreshAPI(nil, nil, nil, issuer, cfg)
	oauth := service.ProvideOpenAIOAuthService(refresh, nil, cfg, store)
	browsers := service.ProvideRemoteBrowserService(cfg, oauth, nil, nil, client, nil)
	defer browsers.Shutdown(context.Background())
	h := NewRemoteBrowserHandler(browsers)
	recorder := new(siwcAdminRecorder)
	oauthHandler := NewOpenAIOAuthHandler(oauth, recorder, refresh, browsers)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		var owner int64 = 7
		if c.Request.Header.Get("X-Test-Other-Admin") != "" {
			owner = 8
		}
		browserTestAdmin(c, owner)
		c.Next()
	})
	const base = "/api/v1/admin/openai/remote-browser/sessions"
	router.POST(base, h.Create)
	router.POST("/claim", oauthHandler.CreateAccountFromOAuth)
	router.GET(base+"/:id/ws", h.WebSocket)
	router.DELETE(base+"/:id", h.Close)
	app := httptest.NewServer(router)
	defer app.Close()
	rest := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(fmt.Sprintf(`{"session_id":%q}`, oauthID)))
		router.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "private-")
		return rec
	}
	var result struct {
		Data service.RemoteBrowserResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rest("POST", base).Body.Bytes(), &result))
	require.Equal(t, "direct", result.Data.ProxyMode)
	dial := websocket.Dialer{Subprotocols: []string{"sub2api-admin", "jwt.private-jwt"}}
	endpoint := "ws" + strings.TrimPrefix(app.URL, "http") + result.Data.WSPath
	for _, headers := range []http.Header{{"Origin": {"https://bad-origin.invalid"}}, {"X-Test-Other-Admin": {"true"}}} {
		_, resp, err := dial.DialContext(ctx, endpoint, headers)
		require.Error(t, err)
		require.NotNil(t, resp)
		require.Contains(t, []int{403, 404}, resp.StatusCode)
		_ = resp.Body.Close()
	}
	require.Zero(t, connects.Load())
	for attempt := range 2 {
		ws, resp, err := dial.DialContext(ctx, endpoint, http.Header{"Origin": {app.URL}})
		require.NoError(t, err)
		require.Equal(t, "sub2api-admin", resp.Header.Get("Sec-WebSocket-Protocol"))
		require.NoError(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
		var events []string
		for {
			kind, raw, err := ws.ReadMessage()
			require.NoError(t, err)
			if kind == websocket.BinaryMessage {
				require.Equal(t, rb.EncodeFrame(21, []byte{0xff, 0xd8, 0xff, 0xd9}), raw)
				require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: 21}))
				continue
			}
			for _, secret := range []string{"private-", "oauth_callback", "refresh_token", "proxy_url", "password", "code=", "#secret", "\"code\""} {
				require.NotContains(t, string(raw), secret)
			}
			var event rb.ServerMessage
			require.NoError(t, json.Unmarshal(raw, &event))
			events = append(events, event.Type)
			if event.Type == "meta" {
				require.Equal(t, "https://auth.openai.com/log-in", event.URL)
				require.Contains(t, string(raw), `"proxy_mode":"direct"`)
			}
			if event.Type == "pong" {
				break
			}
		}
		if attempt == 0 {
			require.Equal(t, []string{"meta", "status", "oauth_authorized", "pong"}, events)
		} else {
			require.Equal(t, []string{"oauth_authorized", "pong"}, events)
		}
		_ = ws.Close()
	}
	require.Equal(t, int32(1), issuer.exchanged.Load())
	rest("POST", "/claim")
	require.Equal(t, "private-refresh", recorder.created.Credentials["refresh_token"])
	var record service.RemoteBrowserSessionRecord
	raw, err := rd.Get("openai:remote_browser:session:" + result.Data.ID)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(raw), &record))
	require.Equal(t, int64(42), record.AccountID)
	// Only the explicit worker termination signal invalidates the session.
	ws, _, err := dial.DialContext(ctx, endpoint, http.Header{"Origin": {app.URL}})
	require.NoError(t, err)
	defer ws.Close()
	require.NoError(t, ws.SetReadDeadline(time.Now().Add(3*time.Second)))
	var event rb.ServerMessage
	require.NoError(t, ws.ReadJSON(&event))
	require.Equal(t, "oauth_authorized", event.Type)
	require.NoError(t, ws.ReadJSON(&event))
	require.Equal(t, "closed", event.Status)
	require.Eventually(t, func() bool { return !rd.Exists("openai:remote_browser:session:" + result.Data.ID) }, 2*time.Second, 10*time.Millisecond)
}
