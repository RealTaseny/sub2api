package remotebrowserd

import (
	"encoding/json"
	"math"
	"net/url"
	"time"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

func (c *controller) metrics(sid string) {
	c.send(sid, "Emulation.setDeviceMetricsOverride", params{
		"width": c.viewport.Width, "height": c.viewport.Height, "deviceScaleFactor": 1, "mobile": false,
	})
}

func (c *controller) input(m rb.ClientMessage) {
	switch m.Type {
	case "ping":
		c.client.notify(rb.ServerMessage{Type: "pong"})
		return
	case "frame_ack":
		c.frameAck(m.FrameSeq)
		return
	}
	p := c.active()
	if c.pending != nil || c.awaiting || p == nil || m.Modifiers < 0 || m.Modifiers > 15 {
		return
	}
	switch m.Type {
	case "mouse":
		args := mouseParams(m, c.viewport)
		if args == nil {
			return
		}
		c.send(p.session, "Input.dispatchMouseEvent", args)
	case "key":
		args := keyParams(m)
		if args == nil {
			return
		}
		c.send(p.session, "Input.dispatchKeyEvent", args)
	case "insert_text":
		if len(m.Text) == 0 || len(m.Text) > 8192 {
			return
		}
		c.send(p.session, "Input.insertText", params{"text": m.Text})
	case "nav":
		switch m.Action {
		case "reload":
			c.send(p.session, "Page.reload", nil)
		case "back", "forward":
			c.historyStep = -1
			if m.Action == "forward" {
				c.historyStep = 1
			}
			c.historyID = c.send(p.session, "Page.getNavigationHistory", nil)
		default:
			return
		}
	case "resize":
		viewport := (rb.Viewport{Width: m.Width, Height: m.Height}).Clamp()
		if viewport == c.viewport {
			return
		}
		c.stopCast()
		c.viewport = viewport
		for _, page := range c.pages {
			c.metrics(page.session)
		}
		c.startCast()
	default:
		return
	}
	// Transport activity (pings, frame acknowledgements, reconnects) must
	// never keep an abandoned login alive.
	c.deadline = time.Now().Add(c.idle)
}

func mouseParams(m rb.ClientMessage, v rb.Viewport) params {
	if m.X < 0 || m.X > float64(v.Width) || m.Y < 0 || m.Y > float64(v.Height) ||
		m.Buttons < 0 || m.Buttons > 31 || math.Abs(m.DeltaX) > 100000 || math.Abs(m.DeltaY) > 100000 {
		return nil
	}
	switch m.Button {
	case "":
		m.Button = "none"
	case "left", "middle", "right", "none":
	default:
		return nil
	}
	args := params{"x": m.X, "y": m.Y, "button": m.Button, "buttons": m.Buttons, "modifiers": m.Modifiers}
	switch m.Action {
	case "move":
		args["type"] = "mouseMoved"
	case "down", "up":
		if m.Button == "none" {
			return nil
		}
		args["type"] = "mousePressed"
		if m.Action == "up" {
			args["type"] = "mouseReleased"
		}
		args["clickCount"] = min(3, max(1, m.ClickCount))
	case "wheel":
		args["type"] = "mouseWheel"
		args["deltaX"], args["deltaY"] = m.DeltaX, m.DeltaY
	default:
		return nil
	}
	return args
}

func keyParams(m rb.ClientMessage) params {
	if len(m.Code) > 64 || len(m.Key) > 64 || m.KeyCode < 0 || m.KeyCode > 255 || len(m.Text) > 64 {
		return nil
	}
	args := params{"key": m.Key, "code": m.Code, "windowsVirtualKeyCode": m.KeyCode, "modifiers": m.Modifiers}
	switch m.Action {
	case "down", "char":
		args["type"] = "keyDown"
		if m.Action == "char" {
			args["type"] = "char"
		}
		if m.Key == "Enter" && m.Text == "" {
			m.Text = "\r"
		}
		if m.Text != "" {
			args["text"] = m.Text
		}
	case "up":
		args["type"] = "keyUp"
	default:
		return nil
	}
	return args
}

func (c *controller) navigateHistory(e cdpEvent) {
	c.historyID = 0
	var history struct {
		Index   int `json:"currentIndex"`
		Entries []struct {
			ID  int    `json:"id"`
			URL string `json:"url"`
		} `json:"entries"`
	}
	p := c.active()
	if p == nil || p.session != e.SessionID || json.Unmarshal(e.Result, &history) != nil {
		return
	}
	i := history.Index + c.historyStep
	if i < 0 || i >= len(history.Entries) {
		return
	}
	entry := history.Entries[i]
	u, err := url.Parse(entry.URL)
	if err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" {
		c.send(p.session, "Page.navigateToHistoryEntry", params{"entryId": entry.ID})
	}
}
