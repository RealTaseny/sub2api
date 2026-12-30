package admin

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type RemoteBrowserHandler struct{ browsers *service.RemoteBrowserService }

func NewRemoteBrowserHandler(browsers *service.RemoteBrowserService) *RemoteBrowserHandler {
	return &RemoteBrowserHandler{browsers: browsers}
}

func browserAdmin(c *gin.Context) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	if !ok || subject.UserID <= 0 || role != service.RoleAdmin || c.GetString("auth_method") != service.AuditAuthMethodJWT ||
		adminaccess.FromContext(c.Request.Context()) != nil || c.GetHeader("X-API-Key") != "" {
		response.Forbidden(c, "Administrator JWT required")
		return 0, false
	}
	return subject.UserID, true
}

func (h *RemoteBrowserHandler) Status(c *gin.Context) {
	if _, ok := browserAdmin(c); ok {
		response.Success(c, h.browsers.GetStatus(c.Request.Context()))
	}
}

func (h *RemoteBrowserHandler) Create(c *gin.Context) {
	owner, ok := browserAdmin(c)
	var req struct {
		SessionID string      `json:"session_id"`
		Viewport  rb.Viewport `json:"viewport"`
	}
	if !ok || !bindSIWC(c, &req) {
		return
	}
	result, err := h.browsers.StartSession(c.Request.Context(), owner, req.SessionID, req.Viewport)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *RemoteBrowserHandler) Attach(c *gin.Context) {
	owner, ok := browserAdmin(c)
	var req struct {
		CodexSessionID string `json:"codex_session_id"`
	}
	if !ok || !bindSIWC(c, &req) {
		return
	}
	result, err := h.browsers.AttachCodexSession(c.Request.Context(), owner, c.Param("id"), req.CodexSessionID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *RemoteBrowserHandler) Close(c *gin.Context) {
	owner, ok := browserAdmin(c)
	if !ok {
		return
	}
	if !response.ErrorFrom(c, h.browsers.CloseSession(c.Request.Context(), owner, c.Param("id"))) {
		response.Success(c, gin.H{"closed": true})
	}
}

func (h *RemoteBrowserHandler) WebSocket(c *gin.Context) {
	owner, ok := browserAdmin(c)
	if !ok {
		return
	}
	if !websocket.IsWebSocketUpgrade(c.Request) || !slices.Contains(websocket.Subprotocols(c.Request), "sub2api-admin") ||
		!isAllowedOpsWSOrigin(c.Request) {
		response.Forbidden(c, "Invalid WebSocket handshake")
		return
	}
	worker, rec, err := h.browsers.OpenSocket(c.Request.Context(), owner, c.Param("id"))
	if response.ErrorFrom(c, err) {
		return
	}
	defer worker.Close()
	client, err := upgrader.Upgrade(c.Writer, c.Request, middleware.ServerTimingResponseHeader(c))
	if err != nil {
		return
	}
	defer client.Close()
	h.relay(c.Request.Context(), rec, client, worker)
}

func browserReadTimeout(ws *websocket.Conn, n int64) {
	ws.SetReadLimit(n)
	refresh := func(string) error { return ws.SetReadDeadline(time.Now().Add(75 * time.Second)) }
	ws.SetPongHandler(refresh)
	_ = refresh("")
}

func sendBrowserJSON(ws *websocket.Conn, value any) error {
	_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return ws.WriteJSON(value)
}

func (h *RemoteBrowserHandler) relay(parent context.Context, rec *service.RemoteBrowserSessionRecord, client, worker *websocket.Conn) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	browserReadTimeout(client, rb.MaxInputBytes)
	browserReadTimeout(worker, rb.MaxFrameBytes)
	var wg sync.WaitGroup
	wg.Go(func() {
		defer cancel()
		for {
			kind, raw, err := client.ReadMessage()
			var input rb.ClientMessage
			if err != nil || kind != websocket.TextMessage || json.Unmarshal(raw, &input) != nil {
				return
			}
			switch input.Type {
			case "mouse", "key", "insert_text", "nav", "resize", "frame_ack", "ping":
				if sendBrowserJSON(worker, input) != nil {
					return
				}
			default:
				return
			}
		}
	})
	wg.Go(func() {
		defer cancel()
		h.stream(ctx, rec, client, worker)
	})
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = client.Close()
			_ = worker.Close()
			wg.Wait()
			return
		case <-ping.C:
			for _, ws := range []*websocket.Conn{worker, client} {
				if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
					cancel()
				}
			}
		}
	}
}

