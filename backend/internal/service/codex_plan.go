package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
)

const codexPlanURL = "https://chatgpt.com/backend-api/wham/usage"

func authorizeCodex(req *http.Request, a *Account) {
	grant := a.codexGrant()
	req.Header.Set("Authorization", "Bearer "+grant.GetCredential("access_token"))
	req.Header.Set("ChatGPT-Account-ID", grant.GetCredential("workspace"))
	req.Header.Set("User-Agent", "Sub2API")
}

type codexWindow struct {
	Percent *float64 `json:"used_percent"`
	Seconds int      `json:"limit_window_seconds"`
	Reset   *int     `json:"reset_at"`
	After   *int     `json:"reset_after_seconds"`
}

func decodeCodexPlan(raw []byte, workspace string, now time.Time) (map[string]any, error) {
	var data struct {
		Workspace string `json:"account_id"`
		Limit     struct {
			Primary   codexWindow `json:"primary_window"`
			Secondary codexWindow `json:"secondary_window"`
		} `json:"rate_limit"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return nil, errCodexUnavailable
	}
	if data.Workspace != "" && data.Workspace != workspace {
		return nil, errCodexIdentity
	}
	snapshot := &SIWCUsageSnapshot{}
	for i, w := range []codexWindow{data.Limit.Primary, data.Limit.Secondary} {
		if w.Percent == nil || *w.Percent < 0 || w.Seconds != 18000 && w.Seconds != 604800 {
			continue
		}
		minutes := w.Seconds / 60
		reset := siwcResetSeconds(now, w.Reset, w.After)
		if i == 0 {
			snapshot.PrimaryWindowMinutes, snapshot.PrimaryUsedPercent, snapshot.PrimaryResetAfterSeconds = &minutes, w.Percent, reset
		} else {
			snapshot.SecondaryWindowMinutes, snapshot.SecondaryUsedPercent, snapshot.SecondaryResetAfterSeconds = &minutes, w.Percent, reset
		}
	}
	if snapshot.Normalize() == nil {
		return nil, infraerrors.New(502, "CODEX_QUOTA_MISSING", "No supported usage windows were returned.")
	}
	return buildSIWCUsageExtraUpdates(snapshot, now), nil
}

func codexPlanClient(proxy string) (*http.Client, error) {
	return httpclient.GetClient(httpclient.Options{ProxyURL: proxy, Timeout: 15 * time.Second})
}

func (s *OpenAIOAuthService) RefreshCodexPlan(ctx context.Context, id int64) (*Account, error) {
	repo, ok := s.refresh.accountRepo.(codexRepository)
	if !ok {
		return nil, errCodexUnavailable
	}
	rejected := ""
	for {
		a, err := s.refresh.codexAccess(ctx, id, rejected)
		if err != nil {
			return nil, err
		}
		proxy, err := s.refresh.proxyURL(ctx, a.ProxyID)
		if err != nil {
			return nil, err
		}
		shared, err := s.planHTTP(proxy)
		if err != nil {
			return nil, errCodexUnavailable
		}
		client := *shared
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, codexPlanURL, nil)
		if err != nil {
			return nil, errCodexUnavailable
		}
		authorizeCodex(req, a)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, errCodexUnavailable
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode == 401 && rejected == "" {
			rejected = a.codexGrant().GetCredential("access_token")
			continue
		}
		if resp.StatusCode == 401 {
			return nil, errCodexLogin
		}
		if resp.StatusCode == 429 {
			return nil, infraerrors.New(429, "CODEX_RATE_LIMIT", "Wait before refreshing Codex usage again.")
		}
		if resp.StatusCode != 200 || err != nil {
			return nil, errCodexUnavailable
		}
		plan, err := decodeCodexPlan(raw, a.codexGrant().GetCredential("workspace"), time.Now())
		if err != nil {
			return nil, err
		}
		applied, err := repo.SaveCodexPlan(ctx, id, a.GetCredentialAsInt64("codex_version"), plan)
		if err != nil {
			return nil, err
		}
		if !applied {
			return nil, errSIWCChanged
		}
		updated, err := s.refresh.accountRepo.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if s.rateLimit != nil {
			if resetAt := exhaustedQuotaResetAtFromMap(plan, time.Now()); resetAt != nil {
				if s.rateLimit.MarkQuotaExhausted(ctx, updated, *resetAt) {
					if reloaded, reloadErr := s.refresh.accountRepo.GetByID(ctx, id); reloadErr == nil && reloaded != nil {
						updated = reloaded
					}
				}
			}
		}
		return updated, nil
	}
}
