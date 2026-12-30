package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type browserProxyRepo struct {
	ProxyRepository
	ProxyLatencyCache
	proxy Proxy
}

func (p *browserProxyRepo) GetByID(_ context.Context, id int64) (*Proxy, error) {
	if id != p.proxy.ID {
		return nil, ErrProxyNotFound
	}
	return &p.proxy, nil
}
func (p *browserProxyRepo) GetProxyLatencies(_ context.Context, _ []int64) (map[int64]*ProxyLatencyInfo, error) {
	return map[int64]*ProxyLatencyInfo{p.proxy.ID: {Success: true, IPAddress: "203.0.113.3", CountryCode: "JP"}}, nil
}

type browserTest struct {
	*siwcFixture
	s                    *RemoteBrowserService
	ctx                  context.Context
	proxy                *Proxy
	rd                   *miniredis.Miniredis
	started              chan rb.CreateSessionRequest
	navigated            chan rb.NavigateOAuthRequest
	missing, unavailable atomic.Bool
	probes, closed       atomic.Int32
}

func browserSetup(t *testing.T) *browserTest {
	t.Helper()
	f := &browserTest{siwcFixture: newSIWCTest(t), ctx: openai.WithSessionAdmin(t.Context(), 42),
		rd: miniredis.RunT(t), started: make(chan rb.CreateSessionRequest, 16), navigated: make(chan rb.NavigateOAuthRequest, 16)}
	proxies := &browserProxyRepo{proxy: Proxy{ID: 9, Name: "Tokyo", Protocol: "socks5", Host: "fixture.invalid", Port: 1080, Username: "username", Password: "password-secret", Status: StatusActive}}
	f.proxy = &proxies.proxy
	f.refresh.proxyRepo = proxies
	f.refresh.accountRepo = dualRepo{f.repo}
	f.repo.account.Credentials["email_verified"] = true
	f.refresh.client = &dualClient{siwcTestClient: f.client, email: "account@example.invalid", workspace: "one"}
	cfg := &config.Config{}
	cfg.OpenAI.RemoteBrowser = config.DefaultOpenAIRemoteBrowserConfig()
	cfg.OpenAI.RemoteBrowser.Enabled = true
	cfg.OpenAI.RemoteBrowser.SharedSecret = strings.Repeat("q", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(rb.SecretHeader) != cfg.OpenAI.RemoteBrowser.SharedSecret {
			t.Error("missing secret")
			w.WriteHeader(401)
			return
		}
		if f.unavailable.Load() {
			w.WriteHeader(503)
			return
		}
		switch {
		case r.URL.Path == "/healthz":
			f.probes.Add(1)
			_ = json.NewEncoder(w).Encode(rb.HealthResponse{MaxSessions: 3, ActiveSessions: 1})
		case r.URL.Path == rb.SessionsPath && r.Method == "POST":
			var in rb.CreateSessionRequest
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(400)
				return
			}
			f.started <- in
			_ = json.NewEncoder(w).Encode(rb.CreateSessionResponse{ID: in.ID, ExpiresAt: in.ExpiresAt})
		case strings.HasSuffix(r.URL.Path, "/navigate-oauth"):
			var in rb.NavigateOAuthRequest
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(400)
				return
			}
			f.navigated <- in
			w.WriteHeader(204)
		case strings.HasSuffix(r.URL.Path, "/await-chain"):
			w.WriteHeader(204)
		case r.Method == "DELETE":
			f.closed.Add(1)
			w.WriteHeader(204)
		case r.Method == "GET" && !f.missing.Load():
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(server.Close)
	cfg.OpenAI.RemoteBrowser.Endpoint = server.URL
	client := redis.NewClient(&redis.Options{Addr: f.rd.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	var err error
	f.oauth.sessionStore, err = openai.NewSessionStore(client, strings.Repeat("k", 32))
	require.NoError(t, err)
	f.s = ProvideRemoteBrowserService(cfg, f.oauth, proxies, proxies, client, nil)
	t.Cleanup(func() { _ = f.s.Shutdown(context.Background()) })
	return f
}

func (f *browserTest) start(t *testing.T, accountID int64) (*OpenAIAuthURLResult, *RemoteBrowserResult, rb.CreateSessionRequest) {
	t.Helper()
	if accountID != 0 {
		f.repo.account.ProxyID = &f.proxy.ID
	}
	login, err := f.oauth.GenerateAuthURL(f.ctx, &f.proxy.ID, accountID, false)
	require.NoError(t, err)
	r, err := f.s.StartSession(f.ctx, 42, login.SessionID, rb.Viewport{})
	require.NoError(t, err)
	return login, r, <-f.started
}

func TestRemoteBrowserAuthoritativeSession(t *testing.T) {
	f := browserSetup(t)
	status := f.s.GetStatus(f.ctx)
	require.True(t, status.Enabled && status.Available)
	require.Equal(t, 1, status.ActiveSessions)
	require.Equal(t, 60, status.ChainGraceSeconds)
	require.Equal(t, status, f.s.GetStatus(f.ctx))
	require.Equal(t, int32(1), f.probes.Load())
	login, browser, started := f.start(t, 0)
	require.Equal(t, login.AuthURL, started.AuthURL)
	require.Equal(t, f.proxy.URL(), started.ProxyURL)
	require.Equal(t, "Asia/Tokyo", started.Timezone)
	require.Equal(t, "ja-JP", started.Locale)
	require.Equal(t, "proxy", browser.ProxyMode)
	require.Contains(t, browser.ProxyLabel, "socks5h · JP")
	require.Equal(t, rb.Viewport{Width: 1280, Height: 800}, browser.Viewport)
	raw, err := f.rd.Get(browserKey(browser.ID))
	require.NoError(t, err)
	require.Positive(t, f.rd.TTL(browserKey(browser.ID)))
	require.LessOrEqual(t, f.rd.TTL(browserKey(browser.ID)), 10*time.Minute)
	public, err := json.Marshal(browser)
	require.NoError(t, err)
	for _, secret := range []string{started.State, started.AuthURL, started.ProxyURL, f.proxy.Password, f.proxy.Username} {
		require.NotContains(t, raw, secret)
		require.NotContains(t, string(public), secret)
	}
	_, err = f.s.StartSession(f.ctx, 43, login.SessionID, rb.Viewport{})
	require.ErrorIs(t, err, errBrowserSession)
	_, err = f.s.StartSession(f.ctx, 42, login.SessionID, rb.Viewport{})
	require.ErrorIs(t, err, errBrowserBusy)
	_, _, err = f.s.OpenSocket(f.ctx, 43, browser.ID)
	require.ErrorIs(t, err, errBrowserSession)
	require.ErrorIs(t, f.s.CloseSession(f.ctx, 43, browser.ID), errBrowserSession)
	_, err = f.s.AttachCodexSession(f.ctx, 43, browser.ID, login.SessionID)
	require.ErrorIs(t, err, errBrowserSession)
	_, err = f.s.AttachCodexSession(f.ctx, 42, browser.ID, login.SessionID)
	require.ErrorIs(t, err, errBrowserTransition)
	other, err := f.oauth.GenerateAuthURL(f.ctx, nil, 0, false)
	require.NoError(t, err)
	pending, err := f.oauth.PeekPendingSession(f.ctx, other.SessionID)
	require.NoError(t, err)
	_, err = f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, OpenAIExchangeCodeInput{State: pending.State, Code: "code", ClientID: "issued"})
	require.ErrorIs(t, err, errBrowserTransition)
	require.Zero(t, f.client.exchanges.Load())
	_, err = f.oauth.PeekPendingSession(f.ctx, other.SessionID)
	require.NoError(t, err)
	record, err := f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, OpenAIExchangeCodeInput{State: started.State, Code: "code", ClientID: "issued"})
	require.NoError(t, err)
	require.Equal(t, "awaiting_chain", record.State)
	require.InDelta(t, time.Now().Unix()+60, record.ChainExpiresAt, 2)
	require.Equal(t, int32(1), f.client.exchanges.Load())
	_, err = f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, OpenAIExchangeCodeInput{State: started.State, Code: "code", ClientID: "issued"})
	require.ErrorIs(t, err, errBrowserTransition)
	creds, _, err := f.oauth.CompleteNewAccount(f.ctx, OpenAIExchangeCodeInput{SessionID: login.SessionID}, &f.proxy.ID)
	require.NoError(t, err)
	require.Equal(t, "new-rt", creds["refresh_token"])
	f.repo.account.ProxyID = &f.proxy.ID
	codex, err := f.oauth.StartCodex(f.ctx, 1)
	require.NoError(t, err)
	_, err = f.s.AttachCodexSession(f.ctx, 42, browser.ID, codex.SessionID)
	require.ErrorIs(t, err, errBrowserTransition, "unbound browser must not accept arbitrary accounts")
	f.s.BindCreatedAccount(f.ctx, 43, login.SessionID, 1)
	f.s.BindCreatedAccount(f.ctx, 42, other.SessionID, 1)
	rec, err := f.s.read(f.ctx, browser.ID)
	require.NoError(t, err)
	require.Zero(t, rec.AccountID)
	f.s.BindCreatedAccount(f.ctx, 42, login.SessionID, 1)
	updated, err := f.s.AttachCodexSession(f.ctx, 42, browser.ID, codex.SessionID)
	require.NoError(t, err)
	require.Equal(t, browser.ID, updated.ID)
	nav := <-f.navigated
	require.Equal(t, codex.AuthURL, nav.AuthURL)
	require.Equal(t, "http://localhost:1455/auth/callback", nav.RedirectURI)
	rec, err = f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, OpenAIExchangeCodeInput{State: nav.State, Code: "code"})
	require.NoError(t, err)
	require.True(t, rec.Codex)
	require.Equal(t, "authorized", rec.State)
	require.Zero(t, rec.ChainExpiresAt)
	account, err := f.oauth.CompleteCodex(f.ctx, 1, OpenAIExchangeCodeInput{SessionID: codex.SessionID})
	require.NoError(t, err)
	require.Equal(t, "ready", account.GetCredential("codex_state"))
	require.NoError(t, f.s.CloseSession(f.ctx, 42, browser.ID))
	require.False(t, f.rd.Exists(browserKey(browser.ID)))
	require.False(t, f.rd.Exists(browserOwnerKey(42)))
	require.Equal(t, int32(1), f.closed.Load())
}

