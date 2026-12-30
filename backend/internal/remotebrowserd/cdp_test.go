package remotebrowserd

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

func attached(sid, raw string) params {
	return params{"method": "Target.attachedToTarget", "params": params{
		"sessionId": sid, "targetInfo": targetInfo{ID: sid + "-id", Type: "page", URL: raw, Title: "Login"},
	}}
}

func (w *mockWorker) event(msg params) {
	w.t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	require.NoError(w.t, w.conn.WriteJSON(msg))
}

func (w *mockWorker) pause(sid, raw string) {
	w.t.Helper()
	w.event(params{"method": "Fetch.requestPaused", "sessionId": sid, "params": params{
		"requestId": "req", "request": params{"url": raw, "method": "GET"}, "resourceType": "Document",
	}})
}

func (w *mockWorker) command(method string) cdpEvent {
	w.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case cmd := <-w.commands:
			if cmd.Method == method {
				return cmd
			}
		case <-timeout:
			w.t.Fatalf("timed out waiting for CDP %s", method)
		}
	}
}

func readEvent(t *testing.T, ws *websocket.Conn, kind string) rb.ServerMessage {
	t.Helper()
	require.NoError(t, ws.SetReadDeadline(time.Now().Add(3*time.Second)))
	for {
		var m rb.ServerMessage
		require.NoError(t, ws.ReadJSON(&m))
		if m.Type == kind {
			return m
		}
		require.Equal(t, "meta", m.Type)
	}
}

func TestAuthorizationBoundToRegisteredRedirect(t *testing.T) {
	for _, codex := range []bool{false, true} {
		req := authorization(codex)
		require.True(t, validOAuth(req, codex))
		require.False(t, validOAuth(req, !codex))
		for _, raw := range []string{
			req.AuthURL + "&state=duplicate", req.AuthURL + "#fragment",
			strings.Replace(req.AuthURL, "https://", "http://", 1),
			strings.Replace(req.AuthURL, "auth.openai.com", "user@auth.openai.com", 1),
			strings.Replace(req.AuthURL, "auth.openai.com", "auth.openai.com.example.net", 1),
		} {
			bad := req
			bad.AuthURL = raw
			require.False(t, validOAuth(bad, codex))
		}
	}
}

func TestCallbackExactMatch(t *testing.T) {
	auth := authorization(false)
	valid := auth.RedirectURI + "?code=one%2Btwo&state=siwc-state&iss=https%3A%2F%2Fauth.openai.com&client_id=example"
	require.Equal(t, &rb.ServerMessage{Type: "oauth_callback", Code: "one+two", State: auth.State, Issuer: "https://auth.openai.com", ClientID: "example"}, callback(valid, auth))
	require.Equal(t, "denied", callback(auth.RedirectURI+"?state=siwc-state&error=denied", auth).Error)
	for _, raw := range []string{
		valid + "#fragment", valid + "&state=siwc-state", valid + "&error=denied", valid + "&code=second", valid + "&iss=bad",
		strings.Replace(valid, "6789", "1455", 1),
		strings.Replace(valid, "127.0.0.1", "localhost", 1),
		strings.Replace(valid, "127.0.0.1", "foo@127.0.0.1", 1),
		strings.Replace(valid, "auth/callback", "auth/%63allback", 1),
		strings.Replace(valid, "callback", "callback/", 1),
		strings.Replace(valid, "siwc-state", "other", 1),
		strings.Replace(valid, "http://", "https://", 1),
		auth.RedirectURI + "?state=siwc-state", auth.RedirectURI + "?code=one",
	} {
		require.Nil(t, callback(raw, auth))
	}
}

func TestCDPCallbackReplayAndChain(t *testing.T) {
	w := newMockWorker(t)
	w.start()
	auth := authorization(false)
	auto := w.command("Target.setAutoAttach")
	require.Contains(t, string(auto.Params), `"waitForDebuggerOnStart":true`)
	require.Contains(t, string(w.command("Network.setExtraHTTPHeaders").Params), "ja-JP")
	require.Contains(t, string(w.command("Emulation.setTimezoneOverride").Params), "Asia/Tokyo")
	require.Contains(t, string(w.command("Emulation.setLocaleOverride").Params), "ja-JP")
	require.Contains(t, string(w.command("Fetch.enable").Params), "http://localhost:")
	w.command("Page.navigate")
	w.pause("main", auth.RedirectURI+"?state=other&code=wrong")
	require.Contains(t, string(w.command("Fetch.failRequest").Params), "BlockedByClient")
	w.event(attached("popup", "https://accounts.example.com/"))
	w.command("Runtime.runIfWaitingForDebugger")
	w.pause("popup", auth.RedirectURI+"?state=siwc-state&code=private-code")
	fulfilled := w.command("Fetch.fulfillRequest")
	require.Equal(t, "popup", fulfilled.SessionID)
	require.NotContains(t, string(fulfilled.Params), "private-code")
	w.pause("popup", auth.RedirectURI+"?state=siwc-state&code=replay")
	w.command("Fetch.failRequest")
	first := w.socket()
	msg := readEvent(t, first, "oauth_callback")
	require.Equal(t, "private-code", msg.Code)
	second := w.socket()
	require.Equal(t, msg, readEvent(t, second, "oauth_callback"))
	_, _, err := first.ReadMessage()
	require.Error(t, err)
	w.request("POST", testSession+"/await-chain", nil, 204)
	w.request("POST", testSession+"/await-chain", nil, 204)
	latest := w.socket()
	require.Equal(t, "awaiting_chain", readEvent(t, latest, "status").Status)
	codex := authorization(true)
	w.request("POST", testSession+"/navigate-oauth", codex, 204)
	require.Equal(t, "ready", readEvent(t, latest, "status").Status)
	require.Contains(t, string(w.command("Target.closeTarget").Params), "popup-id")
	nav := w.command("Page.navigate")
	require.Equal(t, "main", nav.SessionID)
	var p params
	require.NoError(t, json.Unmarshal(nav.Params, &p))
	require.Equal(t, codex.AuthURL, p["url"])
	w.pause("main", auth.RedirectURI+"?state=siwc-state&code=stale")
	w.command("Fetch.failRequest")
	w.pause("main", codex.RedirectURI+"?state=codex.new-state&code=second")
	require.Equal(t, "second", readEvent(t, latest, "oauth_callback").Code)
	w.request("POST", testSession+"/await-chain", nil, 409)
}

