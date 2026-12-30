//go:build linux && browser_integration

package remotebrowserd

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"image/jpeg"
	"io"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/routes"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// Exercise the real headed browser, Sidecar HTTP/CDP, admin WS, encrypted Redis
// store and the production token + OIDC clients. The test proxy has no upstream
// Internet path. Every allowed CONNECT is routed to a local TLS fixture.
func TestRemoteBrowserProxyLogin(t *testing.T) {
	// Go caches system roots for the lifetime of the process. Keep test trust
	// local even when all other packages or -count=N run in the same invocation.
	if os.Getenv("SUB2API_BROWSER_TEST_CHILD") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRemoteBrowserProxyLogin$", "-test.v", "-test.timeout=75s")
		cmd.Env = append(os.Environ(), "SUB2API_BROWSER_TEST_CHILD=1", "GIN_MODE=release")
		output, err := cmd.CombinedOutput()
		t.Logf("%s", output)
		require.NoError(t, err)
		return
	}
	dir, err := os.MkdirTemp("", "rb-login-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
	chrome, err := findExecutable("chromium", "chromium-browser", "google-chrome")
	require.NoError(t, err, "install Chromium for the browser integration test")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"auth.openai.com"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	certFile := filepath.Join(dir, "fixture.pem")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600))
	// Trust only this ephemeral fixture in the dedicated test process. No
	// machine trust store, production TLS setting or DNS override is modified.
	t.Setenv("SSL_CERT_FILE", certFile)
	t.Setenv("SSL_CERT_DIR", dir)
	pin := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	wrapper := filepath.Join(dir, "chromium-test")
	script := fmt.Sprintf("#!/bin/sh\nexec \"%s\" --ignore-certificate-errors-spki-list=%s \"$@\"\n", chrome, base64.StdEncoding.EncodeToString(pin[:]))
	require.NoError(t, os.WriteFile(wrapper, []byte(script), 0700))
	for _, scheme := range []string{"http", "https", "socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			fixture := &mockLoginIssuer{t: t}
			fixture.signer, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			require.NoError(t, err)
			proxy := fixture.accountProxy(scheme, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
			t.Logf("authenticated %s proxy, all tunnels terminate at local TLS fixture", scheme)
			runBrowserLogin(t, wrapper, proxy)
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			require.Equal(t, len(fixture.requests), fixture.tunnels)
			require.Subset(t, fixture.requests, []string{
				"GET /api/accounts/authorize", "POST /mock/login", "GET /mock/consent",
				"GET /.well-known/openid-configuration", "POST /api/accounts/oauth/token",
				"GET /.well-known/jwks.json", "GET /oauth/authorize", "POST /oauth/token",
			})
			t.Logf("authenticated tunnels to auth.openai.com:443 = %d, observed %v", fixture.tunnels, fixture.requests)
		})
	}
}

type mockLoginIssuer struct {
	t        *testing.T
	mu       sync.Mutex
	tunnels  int
	requests []string
	signer   *ecdsa.PrivateKey
	grant    url.Values
}

func (m *mockLoginIssuer) accountProxy(scheme string, serverTLS *tls.Config) *service.Proxy {
	// There is deliberately no standalone listener for the issuer. Only a
	// successfully authenticated tunnel can reach the mock authorization server.
	relay := func(c net.Conn, target string) {
		if target != "auth.openai.com:443" {
			return
		}
		conn := tls.Server(c, serverTLS)
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(12 * time.Second))
		r, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return // Chromium can close speculative sockets.
		}
		defer r.Body.Close()
		m.mu.Lock()
		m.tunnels++
		m.mu.Unlock()
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		resp := w.Result()
		defer resp.Body.Close()
		resp.Close = true
		_ = resp.Write(conn)
	}
	var addr string
	if scheme == "socks5" || scheme == "socks5h" {
		addr = authenticatedSOCKS(m.t, relay)
	} else {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !hasProxyAuth(r) {
				w.WriteHeader(407)
				return
			}
			if r.Method != "CONNECT" || r.Host != "auth.openai.com:443" {
				w.WriteHeader(403)
				return
			}
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
			relay(conn, r.Host)
		}))
		if scheme == "https" {
			server.TLS = serverTLS.Clone()
			server.StartTLS()
		} else {
			server.Start()
		}
		m.t.Cleanup(server.Close)
		addr = server.Listener.Addr().String()
	}
	host, port, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(port)
	return &service.Proxy{ID: 17, Protocol: scheme, Host: host, Port: n, Username: mockProxyUser, Password: mockProxyPassword, Name: "Test exit", Status: service.StatusActive}
}