func TestRemoteBrowserAttachRequiresSameAccountProxyOwnerAndWindow(t *testing.T) {
	f := browserSetup(t)
	login, browser, started := f.start(t, 1)
	rec, err := f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, OpenAIExchangeCodeInput{State: started.State, Code: "code", ClientID: "issued"})
	require.NoError(t, err)
	_, err = f.oauth.CompleteReauth(f.ctx, 1, OpenAIExchangeCodeInput{SessionID: login.SessionID})
	require.NoError(t, err)
	codex, err := f.oauth.StartCodex(f.ctx, 1)
	require.NoError(t, err)
	original, err := f.oauth.PeekPendingSession(f.ctx, codex.SessionID)
	require.NoError(t, err)
	for name, change := range map[string]func(*openai.OAuthSession){
		"account":             func(o *openai.OAuthSession) { o.AccountID++ },
		"proxy password":      func(o *openai.OAuthSession) { o.ProxyURL += "changed" },
		"proxy ID":            func(o *openai.OAuthSession) { id := int64(8); o.ProxyID = &id },
		"not Codex":           func(o *openai.OAuthSession) { o.Codex = false },
		"other administrator": func(o *openai.OAuthSession) { o.AdminUserID++ },
	} {
		t.Run(name, func(t *testing.T) {
			in := *original
			in.State = openai.GenerateState()
			change(&in)
			sid, err := f.oauth.sessionStore.Create(f.ctx, &in)
			require.NoError(t, err)
			_, err = f.s.AttachCodexSession(f.ctx, 42, browser.ID, sid)
			require.ErrorIs(t, err, errBrowserTransition)
		})
	}
	f.proxy.Password = "rotated"
	_, err = f.s.AttachCodexSession(f.ctx, 42, browser.ID, codex.SessionID)
	require.ErrorIs(t, err, errSIWCChanged)
	f.proxy.Password = "password-secret"
	expired := *rec
	expired.ChainExpiresAt = time.Now().Unix() - 1
	require.NoError(t, f.s.replace(f.ctx, *rec, expired))
	_, err = f.s.AttachCodexSession(f.ctx, 42, browser.ID, codex.SessionID)
	require.ErrorIs(t, err, errBrowserTransition)
	require.Empty(t, f.navigated)
}

