package service

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/testutil/siwc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Snapshot copies model the boundary between a scheduler reader and a
// concurrent PostgreSQL writer. Credentials are never mutated through a read.
type siwcTestRepo struct {
	AccountRepository
	mu      sync.Mutex
	account Account
	writes  []string
	deleted bool
}

func (r *siwcTestRepo) GetByID(context.Context, int64) (*Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.deleted {
		return nil, ErrAccountNotFound
	}
	a := r.account
	a.Credentials = maps.Clone(a.Credentials)
	a.Extra = maps.Clone(a.Extra)
	return &a, nil
}

func (r *siwcTestRepo) Delete(context.Context, int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleted = true
	return nil
}

func (r *siwcTestRepo) SIWCReadyVersion(ctx context.Context, id int64) (int64, error) {
	a, err := r.GetByID(ctx, id)
	if err != nil || !siwcReady(a) {
		return 0, err
	}
	return a.GetCredentialAsInt64("_token_version"), nil
}

func (r *siwcTestRepo) ApplyOpenAISIWCCredentials(ctx context.Context, id, version int64, credentials, extra map[string]any) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if id != r.account.ID || version != r.account.GetCredentialAsInt64("_token_version") || credentials["_token_version"] != version+1 {
		return false, nil
	}
	r.account.Credentials = maps.Clone(credentials)
	maps.Copy(r.account.Extra, extra)
	state := r.account.GetCredential("siwc_state")
	r.writes = append(r.writes, state)
	r.account.Status = StatusError
	r.account.Schedulable = false
	r.account.ErrorMessage = state
	if state == openai.SIWCStateReady {
		r.account.Status = StatusActive
		r.account.Schedulable = r.account.Extra["admin_paused"] != true
		r.account.ErrorMessage = ""
	}
	return true, nil
}

func (r *siwcTestRepo) UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged(_ context.Context, id int64, expected map[string]any, proxy *int64, sanitized map[string]any, reason string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id != r.account.ID || !sameProxyID(proxy, r.account.ProxyID) || !reflect.DeepEqual(expected, r.account.Credentials) {
		return false, nil
	}
	if sanitized != nil {
		r.account.Credentials = maps.Clone(sanitized)
	}
	r.account.Status, r.account.ErrorMessage, r.account.Schedulable = StatusError, reason, false
	r.writes = append(r.writes, reason)
	return true, nil
}

func (r *siwcTestRepo) SetOpenAIOAuthErrorIfCredentialsUnchanged(ctx context.Context, id int64, expected map[string]any, proxy *int64, reason string) (bool, error) {
	return r.UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged(ctx, id, expected, proxy, nil, reason)
}

func (r *siwcTestRepo) ListPendingSIWCVerificationAccounts(ctx context.Context) ([]Account, error) {
	a, err := r.GetByID(ctx, 1)
	if err != nil || a.GetCredential("siwc_state") != openai.SIWCStateVerifying {
		return nil, err
	}
	return []Account{*a}, nil
}

func (r *siwcTestRepo) ListOAuthRefreshCandidatePage(ctx context.Context, _ OAuthRefreshPageOptions) (*OAuthRefreshCandidatePage, error) {
	a, err := r.GetByID(ctx, 1)
	if err != nil {
		return nil, err
	}
	return &OAuthRefreshCandidatePage{Accounts: []Account{*a}}, nil
}

type siwcTestSettings struct {
	SettingRepository
	mu   sync.Mutex
	host string
}

func (s *siwcTestSettings) GetValue(_ context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key == SettingKeyOpenAISIWCHostID && s.host != "" {
		return s.host, nil
	}
	return "", ErrSettingNotFound
}
func (s *siwcTestSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{SettingKeyOpenAISiwcAgentNameHint: "Studio"}, nil
}
func (s *siwcTestSettings) EnsureSIWCHostID(_ context.Context, candidate string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == "" {
		s.host = candidate
	}
	return s.host, nil
}

