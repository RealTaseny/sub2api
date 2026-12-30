package openai

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"
)

const CodexClientID = "app_EMoamEEZ73f0CkXaXp7hrann"

const SessionTTL = 15 * time.Minute

// OAuthSession is never sent to the browser or stored in the scheduler cache.
// The original account binding survives the transition from pending to authorized.
type OAuthSession struct {
	AdminUserID          int64
	AuthURL              string
	Codex                bool
	ExpectedCodexVersion int64
	State                string
	Nonce                string
	CodeVerifier         string
	ClientID             string
	ExtAgentHostID       string
	AccountID            int64
	ExpectedClientID     string
	ExpectedSubject      string
	ExpectedTokenVersion int64
	RedirectURI          string
	ProxyID              *int64
	ProxyURL             string
	Consent              bool
	CreatedAt            time.Time
}

func GenerateState() string {
	var value [32]byte
	_, _ = rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

func GenerateCodeVerifier() string {
	var value [64]byte
	_, _ = rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

func GenerateCodeChallenge(verifier string) string {
	hash := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}
