package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

var (
	errBrowserUnavailable = infraerrors.ServiceUnavailable("REMOTE_BROWSER_UNAVAILABLE", "Remote browser unavailable")
	errBrowserSession     = infraerrors.NotFound("REMOTE_BROWSER_SESSION", "Remote browser session not found or expired")
	errBrowserBusy        = infraerrors.New(http.StatusTooManyRequests, "REMOTE_BROWSER_BUSY", "Remote browser session limit reached")
	errBrowserTransition  = infraerrors.Conflict("REMOTE_BROWSER_STATE", "Remote browser session cannot be used for this authorization")
)

type RemoteBrowserStatus struct {
	Enabled           bool `json:"enabled"`
	Available         bool `json:"available"`
	ActiveSessions    int  `json:"active_sessions"`
	MaxSessions       int  `json:"max_sessions"`
	ChainGraceSeconds int  `json:"chain_grace_seconds"`
}

// The Redis record contains no authorization URL, callback state, token or
// proxy credentials. OAuth secrets live exclusively in the sealed SIWC store.
type RemoteBrowserSessionRecord struct {
	ID             string      `json:"id"`
	WorkerID       string      `json:"worker_id"`
	AdminUserID    int64       `json:"admin_user_id"`
	OAuthSessionID string      `json:"oauth_session_id"`
	AccountID      int64       `json:"account_id"`
	ProxyID        *int64      `json:"proxy_id,omitempty"`
	ProxyURLHash   string      `json:"proxy_url_hash"`
	ProxyMode      string      `json:"proxy_mode"`
	ProxyLabel     string      `json:"proxy_label"`
	Codex          bool        `json:"codex"`
	State          string      `json:"state"`
	CreatedAt      int64       `json:"created_at"`
	ExpiresAt      int64       `json:"expires_at"`
	ChainExpiresAt int64       `json:"chain_expires_at,omitempty"`
	Viewport       rb.Viewport `json:"viewport"`
}

// RemoteBrowserResult is the only session data returned by the public REST API.
type RemoteBrowserResult struct {
	ID         string      `json:"rb_session_id"`
	ProxyMode  string      `json:"proxy_mode"`
	ProxyLabel string      `json:"proxy_label"`
	ExpiresAt  int64       `json:"expires_at"`
	WSPath     string      `json:"ws_path"`
	Viewport   rb.Viewport `json:"viewport"`
}

func (r RemoteBrowserSessionRecord) result() *RemoteBrowserResult {
	return &RemoteBrowserResult{ID: r.ID, ProxyMode: r.ProxyMode, ProxyLabel: r.ProxyLabel, ExpiresAt: r.ExpiresAt,
		WSPath: "/api/v1/admin/openai/remote-browser/sessions/" + r.ID + "/ws", Viewport: r.Viewport}
}

type RemoteBrowserService struct {
	cfg       config.OpenAIRemoteBrowserConfig
	oauth     *OpenAIOAuthService
	proxies   ProxyRepository
	latencies ProxyLatencyCache
	redis     *redis.Client
	audit     *AuditLogService
	client    *http.Client
	healthMu  sync.Mutex
	health    RemoteBrowserStatus
	checkedAt time.Time
	mu        sync.Mutex
	timers    map[string]*time.Timer
	stopped   bool
}

func ProvideRemoteBrowserService(cfg *config.Config, oauth *OpenAIOAuthService, proxies ProxyRepository, latencies ProxyLatencyCache, rdb *redis.Client, audit *AuditLogService) *RemoteBrowserService {
	c := cfg.OpenAI.RemoteBrowser
	timeout := time.Duration(c.DialTimeoutSeconds) * time.Second
	// This private connection must not use HTTP_PROXY or follow redirects:
	// either would risk forwarding credentials outside the configured worker.
	client := &http.Client{
		Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: timeout}).DialContext,
			TLSHandshakeTimeout: timeout, IdleConnTimeout: 30 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       timeout + 5*time.Second,
	}
	return &RemoteBrowserService{cfg: c, oauth: oauth, proxies: proxies, latencies: latencies, redis: rdb, audit: audit, client: client, timers: make(map[string]*time.Timer)}
}

func (s *RemoteBrowserService) call(ctx context.Context, method, path string, in, out any) error {
	if !s.cfg.Enabled {
		return errBrowserUnavailable
	}
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return errBrowserUnavailable
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.Endpoint+path, body)
	if err != nil {
		return errBrowserUnavailable
	}
	req.Header.Set(rb.SecretHeader, s.cfg.SharedSecret)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return errBrowserUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		if out != nil && json.NewDecoder(io.LimitReader(resp.Body, rb.MaxInputBytes)).Decode(out) != nil {
			return errBrowserUnavailable
		}
		return nil
	case http.StatusNotFound:
		return errBrowserSession
	case http.StatusTooManyRequests:
		return errBrowserBusy
	default:
		return errBrowserUnavailable
	}
}