type siwcTestCache struct {
	mu                   sync.Mutex
	payload              string
	lockErr              error
	locks, sets, deletes int
}

func (cache *siwcTestCache) GetAccessToken(context.Context, string) (string, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return cache.payload, nil
}

func (cache *siwcTestCache) SetAccessToken(_ context.Context, _ string, payload string, _ time.Duration) error {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.sets++
	cache.payload = payload
	return nil
}

func (cache *siwcTestCache) DeleteAccessToken(context.Context, string) error {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.deletes++
	cache.payload = ""
	return nil
}

func (cache *siwcTestCache) AcquireRefreshLock(context.Context, string, time.Duration) (string, bool, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.locks++
	return "owner", cache.lockErr == nil, cache.lockErr
}

func (cache *siwcTestCache) ReleaseRefreshLock(_ context.Context, _ string, owner string) error {
	if owner != "owner" {
		return errors.New("wrong owner")
	}
	return nil
}

type siwcTestClient struct {
	exchanges    atomic.Int32
	rotations    atomic.Int32
	revocations  atomic.Int32
	subject      string
	scope        *string
	verifyErr    error
	refreshErr   error
	revokeErr    error
	afterRefresh func()
}

func (c *siwcTestClient) response() *openai.TokenResponse {
	return &openai.TokenResponse{AccessToken: "new-at", RefreshToken: "new-rt", IDToken: "new-id", TokenType: "Bearer", ExpiresIn: 3600, Scope: c.scope}
}
func (c *siwcTestClient) ExchangeCode(_ context.Context, session *openai.OAuthSession, code, issuedID string) (*openai.TokenResponse, error) {
	c.exchanges.Add(1)
	if session.CodeVerifier == "" || session.Nonce == "" || code != "code" || issuedID != "issued" {
		return nil, errors.New("invalid exchange")
	}
	return c.response(), nil
}
func (c *siwcTestClient) RefreshToken(_ context.Context, id, token, _ string) (*openai.TokenResponse, error) {
	c.rotations.Add(1)
	if id != "issued" || token == "" {
		return nil, errors.New("invalid registration")
	}
	if c.afterRefresh != nil {
		c.afterRefresh()
	}
	return c.response(), c.refreshErr
}
func (c *siwcTestClient) VerifyIDToken(_ context.Context, raw, clientID, nonce, _ string) (*openai.SIWCClaims, error) {
	if raw == "" || clientID != "issued" {
		return nil, openai.ErrSIWCInvalidIdentity
	}
	return &openai.SIWCClaims{RegisteredClaims: jwt.RegisteredClaims{Subject: c.subject}, Email: "account@example.invalid", Name: "Account", Nonce: nonce}, c.verifyErr
}
func (c *siwcTestClient) RevokeToken(_ context.Context, id, token, hint, _ string) error {
	if id != "issued" || token != "old-rt" || hint != "refresh_token" {
		return errors.New("incorrect token or registration")
	}
	c.revocations.Add(1)
	return c.revokeErr
}

type siwcFixture struct {
	repo     *siwcTestRepo
	cache    *siwcTestCache
	client   *siwcTestClient
	oauth    *OpenAIOAuthService
	refresh  *OAuthRefreshAPI
	provider *OpenAITokenProvider
}

func newSIWCTest(t *testing.T) *siwcFixture {
	t.Helper()
	cfg := &config.Config{}
	cfg.OpenAI.SIWC.LocalCallbackPort = 1455
	cfg.OpenAI.SIWC.LocalCallbackEnable = true
	scope := openai.SIWCScopes
	client := &siwcTestClient{subject: "subject", scope: &scope}
	cache := &siwcTestCache{}
	repo := &siwcTestRepo{account: Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Extra: map[string]any{"admin_paused": false},
		Credentials: map[string]any{
			"siwc_state": openai.SIWCStateReady, "client_id": "issued", "subject": "subject", "email": "account@example.invalid",
			"ext_agent_host_id": uuid.New().URN(), "scope": scope, "access_token": "old-at", "id_token": "old-id", "refresh_token": "old-rt",
			"expires_at": time.Now().Add(time.Hour).Unix(), "_token_version": int64(1), "model_mapping": map[string]any{"alias": "model"},
		},
	}}
	refresh := NewOAuthRefreshAPI(repo, cache, nil, client, cfg)
	oauth := ProvideOpenAIOAuthService(refresh, NewSettingService(new(siwcTestSettings), cfg), cfg, siwc.NewSessionStore(t))
	return &siwcFixture{repo: repo, cache: cache, client: client, refresh: refresh, oauth: oauth, provider: NewOpenAITokenProvider(repo, cache, refresh)}
}

