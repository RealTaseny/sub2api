package remotebrowserd

import (
	"encoding/json"
	"time"

	"github.com/gorilla/websocket"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

type screencast struct {
	sid              string
	sequence         uint32
	sent             time.Time
	inFlight         int
	next             *cdpFrame
	recoverAt        time.Time
	restarted        bool
	captureID        int
	snapshotInFlight bool
}

type cdpFrame struct {
	ID   int    `json:"sessionId"`
	JPEG []byte `json:"data"`
}

func (c *controller) startCast() {
	p := c.active()
	if p == nil || c.client == nil || c.pending != nil || c.awaiting {
		return
	}
	c.meta()
	c.stream.sid = p.session
	c.stream.expectFirstFrame()
	c.beginStream()
}

func (c *controller) beginStream() {
	c.send(c.stream.sid, "Page.bringToFront", nil)
	c.send(c.stream.sid, "Page.startScreencast", params{
		"format": "jpeg", "quality": 75, "everyNthFrame": 1,
		"maxWidth": c.viewport.Width, "maxHeight": c.viewport.Height,
	})
}

func (c *controller) stopCast() {
	s := &c.stream
	c.historyID = 0
	if s.sid == "" {
		return
	}
	if !s.sent.IsZero() && !s.snapshotInFlight {
		c.ack(s.sid, s.inFlight)
	}
	if s.next != nil {
		c.ack(s.sid, s.next.ID)
	}
	c.send(s.sid, "Page.stopScreencast", nil)
	c.stream = screencast{sequence: s.sequence}
}

func (c *controller) ack(sid string, id int) {
	c.send(sid, "Page.screencastFrameAck", params{"sessionId": id})
}

func (c *controller) frame(e cdpEvent) {
	var f cdpFrame
	s := &c.stream
	if json.Unmarshal(e.Params, &f) != nil || len(f.JPEG) == 0 || len(f.JPEG) > rb.MaxFrameBytes-5 ||
		s.sid != e.SessionID || c.client == nil || s.sid == "" {
		c.ack(e.SessionID, f.ID)
		return
	}
	// A real frame wins over any delayed snapshot, even if the latter's
	// response is already in the CDP reader queue.
	s.recoverAt = time.Time{}
	s.captureID = 0
	if !s.sent.IsZero() {
		// Chromium can emit multiple frames before observing backpressure.
		// Retain only the newest waiting frame, acking any superseded one.
		if s.next != nil {
			c.ack(s.sid, s.next.ID)
		}
		s.next = &f
		return
	}
	c.deliver(&f, false)
}

func (c *controller) deliver(f *cdpFrame, snapshot bool) {
	s := &c.stream
	s.sequence++
	s.sent = time.Now()
	s.inFlight = f.ID
	s.snapshotInFlight = snapshot
	c.client.send(packet{kind: websocket.BinaryMessage, data: rb.EncodeFrame(s.sequence, f.JPEG)})
}

func (c *controller) expireFrame() {
	s := &c.stream
	if !s.sent.IsZero() {
		if time.Since(s.sent) >= 2*time.Second {
			c.frameAck(s.sequence)
		}
		return
	}
	if s.recoverAt.IsZero() || time.Now().Before(s.recoverAt) || !c.canRecover() {
		return
	}
	// Chromium can lose the first compositor update when a renderer changes
	// during navigation. Restart once, then request one still if the page
	// remains static. Never restart a stream with a frame awaiting an ack.
	if !s.restarted {
		s.restarted = true
		s.recoverAt = time.Now().Add(1500 * time.Millisecond)
		c.send(s.sid, "Page.stopScreencast", nil)
		c.beginStream()
		return
	}
	s.recoverAt = time.Time{}
	s.captureID = c.send(s.sid, "Page.captureScreenshot", params{
		"format": "jpeg", "quality": 75, "fromSurface": true, "captureBeyondViewport": false,
	})
}

func (s *screencast) expectFirstFrame() {
	s.recoverAt = time.Now().Add(time.Second)
	s.restarted = false
	s.captureID = 0
}

func (c *controller) canRecover() bool {
	p := c.active()
	return p != nil && c.stream.sid == p.session && c.client != nil &&
		c.pending == nil && !c.awaiting && c.stream.sent.IsZero() && c.stream.next == nil
}

func (c *controller) snapshot(e cdpEvent) {
	c.stream.captureID = 0
	if e.SessionID != c.stream.sid || !c.canRecover() {
		return
	}
	var f cdpFrame
	if json.Unmarshal(e.Result, &f) == nil && len(f.JPEG) > 0 && len(f.JPEG) <= rb.MaxFrameBytes-5 {
		c.deliver(&f, true)
	}
}

func (c *controller) frameAck(sequence uint32) {
	s := &c.stream
	if s.sent.IsZero() || s.sequence != sequence {
		return
	}
	if !s.snapshotInFlight {
		c.ack(s.sid, s.inFlight)
	}
	s.sent = time.Time{}
	if s.next != nil {
		c.deliver(s.next, false)
		s.next = nil
	}
}
