package openai

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/sync/singleflight"
)

var (
	// Discovery/JWKS transport outages must never erase a rotated refresh token.
	ErrSIWCOIDCUnavailable = errors.New("OpenAI OIDC discovery or key set unavailable")
	ErrSIWCInvalidIdentity = errors.New("invalid OpenAI ID token")
	ErrSIWCExpiredIdentity = errors.New("expired OpenAI ID token")
)

// ExpiredSIWCIdentity retains only the subject of a signed identity that met
// every constraint except expiry. It never grants permission to use a token.
type ExpiredSIWCIdentity struct{ Subject string }

func (e *ExpiredSIWCIdentity) Error() string { return ErrSIWCExpiredIdentity.Error() }
func (e *ExpiredSIWCIdentity) Unwrap() error { return ErrSIWCExpiredIdentity }

type SIWCClaims struct {
	jwt.RegisteredClaims
	EmailVerified bool `json:"email_verified"`
	Auth          struct {
		AccountID string `json:"chatgpt_account_id"`
	} `json:"https://api.openai.com/auth"`
	Nonce string `json:"nonce"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type SIWCMetadata struct {
	Issuer             string `json:"issuer"`
	TokenEndpoint      string `json:"token_endpoint"`
	JWKSURI            string `json:"jwks_uri"`
	RevocationEndpoint string `json:"revocation_endpoint"`
}

type signingKey struct {
	key crypto.PublicKey
	alg string
}

type SIWCOIDC struct {
	mu         sync.RWMutex
	fetch      singleflight.Group
	metadata   SIWCMetadata
	discovered time.Time
	keys       map[string]signingKey
	loaded     time.Time
}

func trustedEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	return err == nil && u.Scheme == "https" && u.Host == "auth.openai.com" && u.User == nil && u.Fragment == ""
}

func fetchOIDCJSON(ctx context.Context, client *http.Client, endpoint string, result any) error {
	if !trustedEndpoint(endpoint) {
		return ErrSIWCOIDCUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ErrSIWCOIDCUnavailable
	}
	resp, err := client.Do(req)
	if err != nil {
		return ErrSIWCOIDCUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ErrSIWCOIDCUnavailable
	}
	const maxSize = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil || len(data) > maxSize || json.Unmarshal(data, result) != nil {
		return ErrSIWCOIDCUnavailable
	}
	return nil
}

func (o *SIWCOIDC) Discover(ctx context.Context, client *http.Client) (SIWCMetadata, error) {
	o.mu.RLock()
	meta, ts := o.metadata, o.discovered
	o.mu.RUnlock()
	if time.Since(ts) < time.Hour {
		return meta, nil
	}
	_, err, _ := o.fetch.Do("discovery", func() (any, error) {
		o.mu.RLock()
		current := o.discovered
		o.mu.RUnlock()
		if current != ts {
			return nil, nil
		}
		var next SIWCMetadata
		if err := fetchOIDCJSON(ctx, client, SIWCIssuer+"/.well-known/openid-configuration", &next); err != nil {
			return nil, err
		}
		if next.Issuer != SIWCIssuer || !trustedEndpoint(next.JWKSURI) || !trustedEndpoint(next.TokenEndpoint) ||
			(next.RevocationEndpoint != "" && !trustedEndpoint(next.RevocationEndpoint)) {
			return nil, ErrSIWCOIDCUnavailable
		}
		o.mu.Lock()
		o.metadata, o.discovered = next, time.Now()
		o.mu.Unlock()
		return nil, nil
	})
	if err != nil {
		return SIWCMetadata{}, err
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.metadata, nil
}

type siwcJWK struct {
	Kid, Kty, Use, Alg, N, E, Crv, X, Y string
}

func (k siwcJWK) parse() (signingKey, bool) {
	if k.Kid == "" || (k.Use != "" && k.Use != "sig") {
		return signingKey{}, false
	}
	decode := base64.RawURLEncoding.DecodeString
	switch k.Kty {
	case "RSA":
		n, nErr := decode(k.N)
		e, eErr := decode(k.E)
		if nErr != nil || eErr != nil || len(n) > 1024 || len(e) > 4 {
			return signingKey{}, false
		}
		modulus := new(big.Int).SetBytes(n)
		exponent := new(big.Int).SetBytes(e).Int64()
		if modulus.BitLen() < 2048 || modulus.Bit(0) != 1 || exponent < 3 || exponent > 1<<31-1 || exponent%2 == 0 {
			return signingKey{}, false
		}
		return signingKey{key: &rsa.PublicKey{N: modulus, E: int(exponent)}, alg: k.Alg}, true
	case "EC":
		var curve elliptic.Curve
		var alg string
		switch k.Crv {
		case "P-256":
			curve, alg = elliptic.P256(), "ES256"
		case "P-384":
			curve, alg = elliptic.P384(), "ES384"
		case "P-521":
			curve, alg = elliptic.P521(), "ES512"
		default:
			return signingKey{}, false
		}
		x, xErr := decode(k.X)
		y, yErr := decode(k.Y)
		size := (curve.Params().BitSize + 7) / 8
		if xErr != nil || yErr != nil || len(x) != size || len(y) != size || (k.Alg != "" && k.Alg != alg) {
			return signingKey{}, false
		}
		key, err := ecdsa.ParseUncompressedPublicKey(curve, append(append([]byte{4}, x...), y...))
		return signingKey{key: key, alg: alg}, err == nil
	}
	return signingKey{}, false
}

func (o *SIWCOIDC) refreshKeys(ctx context.Context, client *http.Client, previous time.Time) error {
	_, err, _ := o.fetch.Do("jwks", func() (any, error) {
		o.mu.RLock()
		current := o.loaded
		o.mu.RUnlock()
		if current != previous {
			return nil, nil
		}
		meta, err := o.Discover(ctx, client)
		if err != nil {
			return nil, err
		}
		var set struct{ Keys []siwcJWK }
		if err := fetchOIDCJSON(ctx, client, meta.JWKSURI, &set); err != nil {
			return nil, err
		}
		keys := make(map[string]signingKey)
		for _, candidate := range set.Keys {
			if key, ok := candidate.parse(); ok {
				if _, exists := keys[candidate.Kid]; exists {
					return nil, ErrSIWCOIDCUnavailable
				}
				keys[candidate.Kid] = key
			}
		}
		if len(keys) == 0 {
			return nil, ErrSIWCOIDCUnavailable
		}
		o.mu.Lock()
		o.keys, o.loaded = keys, time.Now()
		o.mu.Unlock()
		return nil, nil
	})
	return err
}

func (o *SIWCOIDC) key(ctx context.Context, client *http.Client, token *jwt.Token) (any, error) {
	kid, _ := token.Header["kid"].(string)
	if kid == "" {
		return nil, ErrSIWCInvalidIdentity
	}
	o.mu.RLock()
	key, ts := o.keys[kid], o.loaded
	o.mu.RUnlock()
	// One regular lookup and at most one forced refresh for a newly rotated kid.
	if time.Since(ts) >= time.Hour {
		if err := o.refreshKeys(ctx, client, ts); err != nil {
			return nil, err
		}
		o.mu.RLock()
		key, ts = o.keys[kid], o.loaded
		o.mu.RUnlock()
	}
	if key.key == nil {
		if err := o.refreshKeys(ctx, client, ts); err != nil {
			return nil, err
		}
		o.mu.RLock()
		key = o.keys[kid]
		o.mu.RUnlock()
	}
	if key.key == nil || (key.alg != "" && key.alg != token.Method.Alg()) {
		return nil, ErrSIWCInvalidIdentity
	}
	return key.key, nil
}

// Verify validates identity only. Permission to send inference traffic comes
// from the token endpoint's granted scopes, never from an unverified JWT.
func (o *SIWCOIDC) Verify(ctx context.Context, client *http.Client, raw, clientID, nonce string) (*SIWCClaims, error) {
	if raw == "" || clientID == "" || clientID == SIWCDynamicClient {
		return nil, ErrSIWCInvalidIdentity
	}
	claims := new(SIWCClaims)
	token, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		return o.key(ctx, client, token)
	}, jwt.WithValidMethods([]string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "PS256", "PS384", "PS512"}),
		jwt.WithIssuer(SIWCIssuer), jwt.WithAudience(clientID), jwt.WithExpirationRequired(),
		jwt.WithLeeway(time.Minute), jwt.WithStrictDecoding())
	if errors.Is(err, ErrSIWCOIDCUnavailable) {
		return nil, ErrSIWCOIDCUnavailable
	}
	if strings.TrimSpace(claims.Subject) == "" || (nonce != "" && subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1) {
		return nil, ErrSIWCInvalidIdentity
	}
	if errors.Is(err, jwt.ErrTokenExpired) && !errors.Is(err, jwt.ErrTokenInvalidIssuer) &&
		!errors.Is(err, jwt.ErrTokenInvalidAudience) && !errors.Is(err, jwt.ErrTokenNotValidYet) &&
		!errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		return nil, &ExpiredSIWCIdentity{Subject: claims.Subject}
	}
	if err != nil || token == nil || !token.Valid {
		return nil, ErrSIWCInvalidIdentity
	}
	return claims, nil
}