func (f *siwcFixture) account() *Account {
	account, _ := f.repo.GetByID(context.Background(), 1)
	return account
}

func (f *siwcFixture) begin(t *testing.T, accountID int64, consent bool) (OpenAIExchangeCodeInput, url.Values) {
	t.Helper()
	result, err := f.oauth.GenerateAuthURL(context.Background(), nil, accountID, consent)
	require.NoError(t, err)
	u, err := url.Parse(result.AuthURL)
	require.NoError(t, err)
	q := u.Query()
	require.Equal(t, "http://127.0.0.1:1455/auth/callback", result.RedirectURI)
	require.True(t, result.LocalCallbackEnabled)
	require.NotEmpty(t, q.Get("state"))
	require.NotEqual(t, q.Get("state"), result.SessionID)
	return OpenAIExchangeCodeInput{SessionID: result.SessionID, State: q.Get("state"), Code: "code", ClientID: "issued"}, q
}

func TestSIWCEnrollmentAndOneTimeLoopback(t *testing.T) {
	ctx := context.Background()
	f := newSIWCTest(t)
	input, q := f.begin(t, 0, false)
	require.Equal(t, openai.SIWCDynamicClient, q.Get("client_id"))
	require.Equal(t, "Studio", q.Get("agent_name_hint"))
	host := q.Get("ext_agent_host_id")
	parsed, err := uuid.Parse(host)
	require.NoError(t, err)
	require.Equal(t, uuid.Version(4), parsed.Version())
	invalid := input
	invalid.State = "wrong"
	_, _, err = f.oauth.CompleteNewAccount(ctx, invalid, nil)
	require.ErrorIs(t, err, errSIWCSession)
	require.ErrorIs(t, f.oauth.CompleteLoopback(ctx, invalid), errSIWCSession)
	status, err := f.oauth.SessionStatus(ctx, input.SessionID)
	require.NoError(t, err)
	require.Equal(t, "pending", status)
	require.NoError(t, f.oauth.CompleteLoopback(ctx, input))
	require.ErrorIs(t, f.oauth.CompleteLoopback(ctx, input), errSIWCSession)
	status, err = f.oauth.SessionStatus(ctx, input.SessionID)
	require.NoError(t, err)
	require.Equal(t, "authorized", status)
	claim := OpenAIExchangeCodeInput{SessionID: input.SessionID}
	_, err = f.oauth.CompleteReauth(ctx, 1, claim)
	require.ErrorIs(t, err, errSIWCSession)
	credentials, _, err := f.oauth.CompleteNewAccount(ctx, claim, nil)
	require.NoError(t, err)
	require.Equal(t, "subject", credentials["subject"])
	require.Equal(t, "issued", credentials["client_id"])
	require.Equal(t, host, credentials["ext_agent_host_id"])
	require.Equal(t, openai.SIWCStateReady, credentials["siwc_state"])
	_, _, err = f.oauth.CompleteNewAccount(ctx, claim, nil)
	require.ErrorIs(t, err, errSIWCSession)
	input, q = f.begin(t, 0, false)
	require.Equal(t, host, q.Get("ext_agent_host_id"))
	input.ClientID = ""
	_, _, err = f.oauth.CompleteNewAccount(ctx, input, nil)
	require.ErrorIs(t, err, errSIWCIdentity)
	input, _ = f.begin(t, 0, false)
	input.Error = "access_denied"
	require.Error(t, f.oauth.CompleteLoopback(ctx, input))
	status, err = f.oauth.SessionStatus(ctx, input.SessionID)
	require.NoError(t, err)
	require.Equal(t, "failed", status)
}