func TestRemoteBrowserFailClosedAndSlotRecovery(t *testing.T) {
	f := browserSetup(t)
	login, err := f.oauth.GenerateAuthURL(f.ctx, &f.proxy.ID, 0, false)
	require.NoError(t, err)
	start := func() error {
		_, err := f.s.StartSession(f.ctx, 42, login.SessionID, rb.Viewport{})
		return err
	}
	f.proxy.Status = StatusDisabled
	require.ErrorIs(t, start(), errSIWCChanged)
	f.proxy.Status = StatusActive
	past := time.Now().Add(-time.Hour)
	f.proxy.ExpiresAt = &past
	require.ErrorIs(t, start(), errSIWCChanged)
	f.proxy.ExpiresAt = nil
	f.proxy.Host = "changed.invalid"
	require.ErrorIs(t, start(), errSIWCChanged)
	require.Empty(t, f.started)
	f.proxy.Host = "fixture.invalid"
	f.unavailable.Store(true)
	require.False(t, f.s.GetStatus(f.ctx).Available)
	require.ErrorIs(t, start(), errBrowserUnavailable)
	require.False(t, f.rd.Exists(browserOwnerKey(42)))
	f.unavailable.Store(false)
	require.NoError(t, start())
	first := <-f.started
	f.missing.Store(true)
	require.NoError(t, start())
	require.False(t, f.rd.Exists(browserKey(first.ID)))
	second := <-f.started
	require.NoError(t, f.s.Shutdown(f.ctx))
	require.False(t, f.rd.Exists(browserKey(second.ID)))
	require.Equal(t, int32(1), f.closed.Load())
}

