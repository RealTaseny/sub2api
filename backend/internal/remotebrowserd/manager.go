// Package remotebrowserd runs isolated Chromium instances for interactive OAuth.
package remotebrowserd

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/net/http/httpguts"

	"github.com/Wei-Shaw/sub2api/internal/config"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

var (
	errInvalid     = errors.New("invalid browser request")
	errCapacity    = errors.New("browser capacity reached")
	errConflict    = errors.New("invalid session transition")
	errGone        = errors.New("session unavailable")
	errUnavailable = errors.New("browser unavailable")
	sessionID      = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
	localeID       = regexp.MustCompile(`^[a-z]{2}-[A-Z]{2}$`)
)

type SessionManager struct {
	cfg     config.OpenAIRemoteBrowserConfig
	version string
	open    func(context.Context, rb.CreateSessionRequest) (*websocket.Conn, func(), error)
	unlock  func() error

	mu        sync.Mutex
	sessions  map[string]*session
	closed    bool
	closeOnce sync.Once
}

// A reservation remains in the map from before process startup through profile
// deletion. Only the session loop mutates the controller, including WS takeover.
type session struct {
	cancel context.CancelFunc
	done   chan struct{}
	ready  chan struct{}
	ops    chan operation
}

type operation struct {
	apply func(*controller) error
	reply chan error
}

func NewSessionManager(ctx context.Context, cfg config.OpenAIRemoteBrowserConfig, lc LauncherConfig) (*SessionManager, error) {
	if err := cfg.Normalize(); err != nil {
		return nil, err
	}
	if len(cfg.SharedSecret) < 32 || !httpguts.ValidHeaderFieldValue(cfg.SharedSecret) {
		return nil, errors.New("remote browser shared secret must contain at least 32 valid header bytes")
	}
	l, err := newLauncher(ctx, lc)
	if err != nil {
		return nil, err
	}
	return &SessionManager{
		cfg: cfg, version: l.version, unlock: l.unlock,
		open:     l.openBrowser(time.Duration(cfg.DialTimeoutSeconds) * time.Second),
		sessions: make(map[string]*session),
	}, nil
}

func (l *launcher) openBrowser(timeout time.Duration) func(context.Context, rb.CreateSessionRequest) (*websocket.Conn, func(), error) {
	return func(ctx context.Context, req rb.CreateSessionRequest) (*websocket.Conn, func(), error) {
		bridge, err := newProxyBridge(req.ProxyURL, timeout)
		if err != nil {
			return nil, nil, errUnavailable
		}
		browser, err := l.launch(ctx, bridge.URL(), req.Locale, req.Viewport.Width, req.Viewport.Height)
		if err != nil {
			_ = bridge.Close()
			return nil, nil, errUnavailable
		}
		release := func() {
			_ = bridge.Close()
			browser.close()
		}
		// Never route the local debugging socket through an environment proxy.
		dialer := websocket.Dialer{HandshakeTimeout: timeout}
		conn, _, err := dialer.DialContext(ctx, browser.endpoint, nil)
		if err != nil {
			release()
			return nil, nil, errUnavailable
		}
		return conn, release, nil
	}
}

func validOAuth(req rb.NavigateOAuthRequest, codex bool) bool {
	auth, err := url.Parse(req.AuthURL)
	if err != nil || auth.Scheme != "https" || auth.Host != "auth.openai.com" ||
		auth.User != nil || strings.Contains(req.AuthURL, "#") || req.State == "" || len(req.State) > 1024 {
		return false
	}
	query, err := url.ParseQuery(auth.RawQuery)
	if err != nil || len(query["state"]) != 1 || query.Get("state") != req.State ||
		len(query["redirect_uri"]) != 1 || query.Get("redirect_uri") != req.RedirectURI {
		return false
	}
	if codex {
		return auth.EscapedPath() == "/oauth/authorize" && req.RedirectURI == "http://localhost:1455/auth/callback"
	}
	redirect, err := url.Parse(req.RedirectURI)
	if err != nil || auth.EscapedPath() != "/api/accounts/authorize" {
		return false
	}
	port, err := strconv.ParseUint(redirect.Port(), 10, 16)
	return err == nil && port != 0 && req.RedirectURI == "http://127.0.0.1:"+strconv.FormatUint(port, 10)+"/auth/callback"
}