func TestSIWCReauthorizationBinding(t *testing.T) {
	ctx := context.Background()
	f := newSIWCTest(t)
	input, q := f.begin(t, 1, true)
	require.Equal(t, "issued", q.Get("client_id"))
	require.Equal(t, "consent", q.Get("prompt"))
	require.Equal(t, "account@example.invalid", q.Get("login_hint"))
	require.False(t, q.Has("agent_name_hint"))
	_, err := f.oauth.CompleteReauth(ctx, 2, input)
	require.ErrorIs(t, err, errSIWCSession)
	input.ClientID = "different"
	_, err = f.oauth.CompleteReauth(ctx, 1, input)
	require.ErrorIs(t, err, errSIWCIdentity)
	input, _ = f.begin(t, 1, false)
	f.client.subject = "different"
	_, err = f.oauth.CompleteReauth(ctx, 1, input)
	require.ErrorIs(t, err, errSIWCIdentity)
	f.client.subject = "subject"
	input, _ = f.begin(t, 1, false)
	f.repo.account.Credentials["_token_version"] = int64(2)
	_, err = f.oauth.CompleteReauth(ctx, 1, input)
	require.ErrorIs(t, err, errSIWCChanged)
	require.Empty(t, f.repo.writes)
	f.repo.account.Extra["admin_paused"] = true
	input, _ = f.begin(t, 1, false)
	input.ClientID = ""
	saved, err := f.oauth.CompleteReauth(ctx, 1, input)
	require.NoError(t, err)
	require.Equal(t, int64(3), saved.GetCredentialAsInt64("_token_version"))
	require.False(t, saved.Schedulable)
	require.Equal(t, "new-at", saved.GetCredential("access_token"))
}

func TestSIWCLegacyAndCrossHostImport(t *testing.T) {
	ctx := context.Background()
	f := newSIWCTest(t)
	f.repo.account.Status = StatusError
	f.repo.account.Credentials = map[string]any{"client_id": "legacy", "siwc_state": openai.SIWCStateReauthRequired}
	f.repo.account.Extra["siwc_migration_state"] = "legacy_codex_enrollment_required"
	input, q := f.begin(t, 1, false)
	require.Equal(t, openai.SIWCDynamicClient, q.Get("client_id"))
	saved, err := f.oauth.CompleteReauth(ctx, 1, input)
	require.NoError(t, err)
	require.Equal(t, "enrolled", saved.Extra["siwc_migration_state"])
	require.True(t, saved.Schedulable)
	_, err = f.oauth.ImportSIWCCredentials(ctx, openai.SIWCDynamicClient, "old-rt", nil)
	require.Error(t, err)
	require.Zero(t, f.client.rotations.Load())
	credentials, err := f.oauth.ImportSIWCCredentials(ctx, "issued", "old-rt", nil)
	require.NoError(t, err)
	require.Equal(t, q.Get("ext_agent_host_id"), credentials["ext_agent_host_id"])
	require.Equal(t, "new-rt", credentials["refresh_token"])
	require.Equal(t, "subject", credentials["subject"])
	require.Equal(t, int32(1), f.client.rotations.Load())
	f.client.scope = nil
	credentials, err = f.oauth.ImportSIWCCredentials(ctx, "issued", "old-rt", nil)
	require.NoError(t, err)
	require.Equal(t, openai.SIWCStateConsentRequired, credentials["siwc_state"])
	f.client.verifyErr = openai.ErrSIWCOIDCUnavailable
	credentials, err = f.oauth.ImportSIWCCredentials(ctx, "issued", "old-rt", nil)
	require.ErrorIs(t, err, errSIWCVerification)
	require.Nil(t, credentials)
}

