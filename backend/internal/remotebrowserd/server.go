package remotebrowserd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

func (m *SessionManager) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		active := len(m.sessions)
		m.mu.Unlock()
		writeJSON(w, rb.HealthResponse{Version: "1", ChromiumVersion: m.version, ActiveSessions: active, MaxSessions: m.cfg.MaxSessions})
	})
	mux.HandleFunc("POST "+rb.SessionsPath, func(w http.ResponseWriter, r *http.Request) {
		var req rb.CreateSessionRequest
		if !decodeRequest(w, r, &req) {
			return
		}
		result, err := m.create(r.Context(), req)
		if err != nil {
			writeResult(w, err)
			return
		}
		writeJSON(w, result)
	})
	const path = rb.SessionsPath + "/{id}"
	mux.HandleFunc("GET "+path, m.withSession(func(w http.ResponseWriter, _ *http.Request, _ *session) { writeResult(w, nil) }))
	mux.HandleFunc("DELETE "+path, func(w http.ResponseWriter, r *http.Request) {
		if s := m.lookup(r.PathValue("id")); s != nil {
			s.cancel()
			select {
			case <-s.done:
			case <-r.Context().Done():
				return
			}
		}
		writeResult(w, nil)
	})
	mux.HandleFunc("POST "+path+"/await-chain", m.withSession(func(w http.ResponseWriter, r *http.Request, s *session) {
		writeResult(w, s.do(r.Context(), (*controller).awaitChain))
	}))
	mux.HandleFunc("POST "+path+"/navigate-oauth", m.withSession(func(w http.ResponseWriter, r *http.Request, s *session) {
		var req rb.NavigateOAuthRequest
		if !decodeRequest(w, r, &req) {
			return
		}
		if !validOAuth(req, true) {
			writeResult(w, errInvalid)
			return
		}
		writeResult(w, s.do(r.Context(), func(c *controller) error {
			return c.navigateOAuth(req)
		}))
	}))
	mux.HandleFunc("GET "+path+"/ws", m.withSession(serveSocket))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !rb.ValidSecret(r.Header.Get(rb.SecretHeader), m.cfg.SharedSecret) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (m *SessionManager) withSession(handler func(http.ResponseWriter, *http.Request, *session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s := m.lookup(r.PathValue("id"))
		if s == nil {
			writeResult(w, errGone)
			return
		}
		handler(w, r, s)
	}
}

func decodeRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, rb.MaxInputBytes))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		writeResult(w, errInvalid)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func writeResult(w http.ResponseWriter, err error) {
	var code int
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
		return
	case errors.Is(err, errInvalid):
		code = http.StatusBadRequest
	case errors.Is(err, errGone):
		code = http.StatusNotFound
	case errors.Is(err, errConflict):
		code = http.StatusConflict
	case errors.Is(err, errCapacity):
		code = http.StatusTooManyRequests
	default:
		code = http.StatusServiceUnavailable
	}
	http.Error(w, http.StatusText(code), code)
}

type packet struct {
	kind int
	data []byte
}

type client struct {
	conn *websocket.Conn
	out  chan packet
}

func (client *client) send(p packet) {
	select {
	case client.out <- p:
	default:
		// Never let a stalled relay block Fetch interception or the session timer.
		// Reconnection replays any unconfirmed callback.
		_ = client.conn.Close()
	}
}

func (client *client) notify(msg rb.ServerMessage) {
	data, _ := json.Marshal(msg)
	client.send(packet{kind: websocket.TextMessage, data: data})
}

func serveSocket(w http.ResponseWriter, r *http.Request, s *session) {
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	cl := &client{conn: conn, out: make(chan packet, 8)}
	if s.do(r.Context(), func(c *controller) error { return c.attach(cl) }) != nil {
		return
	}
	defer func() {
		_ = s.do(context.Background(), func(c *controller) error {
			if c.client == cl {
				c.detach()
			}
			return nil
		})
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		conn.SetReadLimit(rb.MaxInputBytes)
		refresh := func(string) error { return conn.SetReadDeadline(time.Now().Add(75 * time.Second)) }
		conn.SetPongHandler(refresh)
		for {
			if refresh("") != nil {
				return
			}
			kind, data, err := conn.ReadMessage()
			var msg rb.ClientMessage
			if err != nil || kind != websocket.TextMessage || json.Unmarshal(data, &msg) != nil {
				return
			}
			if s.do(ctx, func(c *controller) error {
				if c.client != cl {
					return errGone
				}
				c.input(msg)
				return nil
			}) != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		var p packet
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-ping.C:
			p.kind = websocket.PingMessage
		case p = <-cl.out:
		}
		if conn.SetWriteDeadline(time.Now().Add(8*time.Second)) != nil || conn.WriteMessage(p.kind, p.data) != nil {
			return
		}
	}
}