func TestRemoteBrowserGlobalCapacityAndDirectMode(t *testing.T) {
	f := browserSetup(t)
	f.s.cfg.MaxSessions = 2
	var wg sync.WaitGroup
	var allowed, busy atomic.Int32
	for i := range 8 {
		id := int64(i + 1)
		ctx := openai.WithSessionAdmin(t.Context(), id)
		login, err := f.oauth.GenerateAuthURL(ctx, nil, 0, false)
		require.NoError(t, err)
		wg.Go(func() {
			res, err := f.s.StartSession(ctx, id, login.SessionID, rb.Viewport{Width: 4000, Height: 500})
			switch err {
			case nil:
				if res.ProxyMode != "direct" || res.ProxyLabel != "" || res.Viewport.Width != 1600 || res.Viewport.Height != 600 {
					t.Error("invalid direct session")
				}
				allowed.Add(1)
			case errBrowserBusy:
				busy.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(2), allowed.Load())
	require.Equal(t, int32(6), busy.Load())
	require.Len(t, f.started, 2)
	f.s.cfg.Enabled = false
	require.Equal(t, RemoteBrowserStatus{}, f.s.GetStatus(f.ctx))
	f.s.cfg.Enabled = true
}

func TestRemoteBrowserRejectsAccountProxyEditBeforeNavigation(t *testing.T) {
	f := browserSetup(t)
	f.repo.account.ProxyID = &f.proxy.ID
	siwc, err := f.oauth.GenerateAuthURL(f.ctx, nil, 1, false)
	require.NoError(t, err)
	codex, err := f.oauth.StartCodex(f.ctx, 1)
	require.NoError(t, err)
	f.repo.account.ProxyID = nil
	for _, login := range []*OpenAIAuthURLResult{siwc, codex} {
		_, err = f.s.StartSession(f.ctx, 42, login.SessionID, rb.Viewport{})
		require.ErrorIs(t, err, errSIWCChanged)
	}
	require.Empty(t, f.started)
}

func TestRemoteBrowserGraceAndExchangeFailureCleanup(t *testing.T) {
	f := browserSetup(t)
	f.s.cfg.ChainGraceSeconds = 1
	login, browser, auth := f.start(t, 0)
	_, err := f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, OpenAIExchangeCodeInput{State: auth.State, Code: "code", ClientID: "issued"})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.closed.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.False(t, f.rd.Exists(browserKey(browser.ID)))
	require.False(t, f.rd.Exists(browserOwnerKey(42)))
	status, err := f.oauth.SessionStatus(f.ctx, login.SessionID)
	require.NoError(t, err)
	require.Equal(t, "authorized", status, "browser cleanup must not delete an unclaimed verified grant")
	login, browser, auth = f.start(t, 0)
	_, err = f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, OpenAIExchangeCodeInput{State: auth.State, Error: "access_denied"})
	require.Error(t, err)
	require.Equal(t, int32(2), f.closed.Load())
	require.False(t, f.rd.Exists(browserKey(browser.ID)))
	require.False(t, f.rd.Exists(browserOwnerKey(42)))
	status, err = f.oauth.SessionStatus(f.ctx, login.SessionID)
	require.NoError(t, err)
	require.Equal(t, "failed", status)
}

type waitingBrowserIssuer struct {
	OpenAIOAuthClient
	entered chan struct{}
	resume  chan struct{}
}

func (i *waitingBrowserIssuer) ExchangeCode(ctx context.Context, session *openai.OAuthSession, code, clientID string) (*openai.TokenResponse, error) {
	close(i.entered)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-i.resume:
		return i.OpenAIOAuthClient.ExchangeCode(ctx, session, code, clientID)
	}
}