func TestSIWCRefreshTwoPhaseRecovery(t *testing.T) {
	ctx := context.Background()
	f := newSIWCTest(t)
	f.client.verifyErr = openai.ErrSIWCOIDCUnavailable
	f.repo.account.Extra["admin_paused"] = true
	f.cache.payload = "stale"
	_, err := f.refresh.RefreshAccount(ctx, f.account())
	require.ErrorIs(t, err, errSIWCVerification)
	pending := f.account()
	require.Equal(t, openai.SIWCStateVerifying, pending.GetCredential("siwc_state"))
	require.Equal(t, "new-rt", pending.GetCredential("refresh_token"))
	require.NotNil(t, pending.GetCredentialAsTime("verifying_since"))
	require.False(t, pending.Schedulable)
	require.Empty(t, f.cache.payload)
	_, err = f.provider.GetAccessToken(ctx, pending)
	require.Error(t, err)
	f.client.verifyErr = nil
	sweeper := NewTokenRefreshService(f.refresh, &config.Config{})
	sweeper.Start()
	t.Cleanup(sweeper.Stop)
	require.Eventually(t, func() bool { return siwcReady(f.account()) }, 2*time.Second, 5*time.Millisecond)
	sweeper.Stop()
	verified := f.account()
	require.Empty(t, verified.GetCredential("verifying_since"))
	require.Equal(t, int64(3), verified.GetCredentialAsInt64("_token_version"))
	require.False(t, verified.Schedulable)
	require.Equal(t, []string{"verifying", "ready"}, f.repo.writes)
	require.Equal(t, int32(1), f.client.rotations.Load())
}

func TestSIWCPendingVerificationExpiredIdentity(t *testing.T) {
	for _, tc := range []struct {
		subject       string
		rejected      bool
		wantRotations int32
		state         string
	}{
		{"subject", false, 1, "ready"},
		{"different", false, 0, "reauth_required"},
		{"subject", true, 0, "verifying"},
	} {
		t.Run(tc.subject+"-"+tc.state, func(t *testing.T) {
			f := newSIWCTest(t)
			f.repo.account.Credentials["siwc_state"] = "verifying"
			f.repo.account.Status = StatusError
			if tc.rejected {
				f.repo.account.ErrorMessage = "chatgpt_client_rejected"
			}
			f.client.verifyErr = &openai.ExpiredSIWCIdentity{Subject: tc.subject}
			f.client.afterRefresh = func() { f.client.verifyErr = nil }
			sweeper := NewTokenRefreshService(f.refresh, new(config.Config))
			defer sweeper.Stop()
			err := sweeper.RecoverPendingSIWCVerifications(t.Context())
			if tc.state == "reauth_required" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.wantRotations, f.client.rotations.Load())
			require.Equal(t, tc.state, f.account().GetCredential("siwc_state"))
		})
	}
}

func TestSIWCRefreshPersistsAfterCancellation(t *testing.T) {
	f := newSIWCTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.client.afterRefresh = cancel
	_, err := f.refresh.RefreshAccount(ctx, f.account())
	require.ErrorIs(t, err, errSIWCVerification)
	require.Equal(t, openai.SIWCStateVerifying, f.account().GetCredential("siwc_state"))
	require.Equal(t, "new-rt", f.account().GetCredential("refresh_token"))
}