func (m *SessionManager) create(ctx context.Context, req rb.CreateSessionRequest) (rb.CreateSessionResponse, error) {
	var response rb.CreateSessionResponse
	oauth := rb.NavigateOAuthRequest{AuthURL: req.AuthURL, State: req.State, RedirectURI: req.RedirectURI}
	if !sessionID.MatchString(req.ID) || !validOAuth(oauth, req.Codex) {
		return response, errInvalid
	}
	if req.Locale == "" {
		req.Locale = "en-US"
	}
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}
	if req.AcceptLanguage == "" {
		req.AcceptLanguage = req.Locale
	}
	if !localeID.MatchString(req.Locale) || !httpguts.ValidHeaderFieldValue(req.AcceptLanguage) ||
		len(req.AcceptLanguage) > 128 || len(req.Timezone) > 64 {
		return response, errInvalid
	}
	if req.Viewport.Width == 0 || req.Viewport.Height == 0 {
		req.Viewport = rb.Viewport{Width: m.cfg.ViewportWidth, Height: m.cfg.ViewportHeight}
	}
	req.Viewport = req.Viewport.Clamp()
	now := time.Now()
	expires := now.Add(time.Duration(m.cfg.MaxSessionDurationSeconds) * time.Second)
	if req.ExpiresAt != 0 && req.ExpiresAt < expires.Unix() {
		expires = time.Unix(req.ExpiresAt, 0)
	}
	if !expires.After(now) {
		return response, errInvalid
	}

	m.mu.Lock()
	switch {
	case m.closed:
		m.mu.Unlock()
		return response, errUnavailable
	case m.sessions[req.ID] != nil:
		m.mu.Unlock()
		return response, errConflict
	case len(m.sessions) >= m.cfg.MaxSessions:
		m.mu.Unlock()
		return response, errCapacity
	}
	lifetime, cancel := context.WithDeadline(context.Background(), expires)
	s := &session{cancel: cancel, done: make(chan struct{}), ready: make(chan struct{}), ops: make(chan operation)}
	m.sessions[req.ID] = s
	m.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.sessions, req.ID)
			close(s.done)
			m.mu.Unlock()
		}()
		conn, release, err := m.open(lifetime, req)
		if err != nil {
			return
		}
		defer release()
		c := controller{
			conn: conn, oauth: oauth, codex: req.Codex, viewport: req.Viewport,
			geo:   rb.Geography{Timezone: req.Timezone, Locale: req.Locale, AcceptLanguage: req.AcceptLanguage},
			idle:  time.Duration(m.cfg.IdleTimeoutSeconds) * time.Second,
			grace: time.Duration(m.cfg.ChainGraceSeconds) * time.Second,
		}
		c.run(lifetime, s)
	}()
	// An HTTP disconnect aborts a pending startup, but never an established session.
	startup, stop := context.WithTimeout(ctx, time.Duration(m.cfg.DialTimeoutSeconds)*time.Second)
	defer stop()
	select {
	case <-s.ready:
		return rb.CreateSessionResponse{ID: req.ID, ExpiresAt: expires.Unix()}, nil
	case <-s.done:
	case <-startup.Done():
		cancel()
	}
	return response, errUnavailable
}

func (m *SessionManager) lookup(id string) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

func (s *session) do(ctx context.Context, apply func(*controller) error) error {
	op := operation{apply: apply, reply: make(chan error, 1)}
	select {
	case <-s.done:
		return errGone
	case <-ctx.Done():
		return errUnavailable
	case s.ops <- op:
		return <-op.reply
	}
}

func (m *SessionManager) Close() {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		var sessions []*session
		for _, s := range m.sessions {
			s.cancel()
			sessions = append(sessions, s)
		}
		m.mu.Unlock()
		for _, s := range sessions {
			<-s.done
		}
		_ = m.unlock()
	})
}