func (m *mockLoginIssuer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Host != "auth.openai.com" || r.Header.Get("Proxy-Authorization") != "" || r.Header.Get(rb.SecretHeader) != "" {
		m.t.Error("wrong login host or leaked credentials")
		w.WriteHeader(403)
		return
	}
	m.requests = append(m.requests, r.Method+" "+r.URL.Path)

	redirect := func(clientID string) {
		q := url.Values{"state": {m.grant.Get("state")}, "code": {"mock-code"}, "client_id": {clientID}, "iss": {openai.SIWCIssuer}}
		http.Redirect(w, r, m.grant.Get("redirect_uri")+"?"+q.Encode(), 302)
	}
	switch r.URL.Path {
	case "/api/accounts/authorize":
		if !strings.HasPrefix(r.Header.Get("Accept-Language"), "ja-JP") {
			m.t.Error("login request did not use the selected proxy locale")
		}
		m.grant = r.URL.Query()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<input id="otp" autocomplete="off"><script>
		const box=document.querySelector('input'); box.focus();
		box.oninput=async()=>{const res=await fetch('/mock/login',{method:'POST',body:box.value+'|'+Intl.DateTimeFormat().resolvedOptions().timeZone}); if(res.ok)location.replace('/mock/consent')};
		document.title='Fixture ready'; history.replaceState(null, '', '/mock/ready');</script>`)
	case "/mock/login":
		val, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || string(val) != "测试-123456|Asia/Tokyo" {
			m.t.Error("incorrect IME text or browser timezone")
			w.WriteHeader(400)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "mock-session", Value: "authenticated", Path: "/", HttpOnly: true, Secure: true})
		w.WriteHeader(204)
	case "/mock/consent", "/oauth/authorize":
		cookie, err := r.Cookie("mock-session")
		if err != nil || cookie.Value != "authenticated" {
			m.t.Error("missing authenticated browser cookie")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/oauth/authorize" {
			m.grant = r.URL.Query()
			redirect(openai.CodexClientID)
		} else {
			redirect("fixture-client")
		}
	case "/.well-known/openid-configuration":
		_ = json.NewEncoder(w).Encode(openai.SIWCMetadata{Issuer: openai.SIWCIssuer, TokenEndpoint: openai.SIWCIssuer + "/api/accounts/oauth/token", JWKSURI: openai.SIWCIssuer + "/.well-known/jwks.json"})
	case "/.well-known/jwks.json":
		pub, _ := m.signer.PublicKey.Bytes()
		enc := base64.RawURLEncoding.EncodeToString
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "EC", "kid": "test", "crv": "P-256", "x": enc(pub[1:33]), "y": enc(pub[33:])}}})
	case "/api/accounts/oauth/token", "/oauth/token":
		if r.FormValue("code") != "mock-code" || openai.GenerateCodeChallenge(r.FormValue("code_verifier")) != m.grant.Get("code_challenge") || r.FormValue("redirect_uri") != m.grant.Get("redirect_uri") {
			m.t.Error("unexpected PKCE grant")
			w.WriteHeader(400)
			return
		}
		token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": openai.SIWCIssuer, "aud": r.FormValue("client_id"), "sub": "fixture-user",
			"nonce": m.grant.Get("nonce"), "exp": time.Now().Add(time.Hour).Unix(), "email": "test@example.invalid", "email_verified": true,
			"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "workspace"}})
		token.Header["kid"] = "test"
		signed, err := token.SignedString(m.signer)
		if err != nil {
			m.t.Error(err)
			w.WriteHeader(500)
			return
		}
		scope := openai.SIWCScopes
		_ = json.NewEncoder(w).Encode(openai.TokenResponse{IDToken: signed, AccessToken: "fixture-access", RefreshToken: "fixture-refresh", ExpiresIn: 3600, Scope: &scope})
	default:
		w.WriteHeader(404)
	}
}

type browserSettings struct{ service.SettingRepository }
type browserFixtures struct {
	service.AccountRepository
	mu      sync.Mutex
	account service.Account
}

type browserAdmin struct {
	service.AdminService
	repo *browserFixtures
}

func (a *browserAdmin) CreateAccount(ctx context.Context, in *service.CreateAccountInput) (*service.Account, error) {
	a.repo.mu.Lock()
	a.repo.account = service.Account{ID: 11, Name: in.Name, ProxyID: in.ProxyID, Credentials: in.Credentials, Platform: in.Platform, Type: in.Type, Status: service.StatusActive}
	a.repo.mu.Unlock()
	return a.repo.GetByID(ctx, 11)
}

type browserUsers struct{ service.UserRepository }

func (browserUsers) GetUserAvatar(context.Context, int64) (*service.UserAvatar, error) {
	return nil, nil
}

func (browserUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	if id != 42 {
		return nil, service.ErrUserNotFound
	}
	return &service.User{ID: 42, Role: service.RoleAdmin, Email: "admin@example.invalid", Status: service.StatusActive}, nil
}

type browserProxies struct {
	service.ProxyRepository
	service.ProxyLatencyCache
	proxy *service.Proxy
}

func (p browserProxies) GetProxyLatencies(context.Context, []int64) (map[int64]*service.ProxyLatencyInfo, error) {
	return map[int64]*service.ProxyLatencyInfo{p.proxy.ID: {CountryCode: "JP", Success: true}}, nil
}

func (p browserProxies) GetByID(context.Context, int64) (*service.Proxy, error) { return p.proxy, nil }
func (f *browserSettings) GetValue(context.Context, string) (string, error) {
	return "urn:uuid:80ecfd55-c6c8-4d36-921b-d07bc6278bcc", nil
}
func (f *browserSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (f *browserFixtures) GetByID(context.Context, int64) (*service.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.account
	a.Credentials = maps.Clone(a.Credentials)
	return &a, nil
}
func (f *browserFixtures) ApplyOpenAISIWCCredentials(context.Context, int64, int64, map[string]any, map[string]any) (bool, error) {
	panic("unexpected credential mutation")
}
func (f *browserFixtures) UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged(context.Context, int64, map[string]any, *int64, map[string]any, string) (bool, error) {
	panic("unexpected credential mutation")
}
func (f *browserFixtures) SetOpenAIOAuthErrorIfCredentialsUnchanged(context.Context, int64, map[string]any, *int64, string) (bool, error) {
	panic("unexpected credential mutation")
}
func (f *browserFixtures) UpdateCodexBinding(_ context.Context, _ *service.Account, patch map[string]any, _ bool) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.Copy(f.account.Credentials, patch)
	return true, nil
}
func (f *browserFixtures) SaveCodexPlan(context.Context, int64, int64, map[string]any) (bool, error) {
	panic("unexpected quota update")
}

func runBrowserLogin(t *testing.T, wrapper string, proxy *service.Proxy) {
	t.Helper()
	ctx := t.Context()
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("loopback callback left Chromium")
		w.WriteHeader(403)
	}))
	defer trap.Close()
	cfg := &config.Config{JWT: config.JWTConfig{Secret: openai.GenerateState(), ExpireHour: 1}}
	cfg.OpenAI.SIWC.LocalCallbackPort = trap.Listener.Addr().(*net.TCPAddr).Port
	cfg.OpenAI.RemoteBrowser = config.DefaultOpenAIRemoteBrowserConfig()
	conf := &cfg.OpenAI.RemoteBrowser
	conf.Enabled = true
	conf.SharedSecret = strings.Repeat("q", 32)
	manager, err := NewSessionManager(ctx, *conf, LauncherConfig{Chromium: wrapper})
	require.NoError(t, err)
	defer manager.Close()
	worker := httptest.NewServer(manager.Handler())
	defer worker.Close()
	conf.Endpoint = worker.URL
	rd := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer rd.Close()
	store, err := openai.NewSessionStore(rd, strings.Repeat("k", 32))
	require.NoError(t, err)
	f := new(browserFixtures)
	proxies := browserProxies{proxy: proxy}
	refresh := service.NewOAuthRefreshAPI(f, nil, proxies, repository.NewOpenAIOAuthClient(), cfg)
	oauth := service.ProvideOpenAIOAuthService(refresh, service.NewSettingService(new(browserSettings), cfg), cfg, store)
	browsers := service.ProvideRemoteBrowserService(cfg, oauth, proxies, proxies, rd, nil)
	defer browsers.Shutdown(context.Background())
	users := browserUsers{}
	user, err := users.GetByID(ctx, 42)
	require.NoError(t, err)
	auth := service.NewAuthService(nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	token, err := auth.GenerateToken(ctx, user)
	require.NoError(t, err)
	router := gin.New()
	pass := func(c *gin.Context) { c.Next() }
	handlers := &handler.Handlers{Admin: &handler.AdminHandlers{
		OpenAIOAuth:   admin.NewOpenAIOAuthHandler(oauth, &browserAdmin{repo: f}, refresh, browsers),
		RemoteBrowser: admin.NewRemoteBrowserHandler(browsers),
	}}
	routes.RegisterAdminRoutes(router.Group("/api/v1"), handlers,
		middleware.NewAdminAuthMiddleware(auth, service.NewUserService(users, nil, nil, nil), nil, nil),
		middleware.AuditLogMiddleware(pass), middleware.StepUpAuthMiddleware(pass), nil, nil)
	request := func(method, path string, body any, out any) {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/api/v1/admin/openai/"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, path)
		for _, secret := range []string{proxy.Password, "fixture-access", "fixture-refresh", "mock-code", "proxy_url"} {
			require.NotContains(t, res.Body.String(), secret)
		}
		if out != nil {
			var envelope struct {
				Data json.RawMessage `json:"data"`
			}
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &envelope))
			require.NoError(t, json.Unmarshal(envelope.Data, out))
		}
	}
	var login service.OpenAIAuthURLResult
	request("POST", "generate-auth-url", gin.H{"proxy_id": proxy.ID}, &login)
	require.True(t, login.RemoteBrowserEnabled)
	const sessions = "remote-browser/sessions"
	var result service.RemoteBrowserResult
	request("POST", sessions, gin.H{"session_id": login.SessionID}, &result)
	require.Equal(t, "proxy", result.ProxyMode)
	api := httptest.NewUnstartedServer(router)
	dial := websocket.Dialer{Subprotocols: []string{"sub2api-admin", "jwt." + token}}
	headers := http.Header{}
	if proxy.Protocol == "http" {
		api.Start()
		headers.Set("Origin", api.URL)
	} else {
		api.StartTLS()
		dial.TLSClientConfig = api.Client().Transport.(*http.Transport).TLSClientConfig
		headers.Set("Origin", "https://admin.example.invalid")
		headers.Set("X-Forwarded-Host", "admin.example.invalid")
	}
	defer api.Close()
	ws, _, err := dial.DialContext(ctx, "ws"+strings.TrimPrefix(api.URL, "http")+result.WSPath, headers)
	require.NoError(t, err)
	defer ws.Close()
	require.Equal(t, "sub2api-admin", ws.Subprotocol())
	waitForLogin(t, ws, false)
	request("POST", "create-from-oauth", gin.H{"session_id": login.SessionID, "proxy_id": proxy.ID}, nil)
	stored, err := f.GetByID(ctx, 11)
	require.NoError(t, err)
	require.Equal(t, "fixture-access", stored.GetCredential("access_token"))
	var codex service.OpenAIAuthURLResult
	request("POST", "accounts/11/codex/start", gin.H{}, &codex)
	var attached service.RemoteBrowserResult
	request("POST", sessions+"/"+result.ID+"/attach-oauth", gin.H{"codex_session_id": codex.SessionID}, &attached)
	require.Equal(t, result.ID, attached.ID)
	waitForLogin(t, ws, true)
	request("POST", "accounts/11/codex/complete", gin.H{"session_id": codex.SessionID}, nil)
	account, err := f.GetByID(ctx, 11)
	require.NoError(t, err)
	require.Equal(t, "ready", account.GetCredential("codex_state"))
	request("DELETE", sessions+"/"+result.ID, nil, nil)
	require.Nil(t, manager.lookup(result.ID))
	profiles, err := filepath.Glob(filepath.Join(os.TempDir(), "sub2api-remote-browserd-*", "sub2api-rb-*"))
	require.NoError(t, err)
	require.Empty(t, profiles)
}

func waitForLogin(t *testing.T, ws *websocket.Conn, codex bool) {
	t.Helper()
	require.NoError(t, ws.SetReadDeadline(time.Now().Add(15*time.Second)))
	var frame, ready, sent bool
	for {
		kind, data, err := ws.ReadMessage()
		require.NoError(t, err, "codex=%t, received frame=%t, page ready=%t, sent input=%t", codex, frame, ready, sent)
		if kind == websocket.BinaryMessage {
			require.Greater(t, len(data), 5)
			require.Equal(t, rb.FrameJPEG, data[0])
			_, err := jpeg.DecodeConfig(bytes.NewReader(data[5:]))
			require.NoError(t, err)
			frame = true
			require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: binary.BigEndian.Uint32(data[1:5])}))
		} else {
			for _, s := range []string{"mock-code", "fixture-access", "fixture-refresh", "oauth_callback", "state=", "proxy_url", "code_challenge", "nonce="} {
				require.NotContains(t, string(data), s)
			}
			var ev struct {
				Type, Title, URL string
				Codex            bool
				Chain            int64 `json:"chain_expires_at"`
			}
			require.NoError(t, json.Unmarshal(data, &ev))

			switch ev.Type {
			case "oauth_authorized":
				require.Equal(t, codex, ev.Codex)
				if !codex {
					require.True(t, sent)
					require.InDelta(t, time.Now().Unix()+60, ev.Chain, 2)
				}
				return
			case "oauth_failed":
				t.Fatal("mock issuer verification failed")
			case "meta":
				ready = ready || ev.Title == "Fixture ready" || ev.URL == "https://auth.openai.com/mock/ready"
			}
		}
		if !codex && frame && ready && !sent {
			require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "insert_text", Text: "测试-123456"}))
			sent = true
		}
	}
}
