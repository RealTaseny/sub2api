package remotebrowserd

import (
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

// Advance only the first-frame watchdog, leaving client acknowledgements and
// the session deadlines untouched.
func forceFirstFrameTimeout(t *testing.T, s *session) {
	t.Helper()
	require.NoError(t, s.do(t.Context(), func(c *controller) error {
		if c.stream.recoverAt.IsZero() {
			return errConflict
		}
		c.stream.recoverAt = time.Now().Add(-time.Second)
		c.expireFrame()
		return nil
	}))
}

func stalledStream(t *testing.T) (*mockWorker, *session, *websocket.Conn, cdpEvent) {
	t.Helper()
	w := newMockWorker(t)
	s := w.start()
	ws := w.socket()
	readEvent(t, ws, "status")
	readEvent(t, ws, "meta")
	w.command("Page.startScreencast")
	forceFirstFrameTimeout(t, s)
	require.Equal(t, "main", w.command("Page.stopScreencast").SessionID)
	require.Equal(t, "main", w.command("Page.startScreencast").SessionID)
	forceFirstFrameTimeout(t, s)
	capture := w.command("Page.captureScreenshot")
	require.Equal(t, "main", capture.SessionID)
	require.Contains(t, string(capture.Params), `"format":"jpeg"`)
	return w, s, ws, capture
}

func TestFirstFrameRecoveryHonorsBackpressure(t *testing.T) {
	w, s, ws, capture := stalledStream(t)
	var repeated bool
	require.NoError(t, s.do(t.Context(), func(c *controller) error {
		before := c.nextID
		c.expireFrame()
		repeated = before != c.nextID || !c.stream.recoverAt.IsZero()
		return nil
	}))
	require.False(t, repeated, "only one restart and one still capture are allowed")
	image := []byte{0xff, 0xd8, 1}
	w.event(params{"id": capture.ID, "sessionId": "main", "result": params{"data": image}})
	kind, raw, err := ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.BinaryMessage, kind)
	require.Equal(t, rb.EncodeFrame(1, image), raw)
	// A real frame arriving while a still is outstanding must wait for its ack.
	live := []byte{0xff, 0xd8, 2}
	w.event(params{"sessionId": "main", "method": "Page.screencastFrame", "params": cdpFrame{ID: 29, JPEG: live}})
	w.event(params{"sessionId": "main", "method": "Page.loadEventFired"})
	w.command("Target.getTargetInfo")
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "ping"}))
	readEvent(t, ws, "pong")
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: 1}))
	_, raw, err = ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, rb.EncodeFrame(2, live), raw)
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: 2}))
	// captureScreenshot has no CDP frame id. Only the real frame needs a CDP ack.
	require.JSONEq(t, `{"sessionId":29}`, string(w.command("Page.screencastFrameAck").Params))
}

func TestSnapshotDiscardedAfterSwitchOrCallback(t *testing.T) {
	for _, reason := range []string{"popup", "callback", "live", "navigation"} {
		t.Run(reason, func(t *testing.T) {
			w, s, ws, capture := stalledStream(t)
			switch reason {
			case "popup":
				w.event(attached("popup", "https://accounts.example.com/"))
				require.Equal(t, "popup", w.command("Page.startScreencast").SessionID)
				require.Equal(t, 1, readEvent(t, ws, "meta").Popups)
			case "callback":
				w.pause("main", authorization(false).RedirectURI+"?code=example&state=siwc-state")
				readEvent(t, ws, "oauth_callback")
			case "live":
				w.event(params{"sessionId": "main", "method": "Page.screencastFrame", "params": cdpFrame{ID: 21, JPEG: []byte{0xff, 0xd8}}})
				_, _, err := ws.ReadMessage()
				require.NoError(t, err)
				require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: 1}))
				w.command("Page.screencastFrameAck")
			case "navigation":
				w.event(params{"sessionId": "main", "method": "Page.frameNavigated", "params": params{"frame": params{"id": "main-id"}}})
				w.event(params{"sessionId": "main", "method": "Page.loadEventFired"})
				w.command("Target.getTargetInfo")
			}
			// Inject a late response in the serialized loop, before the ping.
			require.NoError(t, s.do(t.Context(), func(c *controller) error {
				c.handle(cdpEvent{ID: capture.ID, SessionID: "main", Result: []byte(`{"data":"/9g="}`)})
				return nil
			}))
			require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "ping"}))
			readEvent(t, ws, "pong")
		})
	}
}

func TestNavigationDoesNotRestartUntilAcknowledged(t *testing.T) {
	w := newMockWorker(t)
	s := w.start()
	ws := w.socket()
	readEvent(t, ws, "status")
	readEvent(t, ws, "meta")
	w.command("Page.startScreencast")
	w.event(params{"sessionId": "main", "method": "Page.screencastFrame", "params": cdpFrame{ID: 5, JPEG: []byte{0xff, 0xd8}}})
	_, _, err := ws.ReadMessage()
	require.NoError(t, err)
	w.event(params{"sessionId": "main", "method": "Page.frameNavigated", "params": params{"frame": params{"id": "main-id"}}})
	w.event(params{"sessionId": "main", "method": "Page.loadEventFired"})
	w.command("Target.getTargetInfo")
	forceFirstFrameTimeout(t, s)
	require.NoError(t, ws.WriteJSON(rb.ClientMessage{Type: "frame_ack", FrameSeq: 1}))
	// If the watchdog had already restarted the stream, this command would be
	// Page.stopScreencast and the previous frame would have lost its ack.
	select {
	case cmd := <-w.commands:
		require.Equal(t, "Page.screencastFrameAck", cmd.Method)
	case <-time.After(2 * time.Second):
		t.Fatal("no screencast acknowledgement")
	}
	require.Equal(t, "main", w.command("Page.startScreencast").SessionID)
}