// Reconstruct all public events from an allowlist. A new private worker field
// must never be forwarded implicitly, even if it appears in a meta message.
func browserMeta(msg rb.ServerMessage, rec *service.RemoteBrowserSessionRecord) gin.H {
	safeURL, title, secure := "", "", false
	u, err := url.Parse(msg.URL)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" &&
		u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && len(msg.URL) <= 2048 {
		safeURL = u.Scheme + "://" + u.Host + u.EscapedPath()
		secure = u.Scheme == "https"
		if len(msg.Title) <= 256 && !strings.ContainsAny(msg.Title, "?#&=\r\n") {
			title = msg.Title
		}
	}
	return gin.H{
		"type": "meta", "url": safeURL, "title": title, "https": secure, "popups": max(0, msg.Popups),
		"proxy_mode": rec.ProxyMode, "proxy_label": rec.ProxyLabel,
	}
}

func browserAuthorized(rec *service.RemoteBrowserSessionRecord) gin.H {
	return gin.H{"type": "oauth_authorized", "codex": rec.Codex, "chain_expires_at": rec.ChainExpiresAt}
}

func (h *RemoteBrowserHandler) stream(ctx context.Context, rec *service.RemoteBrowserSessionRecord, client, worker *websocket.Conn) {
	if rec.State == "exchanging" {
		if sendBrowserJSON(client, gin.H{"type": "status", "status": "authorizing"}) != nil {
			return
		}
		var err error
		rec, err = h.browsers.WaitForBrowserExchange(ctx, rec.AdminUserID, rec.ID)
		if err != nil {
			_ = sendBrowserJSON(client, gin.H{"type": "oauth_failed"})
			return
		}
	}
	// During takeover the worker can have already queued its previous private
	// callback. Ignore it until a new navigation is acknowledged with "ready".
	authorized := rec.State == "awaiting_chain" || rec.State == "authorized"
	if authorized {
		if sendBrowserJSON(client, browserAuthorized(rec)) != nil {
			return
		}
	}
	for {
		kind, raw, err := worker.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, rb.WorkerSessionEnded) {
				_ = sendBrowserJSON(client, gin.H{"type": "status", "status": "closed"})
				h.browsers.WorkerSessionEnded(ctx, rec.AdminUserID, rec.ID)
			}
			return
		}
		if kind == websocket.BinaryMessage {
			if len(raw) < 7 || raw[0] != rb.FrameJPEG || raw[5] != 0xff || raw[6] != 0xd8 {
				return
			}
			_ = client.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if client.WriteMessage(kind, raw) != nil {
				return
			}
			continue
		}
		var event rb.ServerMessage
		if len(raw) > rb.MaxInputBytes || json.Unmarshal(raw, &event) != nil {
			return
		}
		var public gin.H
		switch event.Type {
		case "meta":
			public = browserMeta(event, rec)
		case "status":
			switch event.Status {
			case "starting", "ready", "closed", "error":
				if event.Status == "ready" {
					authorized = false
				}
				public = gin.H{"type": "status", "status": event.Status}
			default:
				continue
			}
		case "pong":
			public = gin.H{"type": "pong"}
		case "oauth_callback":
			if authorized {
				continue
			}
			_ = sendBrowserJSON(client, gin.H{"type": "status", "status": "authorizing"})
			verified, err := h.browsers.HandleCallbackFromSidecar(ctx, rec.ID, service.OpenAIExchangeCodeInput{
				Code: event.Code, State: event.State, ClientID: event.ClientID, Issuer: event.Issuer, Error: event.Error,
			})
			if err != nil {
				// A previous socket may have won the exchange between the
				// ownership check and worker attachment. Observe its verified
				// result without replaying the one-time grant.
				verified, err = h.browsers.WaitForBrowserExchange(ctx, rec.AdminUserID, rec.ID)
				if err != nil {
					_ = sendBrowserJSON(client, gin.H{"type": "oauth_failed"})
					return
				}
			}
			authorized = true
			public = browserAuthorized(verified)
		default:
			continue
		}
		if sendBrowserJSON(client, public) != nil {
			return
		}
	}
}
