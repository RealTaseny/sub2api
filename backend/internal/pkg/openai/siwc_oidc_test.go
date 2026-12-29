package openai

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

type oidcRoundTripper func(*http.Request) (*http.Response, error)

func (fn oidcRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

const siwcMetadataJSON = `{"issuer":"https://auth.openai.com","token_endpoint":"https://auth.openai.com/api/accounts/oauth/token","jwks_uri":"https://auth.openai.com/.well-known/jwks.json"}`

func oidcResponse(body string) (*http.Response, error) {
	return &http.Response{Body: io.NopCloser(strings.NewReader(body)), StatusCode: http.StatusOK}, nil
}

func TestSIWCVerifyIDToken(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	public, err := ec.PublicKey.Bytes()
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	rsaKey := map[string]string{"use": "sig", "kty": "RSA", "alg": "RS256", "kid": "rsa", "n": encode(private.N.Bytes()), "e": encode(big.NewInt(int64(private.E)).Bytes())}
	ecKey := map[string]string{"use": "sig", "kty": "EC", "crv": "P-256", "kid": "ec", "x": encode(public[1:33]), "y": encode(public[33:])}
	var discoveries, lookups atomic.Int32
	client := &http.Client{Transport: oidcRoundTripper(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case SIWCIssuer + "/.well-known/openid-configuration":
			discoveries.Add(1)
			return oidcResponse(siwcMetadataJSON)
		case SIWCIssuer + "/.well-known/jwks.json":
			keys := []map[string]string{rsaKey}
			if lookups.Add(1) > 1 {
				keys = append(keys, ecKey)
			}
			raw, err := json.Marshal(map[string]any{"keys": keys})
			require.NoError(t, err)
			return oidcResponse(string(raw))
		default:
			t.Fatalf("unexpected request %v", req.URL)
			return nil, nil
		}
	})}
	ctx := context.Background()
	oidc := new(SIWCOIDC)
	sign := func(kid string, method jwt.SigningMethod, key any, modify map[string]any) string {
		claims := jwt.MapClaims{
			"iss": SIWCIssuer, "aud": []string{"other", "registered"}, "nonce": "attempt",
			"sub": "person-1", "email": "me@example.invalid", "exp": time.Now().Add(10 * time.Minute).Unix(),
		}
		for k, v := range modify {
			if v == nil {
				delete(claims, k)
			} else {
				claims[k] = v
			}
		}
		token := jwt.NewWithClaims(method, claims)
		token.Header["kid"] = kid
		signed, err := token.SignedString(key)
		require.NoError(t, err)
		return signed
	}
	verify := func(raw string) (*SIWCClaims, error) { return oidc.Verify(ctx, client, raw, "registered", "attempt") }
	raw := sign("rsa", jwt.SigningMethodRS256, private, nil)
	identity, err := verify(raw)
	require.NoError(t, err)
	require.Equal(t, "person-1", identity.Subject)
	require.Equal(t, "me@example.invalid", identity.Email)
	_, err = verify(sign("ec", jwt.SigningMethodES256, ec, map[string]any{"aud": "registered", "exp": time.Now().Add(-30 * time.Second).Unix()}))
	require.NoError(t, err)
	require.Equal(t, int32(2), lookups.Load(), "a rotated key must trigger one JWKS refresh")
	require.Equal(t, int32(1), discoveries.Load())
	for _, input := range []map[string]any{
		{"iss": "https://issuer.invalid"}, {"iss": nil}, {"sub": " "}, {"sub": nil}, {"aud": "other"}, {"aud": nil},
		{"exp": nil}, {"nonce": "different"}, {"nonce": nil},
	} {
		_, err = verify(sign("rsa", jwt.SigningMethodRS256, private, input))
		require.ErrorIs(t, err, ErrSIWCInvalidIdentity)
	}
	_, err = verify(sign("rsa", jwt.SigningMethodRS256, private, map[string]any{"exp": time.Now().Add(-2 * time.Minute).Unix()}))
	require.ErrorIs(t, err, ErrSIWCExpiredIdentity)
	var expired *ExpiredSIWCIdentity
	require.ErrorAs(t, err, &expired)
	require.Equal(t, "person-1", expired.Subject)
	for key, value := range map[string]any{"iss": "unknown", "sub": "", "aud": "other", "nonce": "wrong", "nbf": time.Now().Add(time.Hour).Unix()} {
		_, err = verify(sign("rsa", jwt.SigningMethodRS256, private, map[string]any{"exp": time.Now().Add(-time.Hour).Unix(), key: value}))
		require.ErrorIs(t, err, ErrSIWCInvalidIdentity)
	}
	_, err = verify(sign("rsa", jwt.SigningMethodHS256, []byte("not-an-issuer-key"), nil))
	require.ErrorIs(t, err, ErrSIWCInvalidIdentity)
	_, err = verify(sign("rsa", jwt.SigningMethodRS512, private, nil))
	require.ErrorIs(t, err, ErrSIWCInvalidIdentity)
	parts := strings.Split(raw, ".")
	parts[2] = encode(make([]byte, 256))
	_, err = verify(strings.Join(parts, "."))
	require.ErrorIs(t, err, ErrSIWCInvalidIdentity)
	_, err = verify(sign("missing", jwt.SigningMethodRS256, private, nil))
	require.ErrorIs(t, err, ErrSIWCInvalidIdentity)
	require.Equal(t, int32(3), lookups.Load())
	require.Equal(t, int32(1), discoveries.Load())

	unavailable := &http.Client{Transport: oidcRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/.well-known/openid-configuration" {
			return oidcResponse(siwcMetadataJSON)
		}
		return nil, errors.New("network unavailable")
	})}
	_, err = new(SIWCOIDC).Verify(ctx, unavailable, raw, "registered", "attempt")
	require.ErrorIs(t, err, ErrSIWCOIDCUnavailable)
}

func TestSIWCRejectsUntrustedDiscovery(t *testing.T) {
	for _, marker := range []string{"issuer", "token_endpoint", "jwks_uri", "revocation_endpoint"} {
		meta := map[string]string{}
		require.NoError(t, json.Unmarshal([]byte(siwcMetadataJSON), &meta))
		meta[marker] = "https://auth.openai.com@malicious.invalid/token"
		raw, err := json.Marshal(meta)
		require.NoError(t, err)
		client := &http.Client{Transport: oidcRoundTripper(func(req *http.Request) (*http.Response, error) {
			return oidcResponse(string(raw))
		})}
		_, err = new(SIWCOIDC).Discover(context.Background(), client)
		require.ErrorIs(t, err, ErrSIWCOIDCUnavailable)
	}
}