func (s *RemoteBrowserService) GetStatus(ctx context.Context) RemoteBrowserStatus {
	if !s.cfg.Enabled {
		return RemoteBrowserStatus{}
	}
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if time.Since(s.checkedAt) < 5*time.Second {
		return s.health
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	status := RemoteBrowserStatus{Enabled: true, MaxSessions: s.cfg.MaxSessions, ChainGraceSeconds: s.cfg.ChainGraceSeconds}
	var health rb.HealthResponse
	if s.call(ctx, http.MethodGet, "/healthz", nil, &health) == nil && health.MaxSessions > 0 {
		status.Available = true
		status.ActiveSessions = health.ActiveSessions
		status.MaxSessions = min(status.MaxSessions, health.MaxSessions)
	}
	s.health, s.checkedAt = status, time.Now()
	return status
}

func proxyHash(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) }

func (s *RemoteBrowserService) checkedProxy(ctx context.Context, session *openai.OAuthSession) (*Proxy, error) {
	// The administrator may have edited the account after creating the link.
	// Refuse a stale binding before sending even the first browser request.
	if session.AccountID > 0 {
		current, err := s.oauth.refresh.accountRepo.GetByID(ctx, session.AccountID)
		if err != nil {
			return nil, errSIWCChanged
		}
		if session.Codex {
			err = validateCodexBinding(session, current)
		} else {
			err = validateSIWCReauthBinding(session, current)
		}
		if err != nil {
			return nil, err
		}
	}
	if session.ProxyID == nil {
		if session.ProxyURL != "" {
			return nil, errSIWCChanged
		}
		return nil, nil
	}
	p, err := s.proxies.GetByID(ctx, *session.ProxyID)
	if err != nil || p == nil || p.ID != *session.ProxyID || !p.IsActive() || p.IsExpired(time.Now()) || p.URL() != session.ProxyURL {
		return nil, errSIWCChanged
	}
	if _, u, err := proxyurl.Parse(p.URL()); err != nil || u == nil {
		return nil, errSIWCChanged
	}
	return p, nil
}

func (s *RemoteBrowserService) describeProxy(ctx context.Context, p *Proxy) (string, rb.Geography) {
	if p == nil {
		return "", rb.Geo("")
	}
	protocol := strings.ToLower(p.Protocol)
	if protocol == "socks5" {
		protocol = "socks5h"
	}
	label := strings.TrimSpace(p.Name)
	if label == "" || strings.ContainsAny(label, "@\r\n") || strings.Contains(label, "://") ||
		p.Password != "" && strings.Contains(label, p.Password) || p.Username != "" && strings.Contains(label, p.Username) {
		label = fmt.Sprintf("Proxy #%d", p.ID)
	}
	country := ""
	if s.latencies != nil {
		cache, err := s.latencies.GetProxyLatencies(ctx, []int64{p.ID})
		if info := cache[p.ID]; err == nil && info != nil && info.Success {
			cc := strings.ToUpper(strings.TrimSpace(info.CountryCode))
			if len(cc) == 2 && cc[0] >= 'A' && cc[0] <= 'Z' && cc[1] >= 'A' && cc[1] <= 'Z' {
				country = cc
				protocol += " · " + cc
			}
			if addr, err := netip.ParseAddr(info.IPAddress); err == nil && addr.Zone() == "" {
				protocol += " · " + addr.String()
			}
		}
	}
	return label + " (" + protocol + ")", rb.Geo(country)
}

