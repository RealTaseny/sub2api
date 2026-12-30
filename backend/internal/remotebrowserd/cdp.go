package remotebrowserd

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/gorilla/websocket"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

type params = map[string]any

type cdpEvent struct {
	ID        int             `json:"id"`
	SessionID string          `json:"sessionId"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
	Result    json.RawMessage `json:"result"`
	Error     json.RawMessage `json:"error"`
}

type targetInfo struct {
	ID    string `json:"targetId"`
	Type  string `json:"type"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

type page struct {
	targetInfo
	session string
	fetchID int
}

// CDP commands must not wait synchronously for replies. For example, a
// Page.navigate reply may itself require servicing a Fetch.requestPaused event.
type controller struct {
	conn        *websocket.Conn
	nextID      int
	failed      bool
	pages       []*page // main page first, most recent popup last
	infoID      int
	historyID   int
	historyStep int
	geo         rb.Geography
	viewport    rb.Viewport
	client      *client
	stream      screencast

	oauth    rb.NavigateOAuthRequest
	codex    bool
	pending  *rb.ServerMessage
	idle     time.Duration
	grace    time.Duration
	deadline time.Time
	awaiting bool
	started  bool
}

func (c *controller) send(sid, method string, args params) int {
	c.nextID++
	if c.failed {
		return c.nextID
	}
	cmd := params{"id": c.nextID, "method": method}
	if sid != "" {
		cmd["sessionId"] = sid
	}
	if args != nil {
		cmd["params"] = args
	}
	if c.conn.SetWriteDeadline(time.Now().Add(3*time.Second)) != nil || c.conn.WriteJSON(cmd) != nil {
		c.failed = true
	}
	return c.nextID
}

func (c *controller) run(ctx context.Context, s *session) {
	defer func() {
		_ = c.conn.Close()
		if c.client != nil {
			_ = c.client.conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(rb.WorkerSessionEnded, "closed"), time.Now().Add(time.Second))
			_ = c.client.conn.Close()
		}
	}()
	events := make(chan cdpEvent, 4)
	go func() {
		defer close(events)
		c.conn.SetReadLimit(2 * rb.MaxFrameBytes)
		for {
			var event cdpEvent
			if c.conn.ReadJSON(&event) != nil {
				return
			}
			select {
			case events <- event:
			case <-ctx.Done():
				return
			}
		}
	}()

	c.send("", "Browser.setDownloadBehavior", params{"behavior": "deny"})
	c.send("", "Target.setDiscoverTargets", params{"discover": true})
	c.send("", "Target.setAutoAttach", params{
		"autoAttach": true, "flatten": true, "waitForDebuggerOnStart": true,
		"filter": []params{{"type": "page"}, {"exclude": true}},
	})
	c.deadline = time.Now().Add(c.idle)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for !c.failed && time.Now().Before(c.deadline) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.expireFrame()
		case op := <-s.ops:
			if ctx.Err() != nil || !time.Now().Before(c.deadline) {
				op.reply <- errGone
				return
			}
			op.reply <- op.apply(c)
		case e, ok := <-events:
			if !ok || ctx.Err() != nil || !time.Now().Before(c.deadline) {
				return
			}
			c.handle(e)
			if !c.started && !c.failed && len(c.pages) > 0 && c.pages[0].fetchID == 0 {
				c.started = true
				close(s.ready)
			}
		}
	}
}

func (c *controller) handle(e cdpEvent) {
	switch e.Method {
	case "Target.attachedToTarget", "Target.detachedFromTarget", "Target.targetDestroyed", "Target.targetInfoChanged":
		var t struct {
			SessionID string     `json:"sessionId"`
			TargetID  string     `json:"targetId"`
			Info      targetInfo `json:"targetInfo"`
		}
		if json.Unmarshal(e.Params, &t) != nil {
			return
		}
		switch e.Method {
		case "Target.attachedToTarget":
			if t.Info.Type != "page" {
				c.send(t.SessionID, "Runtime.runIfWaitingForDebugger", nil)
				return
			}
			c.configure(&page{targetInfo: t.Info, session: t.SessionID})
		case "Target.targetInfoChanged":
			c.updateInfo(t.Info)
		default:
			c.remove(t.SessionID, t.TargetID)
		}
	case "Page.frameNavigated":
		// An about:blank or previous-document frame does not establish that
		// the new renderer is streaming. Ignore subframe navigations.
		var navigation struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
			} `json:"frame"`
		}
		if c.stream.sid != "" && e.SessionID == c.stream.sid && json.Unmarshal(e.Params, &navigation) == nil &&
			navigation.Frame.ID != "" && navigation.Frame.ParentID == "" {
			c.stream.expectFirstFrame()
		}
	case "Page.loadEventFired", "Page.navigatedWithinDocument":
		// Target.targetInfoChanged may only report the initial URL as
		// title. Read fresh metadata after page scripts have run.
		if p := c.active(); p != nil && p.session == e.SessionID && c.pending == nil && !c.awaiting {
			c.infoID = c.send("", "Target.getTargetInfo", params{"targetId": p.ID})
		}
	case "Fetch.requestPaused":
		c.intercept(e)
	case "Page.screencastFrame":
		c.frame(e)
	case "":
		c.reply(e)
	}
}

