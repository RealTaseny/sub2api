package remotebrowserd

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
)

const capturedHTML = `<!doctype html><meta charset="utf-8"><title>Authorization</title><p>Authorization received. Verifying…</p>`

func callback(raw string, oauth rb.NavigateOAuthRequest) *rb.ServerMessage {
	// The registered redirect is canonical and contains no query or fragment.
	// Compare it verbatim, excluding userinfo, encoded paths and port aliases.
	base, query, ok := strings.Cut(raw, "?")
	if !ok || base != oauth.RedirectURI || len(raw) > 16384 || strings.Contains(raw, "#") {
		return nil
	}
	q, err := url.ParseQuery(query)
	if err != nil || q.Get("state") != oauth.State || oauth.State == "" {
		return nil
	}
	for _, field := range []string{"state", "code", "error", "iss", "client_id"} {
		if len(q[field]) > 1 {
			return nil
		}
	}
	if (q.Get("code") == "") == (q.Get("error") == "") {
		return nil
	}
	return &rb.ServerMessage{
		Type: "oauth_callback", State: oauth.State, Code: q.Get("code"),
		ClientID: q.Get("client_id"), Issuer: q.Get("iss"), Error: q.Get("error"),
	}
}

func (c *controller) intercept(e cdpEvent) {
	var paused struct {
		RequestID string `json:"requestId"`
		Request   struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
		ResourceType string `json:"resourceType"`
	}
	if json.Unmarshal(e.Params, &paused) != nil || paused.RequestID == "" {
		c.failed = true
		return
	}
	msg := callback(paused.Request.URL, c.oauth)
	if msg == nil || c.pending != nil || c.awaiting || paused.Request.Method != "GET" || paused.ResourceType != "Document" {
		c.send(e.SessionID, "Fetch.failRequest", params{"requestId": paused.RequestID, "errorReason": "BlockedByClient"})
		return
	}
	c.send(e.SessionID, "Fetch.fulfillRequest", params{
		"requestId": paused.RequestID, "responseCode": 200,
		"responseHeaders": []params{
			{"name": "Content-Type", "value": "text/html; charset=utf-8"},
			{"name": "Cache-Control", "value": "no-store"},
			{"name": "Content-Security-Policy", "value": "default-src 'none'"},
			{"name": "Referrer-Policy", "value": "no-referrer"},
		},
		"body": base64.StdEncoding.EncodeToString([]byte(capturedHTML)),
	})
	// Freeze interaction and do not stream the callback page. The grant is
	// private to the API until explicitly acknowledged or the session expires.
	c.stopCast()
	c.pending = msg
	c.deadline = time.Now().Add(c.idle)
	if c.client != nil {
		c.client.notify(*msg)
	}
}

func (c *controller) meta() {
	p := c.active()
	if c.client == nil || p == nil || c.pending != nil || c.awaiting {
		return
	}
	msg := rb.ServerMessage{Type: "meta", Popups: len(c.pages) - 1}
	u, err := url.Parse(p.URL)
	if err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" &&
		u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" {
		msg.HTTPS = u.Scheme == "https"
		msg.URL = u.Scheme + "://" + u.Host + u.EscapedPath()
		if len(msg.URL) > 2048 || strings.Contains(msg.URL, c.oauth.State) {
			msg.URL = u.Scheme + "://" + u.Host
		}
		// Until document.title is available Chrome may use the complete
		// navigation URL as its title, including sensitive OAuth parameters.
		if len(p.Title) <= 256 && !strings.ContainsAny(p.Title, "?#&=\r\n") && !strings.Contains(p.Title, c.oauth.State) {
			msg.Title = p.Title
		}
	}
	c.client.notify(msg)
}