func TestSIWCRefreshErrors(t *testing.T) {
	ctx := context.Background()
	for code := range openai.SIWCTerminalRefreshErrors {
		t.Run(code, func(t *testing.T) {
			f := newSIWCTest(t)
			f.client.refreshErr = &openai.OAuthError{Status: 400, Code: code}
			f.repo.account.Extra["admin_paused"] = true
			_, err := f.refresh.RefreshAccount(ctx, f.account())
			require.Error(t, err)
			current := f.account()
			require.Equal(t, openai.SIWCStateReauthRequired, current.GetCredential("siwc_state"))
			require.Equal(t, StatusError, current.Status)
			require.False(t, current.Schedulable)
			require.Equal(t, true, current.Extra["admin_paused"])
			require.Equal(t, int64(2), current.GetCredentialAsInt64("_token_version"))
			require.Equal(t, 1, f.cache.deletes)
			for _, key := range []string{"access_token", "refresh_token", "id_token", "scope", "expires_at", "earliest_refresh_at"} {
				require.NotContains(t, current.Credentials, key)
			}
		})
	}
	t.Run("invalid_client", func(t *testing.T) {
		f := newSIWCTest(t)
		before := f.account()
		f.client.refreshErr = &openai.OAuthError{Status: 401, Code: "invalid_client"}
		_, err := f.refresh.RefreshAccount(ctx, before)
		require.Equal(t, "chatgpt_client_rejected", infraerrors.Reason(err))
		require.Equal(t, before.Credentials, f.account().Credentials)
		require.Equal(t, StatusError, f.account().Status)
		require.Equal(t, 1, f.cache.deletes)
	})
	for _, failure := range []error{errors.New("network"), &openai.OAuthError{Status: 503, Code: "invalid_grant"}} {
		f := newSIWCTest(t)
		f.client.refreshErr = failure
		_, err := f.refresh.RefreshAccount(ctx, f.account())
		require.Error(t, err)
		require.Empty(t, f.repo.writes)
		require.Zero(t, f.cache.deletes)
	}
	t.Run("race", func(t *testing.T) {
		f := newSIWCTest(t)
		f.client.refreshErr = &openai.OAuthError{Status: 400, Code: "invalid_grant"}
		f.client.afterRefresh = func() {
			f.repo.account.Credentials["_token_version"] = int64(5)
			f.repo.account.Credentials["refresh_token"] = "concurrent"
		}
		recovered, err := f.refresh.RefreshAccount(ctx, f.account())
		require.NoError(t, err)
		require.Equal(t, "concurrent", recovered.GetCredential("refresh_token"))
		require.Empty(t, f.repo.writes)
	})
	t.Run("sub mismatch", func(t *testing.T) {
		f := newSIWCTest(t)
		f.client.subject = "another"
		_, err := f.refresh.RefreshAccount(ctx, f.account())
		require.Error(t, err)
		require.Equal(t, openai.SIWCStateReauthRequired, f.account().GetCredential("siwc_state"))
		require.NotContains(t, f.account().Credentials, "refresh_token")
	})
	t.Run("scope not granted", func(t *testing.T) {
		f := newSIWCTest(t)
		scope := "openid chatgpt.tokens.use.direct.extra"
		f.client.scope = &scope
		refreshed, err := f.refresh.RefreshAccount(ctx, f.account())
		require.NoError(t, err)
		require.Equal(t, openai.SIWCStateConsentRequired, refreshed.GetCredential("siwc_state"))
		require.False(t, refreshed.Schedulable)
		require.Empty(t, f.cache.payload)
	})
}

func TestSIWCManualBackgroundAnd401ShareRotation(t *testing.T) {
	f := newSIWCTest(t)
	f.repo.account.Credentials["expires_at"] = time.Now().Add(-time.Minute).Unix()
	a := f.account()
	ctx := context.Background()
	f.cache.lockErr = errors.New("redis unavailable")
	_, err := f.refresh.RefreshAccount(ctx, a)
	require.Equal(t, "SIWC_LOCK_UNAVAILABLE", infraerrors.Reason(err))
	require.Zero(t, f.client.rotations.Load())
	f.cache.lockErr = nil
	worker := NewTokenRefreshService(f.refresh, &config.Config{})
	defer worker.Stop()
	var wg sync.WaitGroup
	var failures atomic.Int32
	for i := range 20 {
		wg.Go(func() {
			var err error
			switch i {
			case 0:
				err = worker.refreshDueAccounts(ctx)
			case 1:
				_, err = f.refresh.RefreshAccount(ctx, a)
			default:
				_, err = f.provider.ForceRefreshAccessToken(ctx, a, "old-at")
			}
			// During the second phase a reader may observe a non-routable
			// snapshot; it must not issue another rotation or use the old token.
			if err != nil && !errors.Is(err, ErrSIWCNotReady) {
				failures.Add(1)
			}
		})
	}
	wg.Wait()
	require.Zero(t, failures.Load())
	require.Equal(t, int32(1), f.client.rotations.Load())
	require.Equal(t, []string{"verifying", "ready"}, f.repo.writes)
	require.Empty(t, f.refresh.localLocks)
}

