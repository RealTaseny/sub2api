package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"golang.org/x/time/rate"
)

type pendingSIWCReader interface {
	ListPendingSIWCVerificationAccounts(ctx context.Context) ([]Account, error)
}

type TokenRefreshService struct {
	api     *OAuthRefreshAPI
	cfg     config.TokenRefreshConfig
	rate    *rate.Limiter
	start   sync.Once
	cancel  context.CancelFunc
	ctx     context.Context
	wg      sync.WaitGroup
	afterID int64
}

func NewTokenRefreshService(api *OAuthRefreshAPI, cfg *config.Config) *TokenRefreshService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &TokenRefreshService{api: api, cfg: cfg.TokenRefresh, ctx: ctx, cancel: cancel}
	if s.cfg.ProviderQPS > 0 {
		s.rate = rate.NewLimiter(rate.Limit(s.cfg.ProviderQPS), 1)
	}
	return s
}

func (s *TokenRefreshService) Start() {
	s.start.Do(func() {
		// Recovery is independent of proactive refresh. A request can rotate a
		// token even on an installation that disables background refresh.
		s.wg.Go(func() { s.run(30*time.Second, s.RecoverPendingSIWCVerifications) })
		if s.cfg.Enabled && s.cfg.CheckIntervalMinutes > 0 {
			s.wg.Go(func() { s.run(time.Duration(s.cfg.CheckIntervalMinutes)*time.Minute, s.refreshDueAccounts) })
		}
	})
}

func (s *TokenRefreshService) Stop() {
	s.cancel()
	s.wg.Wait()
}

func (s *TokenRefreshService) run(interval time.Duration, cycle func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := cycle(s.ctx); err != nil && s.ctx.Err() == nil {
			slog.Warn("siwc_refresh_cycle_failed", "reason", infraerrors.Reason(err))
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *TokenRefreshService) RecoverPendingSIWCVerifications(ctx context.Context) error {
	reader, ok := s.api.accountRepo.(pendingSIWCReader)
	if !ok {
		return errors.New("SIWC verification reader not configured")
	}
	pending, err := reader.ListPendingSIWCVerificationAccounts(ctx)
	if err != nil {
		return err
	}
	return s.process(ctx, pending, func(ctx context.Context, account *Account) error {
		_, err := s.api.withAccountLock(ctx, account.ID, "accounts.refresh", func(ctx context.Context, current *Account) (*Account, error) {
			if !siwcAccount(current) || current.ErrorMessage == "chatgpt_client_rejected" || current.GetCredential("siwc_state") != openai.SIWCStateVerifying {
				return current, nil
			}
			return s.api.verifyRotation(ctx, current, true)
		})
		return err
	})
}

func (s *TokenRefreshService) refreshDueAccounts(ctx context.Context) error {
	pager, ok := s.api.accountRepo.(OAuthRefreshCandidatePager)
	if !ok {
		return errors.New("SIWC account pager not configured")
	}
	if s.cfg.CycleTimeoutSeconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(s.cfg.CycleTimeoutSeconds)*time.Second)
		defer cancel()
	}
	opts := OAuthRefreshPageOptions{
		Platforms: []string{PlatformOpenAI}, ActiveOnly: true, RequireRefreshToken: true,
		Limit: min(max(1, s.cfg.CandidatePageSize), 1000),
	}
	window := time.Duration(float64(time.Hour) * s.cfg.RefreshBeforeExpiryHours)
	for ctx.Err() == nil {
		opts.AfterID = s.afterID
		page, err := pager.ListOAuthRefreshCandidatePage(ctx, opts)
		if err != nil {
			return err
		}
		if page == nil || (page.HasMore && page.NextAfterID <= opts.AfterID) {
			return errors.New("invalid SIWC refresh cursor")
		}
		err = s.process(ctx, page.Accounts, func(ctx context.Context, account *Account) error {
			if !siwcReady(account) || !siwcRefreshDue(account, window) {
				return nil
			}
			return s.refreshWithRetry(ctx, account, window)
		})
		if !page.HasMore {
			s.afterID = 0
			return err
		}
		// Keep advancing despite individual account failures so a rejected
		// registration never suspends the other accounts in this pool.
		s.afterID = page.NextAfterID
	}
	return ctx.Err()
}

func (s *TokenRefreshService) refreshWithRetry(ctx context.Context, account *Account, window time.Duration) error {
	for attempt := 0; ; attempt++ {
		if s.rate != nil {
			if err := s.rate.Wait(ctx); err != nil {
				return err
			}
		}
		attemptCtx := ctx
		cancel := func() {}
		if s.cfg.AttemptTimeoutSeconds > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, time.Duration(s.cfg.AttemptTimeoutSeconds)*time.Second)
		}
		_, err := s.api.refresh(attemptCtx, account, window, false, "")
		cancel()
		// Only retry explicit temporary HTTP errors. An ambiguous network
		// result may have consumed the rotating refresh token.
		var upstream *openai.OAuthError
		if !errors.As(err, &upstream) || (upstream.Status < 500 && upstream.Status != 429) || attempt >= s.cfg.MaxRetries {
			return err
		}
		delay := time.Duration(s.cfg.RetryBackoffSeconds) * time.Second << min(attempt, 4)
		if err := waitOAuthRetry(ctx, delay); err != nil {
			return err
		}
	}
}

func (s *TokenRefreshService) process(ctx context.Context, accounts []Account, fn func(context.Context, *Account) error) error {
	var wg sync.WaitGroup
	var first sync.Once
	var firstErr error
	jobs := make(chan *Account)
	for range min(max(s.cfg.ProviderConcurrency, 1), len(accounts)) {
		wg.Go(func() {
			for account := range jobs {
				if err := fn(ctx, account); err != nil {
					first.Do(func() { firstErr = err })
					slog.Warn("siwc_account_refresh_failed", "account_id", account.ID, "reason", infraerrors.Reason(err))
				}
			}
		})
	}
	for i := range accounts {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ctx.Err()
		case jobs <- &accounts[i]:
		}
	}
	close(jobs)
	wg.Wait()
	return firstErr
}