func (s *RemoteBrowserService) StartSession(ctx context.Context, adminID int64, oauthID string, viewport rb.Viewport) (*RemoteBrowserResult, error) {
	if !s.cfg.Enabled {
		return nil, errBrowserUnavailable
	}
	session, err := s.oauth.PeekPendingSession(ctx, oauthID)
	if err != nil {
		return nil, err
	}
	if adminID <= 0 || session.AdminUserID != adminID {
		return nil, errBrowserSession
	}
	proxy, err := s.checkedProxy(ctx, session)
	if err != nil {
		return nil, err
	}
	label, geo := s.describeProxy(ctx, proxy)
	if viewport.Width == 0 || viewport.Height == 0 {
		viewport = rb.Viewport{Width: s.cfg.ViewportWidth, Height: s.cfg.ViewportHeight}
	}
	now := time.Now()
	rec := RemoteBrowserSessionRecord{
		ID: openai.GenerateState(), WorkerID: "default", AdminUserID: adminID, OAuthSessionID: oauthID, AccountID: session.AccountID,
		ProxyID: session.ProxyID, ProxyURLHash: proxyHash(session.ProxyURL), ProxyMode: "direct", ProxyLabel: label,
		Codex: session.Codex, State: "starting", CreatedAt: now.Unix(), Viewport: viewport.Clamp(),
		ExpiresAt: min(now.Unix()+int64(s.cfg.MaxSessionDurationSeconds), session.CreatedAt.Add(openai.SessionTTL).Unix()),
	}
	if proxy != nil {
		rec.ProxyMode = "proxy"
		if proxy.ExpiresAt != nil {
			rec.ExpiresAt = min(rec.ExpiresAt, proxy.ExpiresAt.Unix())
		}
	}
	if rec.ExpiresAt <= now.Unix() {
		return nil, errBrowserSession
	}
	if err := s.reserve(ctx, &rec); err != nil {
		return nil, err
	}
	created := false
	defer func() {
		if !created {
			s.discard(rec)
		}
	}()
	var result rb.CreateSessionResponse
	err = s.call(ctx, http.MethodPost, rb.SessionsPath, rb.CreateSessionRequest{
		ID: rec.ID, AuthURL: session.AuthURL, RedirectURI: session.RedirectURI, State: session.State, ProxyURL: session.ProxyURL,
		Timezone: geo.Timezone, Locale: geo.Locale, AcceptLanguage: geo.AcceptLanguage,
		Viewport: rec.Viewport, Codex: session.Codex, ExpiresAt: rec.ExpiresAt,
	}, &result)
	if err != nil {
		return nil, err
	}
	if result.ID != rec.ID || result.ExpiresAt <= time.Now().Unix() {
		return nil, errBrowserUnavailable
	}
	prev := rec
	rec.State = "active"
	rec.ExpiresAt = min(rec.ExpiresAt, result.ExpiresAt)
	if err = s.replace(ctx, prev, rec); err != nil {
		return nil, err
	}
	if !s.schedule(rec, rec.ExpiresAt) {
		return nil, errBrowserUnavailable
	}
	created = true
	s.recordAudit(rec, "start")
	return rec.result(), nil
}

func (s *RemoteBrowserService) recordAudit(r RemoteBrowserSessionRecord, action string) {
	if s.audit == nil {
		return
	}
	s.audit.Record(&AuditLog{CreatedAt: time.Now().UTC(), ActorUserID: &r.AdminUserID, ActorRole: RoleAdmin,
		AuthMethod: AuditAuthMethodJWT, Action: "admin.openai.remote_browser." + action, StatusCode: 200,
		Extra: map[string]any{"account_id": r.AccountID, "proxy_id": r.ProxyID, "proxy_mode": r.ProxyMode, "codex": r.Codex}})
}

// OpenSocket checks ownership before attempting any worker connection. The
// worker atomically replaces an older attachment, including on another API node.
func (s *RemoteBrowserService) OpenSocket(ctx context.Context, adminID int64, id string) (*websocket.Conn, *RemoteBrowserSessionRecord, error) {
	rec, err := s.owned(ctx, adminID, id)
	if err != nil {
		return nil, nil, err
	}
	if rec.State == "starting" {
		return nil, nil, errBrowserTransition
	}
	dialer := websocket.Dialer{HandshakeTimeout: time.Duration(s.cfg.DialTimeoutSeconds) * time.Second}
	endpoint := "ws" + strings.TrimPrefix(s.cfg.Endpoint, "http") + rb.SessionsPath + "/" + rec.ID + "/ws"
	ws, resp, err := dialer.DialContext(ctx, endpoint, http.Header{rb.SecretHeader: []string{s.cfg.SharedSecret}})
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusNotFound {
				_ = s.release(ctx, *rec, true)
				return nil, nil, errBrowserSession
			}
		}
		return nil, nil, errBrowserUnavailable
	}
	return ws, rec, nil
}