func TestCDPPopupInputAndMeta(t *testing.T) {
	w := newMockWorker(t)
	w.start()
	ws := w.socket()
	require.Equal(t, "ready", readEvent(t, ws, "status").Status)
	readEvent(t, ws, "meta")
	require.Equal(t, "main", w.command("Page.startScreencast").SessionID)
	w.event(params{"method": "Page.loadEventFired", "sessionId": "main", "params": params{}})
	info := w.command("Target.getTargetInfo")
	w.event(params{"id": info.ID, "result": params{"targetInfo": targetInfo{
		ID: "main-id", Type: "page", URL: "https://auth.openai.com/login?state=siwc-state", Title: "Sign in",
	}}})
	require.Equal(t, rb.ServerMessage{Type: "meta", URL: "https://auth.openai.com/login", HTTPS: true, Title: "Sign in"}, readEvent(t, ws, "meta"))
	w.event(attached("popup", "https://user:pass@accounts.example.com/sso?secret=value#token"))
	require.Equal(t, "main", w.command("Page.stopScreencast").SessionID)
	require.Equal(t, "popup", w.command("Page.startScreencast").SessionID)
	require.Equal(t, rb.ServerMessage{Type: "meta", URL: "https://accounts.example.com/sso", HTTPS: true, Title: "Login", Popups: 1}, readEvent(t, ws, "meta"))
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "key", Action: "down", Key: "A", Code: "KeyA", KeyCode: 65, Modifiers: 8, Text: "A"}))
	key := w.command("Input.dispatchKeyEvent")
	require.Equal(t, "popup", key.SessionID)
	require.JSONEq(t, `{"type":"keyDown","key":"A","code":"KeyA","windowsVirtualKeyCode":65,"modifiers":8,"text":"A"}`, string(key.Params))
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "mouse", Action: "down", X: 10, Y: 20, Button: "left", Buttons: 1, ClickCount: 2, Modifiers: 3}))
	mouse := w.command("Input.dispatchMouseEvent")
	require.JSONEq(t, `{"type":"mousePressed","x":10,"y":20,"button":"left","buttons":1,"modifiers":3,"clickCount":2}`, string(mouse.Params))
	w.event(params{"method": "Target.targetDestroyed", "params": params{"targetId": "popup-id"}})
	require.Equal(t, "main", w.command("Page.startScreencast").SessionID)
	require.Zero(t, readEvent(t, ws, "meta").Popups)
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "insert_text", Text: strings.Repeat("x", 8193)}))
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "insert_text", Text: "验证码"}))
	insert := w.command("Input.insertText")
	require.Equal(t, "main", insert.SessionID)
	require.JSONEq(t, `{"text":"验证码"}`, string(insert.Params))
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "resize", Width: 2000, Height: 5}))
	require.JSONEq(t, `{"width":1600,"height":600,"deviceScaleFactor":1,"mobile":false}`, string(w.command("Emulation.setDeviceMetricsOverride").Params))
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "nav", Action: "back"}))
	history := w.command("Page.getNavigationHistory")
	w.event(params{"sessionId": "main", "id": history.ID, "result": params{"currentIndex": 1, "entries": []params{{"id": 7, "url": "https://example.org/"}, {"id": 8}}}})
	require.JSONEq(t, `{"entryId":7}`, string(w.command("Page.navigateToHistoryEntry").Params))
}

func TestCDPScreencastBackpressure(t *testing.T) {
	w := newMockWorker(t)
	w.start()
	ws := w.socket()
	readEvent(t, ws, "status")
	readEvent(t, ws, "meta")
	w.command("Page.startScreencast")
	for id := 1; id <= 3; id++ {
		w.event(params{"sessionId": "main", "method": "Page.screencastFrame", "params": cdpFrame{ID: id, JPEG: []byte{0xff, byte(id)}}})
	}
	kind, frame, err := ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.BinaryMessage, kind)
	require.Equal(t, rb.EncodeFrame(1, []byte{0xff, 1}), frame)
	require.JSONEq(t, `{"sessionId":2}`, string(w.command("Page.screencastFrameAck").Params))
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: 42}))
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "ping"}))
	readEvent(t, ws, "pong")
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: binary.BigEndian.Uint32(frame[1:5])}))
	require.JSONEq(t, `{"sessionId":1}`, string(w.command("Page.screencastFrameAck").Params))
	_, frame, err = ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, rb.EncodeFrame(2, []byte{0xff, 3}), frame)
	require.NoError(t, w.manager.lookup("browser_1").do(t.Context(), func(c *controller) error {
		c.stream.sent = time.Now().Add(-3 * time.Second)
		return nil
	}))
	require.JSONEq(t, `{"sessionId":3}`, string(w.command("Page.screencastFrameAck").Params))
}