func TestSIWCReadOnlyAndVersionedCache(t *testing.T) {
	ctx := context.Background()
	f := newSIWCTest(t)
	original := f.account()
	token, err := f.provider.GetAccessTokenReadOnly(ctx, original)
	require.NoError(t, err)
	require.Equal(t, "old-at", token)
	f.repo.account.Credentials["expires_at"] = time.Now().Add(-time.Minute).Unix()
	token, err = f.provider.GetAccessTokenReadOnly(ctx, original)
	require.Error(t, err)
	require.Empty(t, token)
	require.Zero(t, f.cache.locks)
	require.Zero(t, f.cache.sets)
	require.Zero(t, f.cache.deletes)
	require.Empty(t, f.repo.writes)
	f.repo.account.Credentials["expires_at"] = time.Now().Add(30 * time.Second).Unix()
	f.repo.account.Credentials["earliest_refresh_at"] = time.Now().Add(20 * time.Second).Unix()
	token, err = f.provider.GetAccessToken(ctx, original)
	require.NoError(t, err)
	require.Equal(t, "old-at", token)
	require.Zero(t, f.client.rotations.Load())
	f.repo.account.Credentials["expires_at"] = time.Now().Add(time.Hour).Unix()
	_, err = f.provider.GetAccessToken(ctx, original)
	require.NoError(t, err)
	latePayload := f.cache.payload
	require.NotEmpty(t, latePayload)
	f.repo.account.Credentials["_token_version"] = int64(8)
	f.repo.account.Credentials["access_token"] = "latest-at"
	token, err = f.provider.GetAccessTokenReadOnly(ctx, original)
	require.NoError(t, err)
	require.Equal(t, "latest-at", token)
	f.repo.account.Credentials["siwc_state"] = openai.SIWCStateVerifying
	f.cache.payload = latePayload
	token, err = f.provider.GetAccessToken(ctx, original)
	require.Error(t, err)
	require.Empty(t, token)
	require.Zero(t, f.client.rotations.Load())
}

func TestSIWCRevokeAndDelete(t *testing.T) {
	ctx := context.Background()
	f := newSIWCTest(t)
	original := f.account()
	require.NoError(t, f.oauth.RevokeAccountTokens(ctx, original, false))
	cleared := f.account()
	for _, key := range []string{"access_token", "refresh_token", "id_token", "expires_at", "earliest_refresh_at", "scope"} {
		require.NotContains(t, cleared.Credentials, key)
	}
	for _, key := range []string{"subject", "client_id", "email", "model_mapping"} {
		require.Equal(t, original.Credentials[key], cleared.Credentials[key])
	}
	_, q := f.begin(t, 1, false)
	require.Equal(t, "issued", q.Get("client_id"))
	require.Equal(t, "account@example.invalid", q.Get("login_hint"))
	require.NoError(t, f.oauth.RevokeAccountTokens(ctx, cleared, true))
	for _, key := range []string{"client_id", "subject", "name", "email", "ext_agent_host_id"} {
		require.NotContains(t, f.account().Credentials, key)
	}
	_, q = f.begin(t, 1, false)
	require.Equal(t, openai.SIWCDynamicClient, q.Get("client_id"))
	require.Equal(t, int32(1), f.client.revocations.Load())
	require.Equal(t, 2, f.cache.deletes)

	f = newSIWCTest(t)
	f.client.revokeErr = &openai.OAuthError{Code: "invalid_client", Status: 400}
	admin := &adminServiceImpl{accountRepo: f.repo, openaiOAuthService: f.oauth}
	require.NoError(t, admin.DeleteAccount(ctx, 1))
	require.True(t, f.repo.deleted)
	require.Equal(t, int32(1), f.client.revocations.Load())
	require.NotContains(t, f.repo.account.Credentials, "refresh_token")
}