// The callback state is validated against this exact pending authorization
// before the existing issuer verification and single-use Redis transition.
func (s *RemoteBrowserService) HandleCallbackFromSidecar(ctx context.Context, id string, input OpenAIExchangeCodeInput) (*RemoteBrowserSessionRecord, error) {
	rec, err := s.read(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec.State != "active" {
		return nil, errBrowserTransition
	}
	session, err := s.oauth.PeekPendingSession(ctx, rec.OAuthSessionID)
	if err != nil {
		return nil, err
	}
	if session.AdminUserID != rec.AdminUserID || session.Codex != rec.Codex || session.AccountID != rec.AccountID ||
		!sameProxyID(rec.ProxyID, session.ProxyID) || rec.ProxyURLHash != proxyHash(session.ProxyURL) ||
		input.State == "" || subtle.ConstantTimeCompare([]byte(session.State), []byte(input.State)) != 1 {
		return nil, errBrowserTransition
	}
	// Do not lose an already submitted one-time grant when the UI reconnects.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 55*time.Second)
	defer cancel()
	prev := *rec
	rec.State = "exchanging"
	if err = s.replace(ctx, prev, *rec); err != nil {
		return nil, err
	}
	if err = s.oauth.CompleteLoopback(ctx, input); err != nil {
		s.discard(*rec)
		return nil, err
	}
	nextState := "authorized"
	now := time.Now().Unix()
	deadline := min(now+5, rec.ExpiresAt)
	if !rec.Codex && s.call(ctx, http.MethodPost, rb.SessionsPath+"/"+id+"/await-chain", nil, nil) == nil {
		nextState = "awaiting_chain"
		deadline = min(time.Now().Unix()+int64(s.cfg.ChainGraceSeconds), rec.ExpiresAt)
	}
	// A concurrent account creation can already have bound the new account ID.
	for range 2 {
		rec, err = s.read(ctx, id)
		if err != nil {
			return nil, err
		}
		if rec.State != "exchanging" {
			return nil, errBrowserTransition
		}
		prev = *rec
		rec.State = nextState
		if nextState == "awaiting_chain" {
			rec.ChainExpiresAt = deadline
		}
		if err = s.replace(ctx, prev, *rec); !errors.Is(err, errBrowserTransition) {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	s.schedule(*rec, deadline)
	s.recordAudit(*rec, "authorized")
	return rec, nil
}

// BindCreatedAccount is called only after the server successfully persists the
// SIWC account. A client-supplied account ID must never unlock cookie reuse.
func (s *RemoteBrowserService) BindCreatedAccount(ctx context.Context, adminID int64, oauthID string, accountID int64) {
	if s == nil || !s.cfg.Enabled || adminID <= 0 || accountID <= 0 {
		return
	}
	id, err := s.redis.Get(ctx, browserOwnerKey(adminID)).Result()
	if err != nil {
		return
	}
	for range 2 {
		rec, err := s.owned(ctx, adminID, id)
		if err != nil || rec.OAuthSessionID != oauthID || rec.Codex || rec.AccountID != 0 ||
			(rec.State != "awaiting_chain" && rec.State != "exchanging") {
			return
		}
		prev := *rec
		rec.AccountID = accountID
		if !errors.Is(s.replace(ctx, prev, *rec), errBrowserTransition) {
			return
		}
	}
}

func (s *RemoteBrowserService) AttachCodexSession(ctx context.Context, adminID int64, id, oauthID string) (*RemoteBrowserResult, error) {
	rec, err := s.owned(ctx, adminID, id)
	if err != nil {
		return nil, err
	}
	if rec.State != "awaiting_chain" || rec.ChainExpiresAt <= time.Now().Unix() || rec.AccountID <= 0 || rec.Codex {
		return nil, errBrowserTransition
	}
	session, err := s.oauth.PeekPendingSession(ctx, oauthID)
	if err != nil {
		return nil, err
	}
	if !session.Codex || session.AdminUserID != adminID || session.AccountID != rec.AccountID ||
		!sameProxyID(session.ProxyID, rec.ProxyID) || proxyHash(session.ProxyURL) != rec.ProxyURLHash {
		return nil, errBrowserTransition
	}
	if _, err = s.checkedProxy(ctx, session); err != nil {
		return nil, err
	}
	// Publish the new binding before navigation. A remembered grant can
	// redirect immediately, even before the worker's HTTP response arrives.
	prev := *rec
	rec.Codex, rec.OAuthSessionID, rec.State, rec.ChainExpiresAt = true, oauthID, "active", 0
	if prev.ChainExpiresAt <= time.Now().Unix() {
		return nil, errBrowserTransition
	}
	if err = s.replace(ctx, prev, *rec); err != nil {
		return nil, err
	}
	s.schedule(*rec, rec.ExpiresAt)
	err = s.call(ctx, http.MethodPost, rb.SessionsPath+"/"+id+"/navigate-oauth", rb.NavigateOAuthRequest{
		AuthURL: session.AuthURL, RedirectURI: session.RedirectURI, State: session.State,
	}, nil)
	if err != nil {
		s.discard(*rec)
		return nil, err
	}
	s.recordAudit(*rec, "attach")
	return rec.result(), nil
}

// WaitForBrowserExchange lets a reconnecting controller observe the result
// without attempting a second token exchange for the same callback.
func (s *RemoteBrowserService) WaitForBrowserExchange(ctx context.Context, adminID int64, id string) (*RemoteBrowserSessionRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		record, err := s.owned(ctx, adminID, id)
		if err != nil {
			return nil, err
		}
		if record.State == "authorized" || record.State == "awaiting_chain" {
			return record, nil
		}
		if record.State != "exchanging" {
			return nil, errBrowserTransition
		}
		select {
		case <-ctx.Done():
			return nil, errBrowserUnavailable
		case <-ticker.C:
		}
	}
}