func TestRemoteBrowserTakeoverDuringExchange(t *testing.T) {
	f := browserSetup(t)
	_, browser, started := f.start(t, 0)
	issuer := &waitingBrowserIssuer{OpenAIOAuthClient: f.refresh.client, entered: make(chan struct{}), resume: make(chan struct{})}
	f.refresh.client = issuer
	old, disconnect := context.WithCancel(f.ctx)
	defer disconnect()
	input := OpenAIExchangeCodeInput{State: started.State, Code: "code", ClientID: "issued"}
	finished := make(chan error, 1)
	go func() {
		_, err := f.s.HandleCallbackFromSidecar(old, browser.ID, input)
		finished <- err
	}()
	select {
	case <-issuer.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("exchange did not start")
	}
	disconnect()
	_, err := f.s.HandleCallbackFromSidecar(f.ctx, browser.ID, input)
	require.ErrorIs(t, err, errBrowserTransition)
	_, err = f.s.WaitForBrowserExchange(f.ctx, 43, browser.ID)
	require.ErrorIs(t, err, errBrowserSession)
	time.AfterFunc(25*time.Millisecond, func() { close(issuer.resume) })
	verified, err := f.s.WaitForBrowserExchange(f.ctx, 42, browser.ID)
	require.NoError(t, err)
	require.Equal(t, "awaiting_chain", verified.State)
	require.NoError(t, <-finished)
	require.Equal(t, int32(1), f.client.exchanges.Load())
}