func (c *controller) updateInfo(info targetInfo) {
	for _, p := range c.pages {
		if p.ID == info.ID && p.targetInfo != info {
			p.targetInfo = info
			if p == c.active() {
				c.meta()
			}
			return
		}
	}
}

func (c *controller) active() *page {
	if len(c.pages) > 0 {
		p := c.pages[len(c.pages)-1]
		if p.fetchID == 0 {
			return p
		}
	}
	return nil
}

func (c *controller) configure(p *page) {
	c.stopCast()
	c.pages = append(c.pages, p)
	sid := p.session
	c.send(sid, "Page.enable", nil)
	c.send(sid, "Page.setInterceptFileChooserDialog", params{"enabled": true})
	c.send(sid, "Network.enable", nil)
	c.send(sid, "Network.setExtraHTTPHeaders", params{"headers": params{"Accept-Language": c.geo.AcceptLanguage}})
	c.send(sid, "Emulation.setTimezoneOverride", params{"timezoneId": c.geo.Timezone})
	c.send(sid, "Emulation.setLocaleOverride", params{"locale": c.geo.Locale})
	c.metrics(sid)
	// Intercept all local loopback requests before the network stack. Only
	// the exact callback can be fulfilled. The proxy bridge rejects the rest
	// independently, including noncanonical forms of loopback addresses.
	p.fetchID = c.send(sid, "Fetch.enable", params{"patterns": []params{
		{"urlPattern": "http://127.0.0.1:*/*"}, {"urlPattern": "http://localhost:*/*"},
		{"urlPattern": "http://127.0.0.1/*"}, {"urlPattern": "http://localhost/*"},
	}})
}

func (c *controller) reply(e cdpEvent) {
	if e.ID == 0 {
		return
	}
	if e.ID == c.stream.captureID {
		c.snapshot(e)
		return
	}
	if e.ID == c.historyID {
		c.navigateHistory(e)
		return
	}
	if e.ID == c.infoID {
		c.infoID = 0
		var result struct {
			Info targetInfo `json:"targetInfo"`
		}
		if json.Unmarshal(e.Result, &result) == nil {
			c.updateInfo(result.Info)
		}
		return
	}
	for _, p := range c.pages {
		if p.fetchID != e.ID {
			continue
		}
		if len(e.Error) != 0 {
			c.failed = true
			return
		}
		p.fetchID = 0
		c.send(p.session, "Runtime.runIfWaitingForDebugger", nil)
		if p == c.pages[0] && !c.started {
			c.send(p.session, "Page.navigate", params{"url": c.oauth.AuthURL})
		}
		if p == c.active() {
			c.startCast()
		}
		return
	}
}

func (c *controller) remove(sessionID, targetID string) {
	for i, p := range c.pages {
		if p.session != sessionID && p.ID != targetID {
			continue
		}
		active := i == len(c.pages)-1
		if active {
			c.stopCast()
		}
		c.pages = slices.Delete(c.pages, i, i+1)
		switch {
		case len(c.pages) == 0:
			c.failed = true
		case active:
			c.startCast()
		default:
			c.meta()
		}
		return
	}
}

func (c *controller) attach(cl *client) error {
	if !c.started {
		return errUnavailable
	}
	c.detach()
	c.client = cl
	switch {
	case c.pending != nil:
		cl.notify(*c.pending)
	case c.awaiting:
		cl.notify(rb.ServerMessage{Type: "status", Status: "awaiting_chain"})
	default:
		cl.notify(rb.ServerMessage{Type: "status", Status: "ready"})
		c.startCast()
	}
	return nil
}

func (c *controller) detach() {
	if c.client != nil {
		c.stopCast()
		_ = c.client.conn.Close()
		c.client = nil
	}
}

func (c *controller) awaitChain() error {
	if c.awaiting {
		return nil // Idempotent acknowledgement must not extend the grace period.
	}
	if c.codex || c.pending == nil || c.pending.Code == "" {
		return errConflict
	}
	c.pending = nil
	c.awaiting = true
	c.deadline = time.Now().Add(c.grace)
	return nil
}

func (c *controller) navigateOAuth(req rb.NavigateOAuthRequest) error {
	if !c.awaiting || !time.Now().Before(c.deadline) || req.State == c.oauth.State ||
		len(c.pages) == 0 || c.pages[0].fetchID != 0 {
		return errConflict
	}
	for _, p := range c.pages[1:] {
		c.send("", "Target.closeTarget", params{"targetId": p.ID})
	}
	c.pages = c.pages[:1]
	c.oauth, c.codex, c.awaiting = req, true, false
	c.deadline = time.Now().Add(c.idle)
	c.send(c.pages[0].session, "Page.navigate", params{"url": req.AuthURL})
	if c.failed {
		return errUnavailable
	}
	if c.client != nil {
		c.client.notify(rb.ServerMessage{Type: "status", Status: "ready"})
		c.startCast()
	}
	return nil
}
