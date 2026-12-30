// Package remotebrowser defines the private API shared by Sub2API and remote-browserd.
package remotebrowser

import (
	"crypto/subtle"
	"encoding/binary"
)

const (
	// WorkerSessionEnded is sent only when the browser itself exits. A lost
	// transport or a WS takeover must remain reconnectable.
	WorkerSessionEnded      = 4100
	SecretHeader            = "X-Remote-Browser-Secret"
	SessionsPath            = "/internal/v1/sessions"
	FrameJPEG          byte = 1
	MaxFrameBytes           = 4 << 20
	MaxInputBytes           = 64 << 10
)

func ValidSecret(got, want string) bool {
	return len(want) >= 32 && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (v Viewport) Clamp() Viewport {
	return Viewport{Width: max(800, min(1600, v.Width)), Height: max(600, min(1000, v.Height))}
}

type CreateSessionRequest struct {
	ID             string   `json:"id"`
	AuthURL        string   `json:"auth_url"`
	RedirectURI    string   `json:"redirect_uri"`
	State          string   `json:"state"`
	ProxyURL       string   `json:"proxy_url"`
	Timezone       string   `json:"timezone"`
	Locale         string   `json:"locale"`
	AcceptLanguage string   `json:"accept_language"`
	Viewport       Viewport `json:"viewport"`
	Codex          bool     `json:"codex"`
	ExpiresAt      int64    `json:"expires_at"`
}

type CreateSessionResponse struct {
	ID        string `json:"id"`
	ExpiresAt int64  `json:"expires_at"`
}

type NavigateOAuthRequest struct {
	AuthURL     string `json:"auth_url"`
	RedirectURI string `json:"redirect_uri"`
	State       string `json:"state"`
}

type HealthResponse struct {
	Version         string `json:"version"`
	ChromiumVersion string `json:"chromium_version"`
	ActiveSessions  int    `json:"active_sessions"`
	MaxSessions     int    `json:"max_sessions"`
}

type ClientMessage struct {
	Type       string  `json:"type"`
	Action     string  `json:"action,omitempty"`
	X          float64 `json:"x,omitempty"`
	Y          float64 `json:"y,omitempty"`
	Button     string  `json:"button,omitempty"`
	Buttons    int     `json:"buttons,omitempty"`
	ClickCount int     `json:"click_count,omitempty"`
	DeltaX     float64 `json:"delta_x,omitempty"`
	DeltaY     float64 `json:"delta_y,omitempty"`
	Modifiers  int     `json:"modifiers,omitempty"`
	Key        string  `json:"key,omitempty"`
	Code       string  `json:"code,omitempty"`
	KeyCode    int     `json:"key_code,omitempty"`
	Text       string  `json:"text,omitempty"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	FrameSeq   uint32  `json:"frame_seq,omitempty"`
}

type ServerMessage struct {
	Type   string `json:"type"`
	Status string `json:"status,omitempty"`
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
	HTTPS  bool   `json:"https,omitempty"`
	Popups int    `json:"popups,omitempty"`
	// Private callback fields. Never forward a worker message as-is to a client.
	Code     string `json:"code,omitempty"`
	State    string `json:"state,omitempty"`
	ClientID string `json:"client_id,omitempty"`
	Issuer   string `json:"iss,omitempty"`
	Error    string `json:"error,omitempty"`
}

func EncodeFrame(seq uint32, jpeg []byte) []byte {
	frame := make([]byte, 5+len(jpeg))
	frame[0] = FrameJPEG
	binary.BigEndian.PutUint32(frame[1:5], seq)
	copy(frame[5:], jpeg)
	return frame
}
