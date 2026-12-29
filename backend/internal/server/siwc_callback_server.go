package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/graceful"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const SIWCCallbackShutdownTimeout = 65 * time.Second

// SIWCCallbackServer never registers a handler on the public SPA router.
type SIWCCallbackServer struct {
	server *http.Server
}

func NewSIWCCallbackServer(cfg *config.Config, oauth *service.OpenAIOAuthService) (*SIWCCallbackServer, error) {
	if !cfg.OpenAI.SIWC.LocalCallbackEnable {
		return &SIWCCallbackServer{}, nil
	}
	host := fmt.Sprintf("127.0.0.1:%d", cfg.OpenAI.SIWC.LocalCallbackPort)
	listener, err := graceful.ListenSIWCCallback(cfg.OpenAI.SIWC.LocalCallbackPort)
	if err != nil {
		return nil, fmt.Errorf("listen for Sign in with ChatGPT callback: %w", err)
	}
	server := &http.Server{
		Addr: host, Handler: siwcCallback(host, oauth.CompleteLoopback),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: SIWCCallbackShutdownTimeout,
		IdleTimeout: 10 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("siwc_callback_listener_failed", "error", err)
		}
	}()
	return &SIWCCallbackServer{server: server}, nil
}

func siwcCallback(host string, complete func(context.Context, service.OpenAIExchangeCodeInput) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		allowedHost := host
		if strings.HasPrefix(r.URL.Query().Get("state"), "codex.") {
			allowedHost = "localhost:1455"
		}
		if r.Host != allowedHost || r.URL.EscapedPath() != "/auth/callback" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q["state"]) != 1 || q.Get("state") == "" || len(q["client_id"]) > 1 || len(q["code"]) > 1 ||
			len(q["iss"]) > 1 || len(q["error"]) > 1 {
			http.Error(w, "Invalid callback", http.StatusBadRequest)
			return
		}
		// Consuming a state and exchanging its single-use code must finish
		// even if the user closes the browser tab during sign-in.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
		defer cancel()
		err = complete(ctx, service.OpenAIExchangeCodeInput{
			State: q.Get("state"), Code: q.Get("code"), ClientID: q.Get("client_id"), Error: q.Get("error"), Issuer: q.Get("iss"),
		})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<!doctype html><title>Sign in with ChatGPT</title><p>Sign-in could not be verified. Return to the app and try again.</p>")
			return
		}
		_, _ = io.WriteString(w, "<!doctype html><title>Sign in with ChatGPT</title><p>Sign-in verified. You can close this tab and return to the app.</p>")
	})
}

func (s *SIWCCallbackServer) Shutdown(ctx context.Context) error {
	if s == nil || s.server == nil {
		return nil
	}
	return s.server.Shutdown(ctx)
}