func TestSIWCScopedMutationsRecheckGroupAfterLock(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		permissions                 []string
		full, move, revoke, allowed bool
	}{
		{"refresh", []string{"accounts.refresh"}, false, false, false, true},
		{"delete", []string{"accounts.delete"}, false, false, true, true},
		{"moved before refresh", []string{"accounts.refresh"}, false, true, false, false},
		{"moved before delete", []string{"accounts.delete"}, false, true, true, false},
		{"refresh cannot revoke", []string{"accounts.refresh"}, false, false, true, false},
		{"delete cannot refresh", []string{"accounts.delete"}, false, false, false, false},
		{"full administrator", nil, true, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSIWCTest(t)
			f.repo.account.GroupIDs = []int64{8}
			snapshot := f.account()
			principal := &adminaccess.Principal{Policy: adminaccess.Policy{FullAccess: tc.full, Rules: []adminaccess.Rule{{
				Permissions: tc.permissions, GroupIDs: []int64{8}, Platforms: []string{PlatformOpenAI}, AccountTypes: []string{AccountTypeOAuth},
			}}}}
			ctx := adminaccess.WithPrincipal(t.Context(), principal)
			if tc.move {
				f.repo.account.GroupIDs = []int64{9}
			}
			var err error
			if tc.revoke {
				err = f.oauth.RevokeAccountTokens(ctx, snapshot, true)
			} else {
				_, err = f.refresh.RefreshAccount(ctx, snapshot)
			}
			if !tc.allowed {
				require.ErrorIs(t, err, ErrAccountNotFound)
				require.Empty(t, f.repo.writes)
				require.Zero(t, f.client.rotations.Load())
				require.Zero(t, f.client.revocations.Load())
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, f.repo.writes)
			require.Equal(t, int32(1), f.client.rotations.Load()+f.client.revocations.Load())
		})
	}
}

type siwcLoginProxies struct {
	ProxyRepository
	proxy Proxy
}

func (p *siwcLoginProxies) GetByID(_ context.Context, id int64) (*Proxy, error) {
	if p.proxy.ID != id {
		return nil, ErrProxyNotFound
	}
	value := p.proxy
	return &value, nil
}

func TestSIWCInteractiveLoginRechecksBoundProxy(t *testing.T) {
	for _, tc := range []string{"same", "disabled", "expired", "replaced", "different-account-proxy"} {
		t.Run(tc, func(t *testing.T) {
			f := newSIWCTest(t)
			proxies := &siwcLoginProxies{proxy: Proxy{ID: 14, Protocol: "http", Host: "proxy.invalid", Port: 3128, Status: StatusActive, Username: "admin", Password: "secret"}}
			f.refresh.proxyRepo = proxies
			f.repo.account.ProxyID = &proxies.proxy.ID
			input, params := f.begin(t, 1, false)
			require.NotContains(t, params.Encode(), "proxy.invalid")
			require.NotContains(t, params.Encode(), "secret")
			switch tc {
			case "disabled":
				proxies.proxy.Status = StatusDisabled
			case "expired":
				past := time.Now().Add(-time.Hour)
				proxies.proxy.ExpiresAt = &past
			case "replaced":
				proxies.proxy.Host = "other.invalid"
			case "different-account-proxy":
				f.repo.account.ProxyID = nil
			}
			_, err := f.oauth.CompleteReauth(t.Context(), 1, input)
			if tc == "same" {
				require.NoError(t, err)
				require.Equal(t, int32(1), f.client.exchanges.Load())
				return
			}
			require.Error(t, err)
			require.Empty(t, f.repo.writes)
			require.Zero(t, f.client.exchanges.Load())
		})
	}
}
