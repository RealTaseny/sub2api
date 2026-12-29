//go:build unit

package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A repository boundary returns fresh objects. This keeps accidental plaintext
// writes visible and exercises the same encrypt/decrypt path as the scheduler.
type probeMonitorRepo struct {
	ChannelMonitorRepository
	stored  ChannelMonitor
	rows    []*ChannelMonitorHistoryRow
	checked int64
}

func (r *probeMonitorRepo) Create(_ context.Context, m *ChannelMonitor) error {
	m.ID = 7
	r.stored = *m
	return nil
}
func (r *probeMonitorRepo) Update(_ context.Context, m *ChannelMonitor) error {
	r.stored = *m
	return nil
}
func (r *probeMonitorRepo) GetByID(_ context.Context, id int64) (*ChannelMonitor, error) {
	if id != r.stored.ID {
		return nil, ErrChannelMonitorNotFound
	}
	clone := r.stored
	return &clone, nil
}
func (r *probeMonitorRepo) InsertHistoryBatch(_ context.Context, rows []*ChannelMonitorHistoryRow) error {
	r.rows = rows
	return nil
}
func (r *probeMonitorRepo) MarkChecked(_ context.Context, id int64, _ time.Time) error {
	r.checked = id
	return nil
}

type probeTransport func(req *http.Request) (*http.Response, error)

func (f probeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func newProbeMonitor(t *testing.T, handler probeTransport) (*ChannelMonitorService, *probeMonitorRepo, ChannelMonitorCreateParams) {
	t.Helper()
	originalHTTP, originalPing := monitorHTTPClient, monitorPingHTTPClient
	monitorHTTPClient = &http.Client{Transport: handler}
	monitorPingHTTPClient = &http.Client{Transport: handler}
	t.Cleanup(func() { monitorHTTPClient = originalHTTP; monitorPingHTTPClient = originalPing })
	repo := &probeMonitorRepo{}
	svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
	svc.SetRuntimeReader(channelMonitorRuntimeStub{rt: ChannelMonitorRuntime{Enabled: true, Mode: ChannelMonitorModeV1}})
	return svc, repo, ChannelMonitorCreateParams{
		Name: "OpenAI probe", Provider: MonitorProviderOpenAI, APIMode: MonitorAPIModeChatCompletions,
		CheckMode: MonitorCheckModeProbe, Endpoint: "https://8.8.8.8/relay/v1/", APIKey: " test-key ",
		PrimaryModel: "gpt-5.4", ExtraModels: []string{" gpt-5.4-mini ", "gpt-5.4-mini"},
		IntervalSeconds: 60, Enabled: true,
	}
}

func TestChannelMonitorOpenAIProbe(t *testing.T) {
	for _, mode := range []string{MonitorAPIModeChatCompletions, MonitorAPIModeResponses} {
		t.Run(mode, func(t *testing.T) {
			path := providerOpenAIPath
			if mode == MonitorAPIModeResponses {
				path = providerOpenAIResponsesPath
			}
			var head, post atomic.Int64
			svc, repo, params := newProbeMonitor(t, func(req *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				if req.Method == http.MethodHead {
					head.Add(1)
					if req.Header.Get("Authorization") != "" || strings.Trim(req.URL.Path, "/") != "" {
						return nil, fmt.Errorf("unexpected ping credentials or path")
					}
					rec.WriteHeader(http.StatusOK)
					return rec.Result(), nil
				}
				post.Add(1)
				if req.Method != http.MethodPost || req.URL.Path != "/relay"+path || req.Header.Get("Authorization") != "Bearer new-key" {
					return nil, fmt.Errorf("unexpected probe request")
				}
				req.URL.Path = path
				(&openAICaptureHandler{responsesLeadingReasoning: true}).ServeHTTP(rec, req)
				return rec.Result(), nil
			})
			ctx := context.Background()
			params.APIMode = mode
			created, err := svc.Create(ctx, params)
			require.NoError(t, err)
			require.Equal(t, "NEW:test-key", repo.stored.APIKey)
			require.Equal(t, "test-key", created.APIKey)
			require.Equal(t, "https://8.8.8.8/relay/v1", created.Endpoint)
			key := " new-key "
			updated, err := svc.Update(ctx, created.ID, ChannelMonitorUpdateParams{APIKey: &key})
			require.NoError(t, err)
			require.Equal(t, "NEW:new-key", repo.stored.APIKey)
			require.Equal(t, "new-key", updated.APIKey)
			results, err := svc.RunCheck(ctx, created.ID)
			require.NoError(t, err)
			require.Len(t, results, 2)
			require.Len(t, repo.rows, 2)
			require.Equal(t, created.ID, repo.checked)
			require.Equal(t, int64(1), head.Load())
			require.Equal(t, int64(2), post.Load())
			for i, model := range []string{created.PrimaryModel, created.ExtraModels[0]} {
				require.Equal(t, model, results[i].Model)
				require.Equal(t, MonitorStatusOperational, results[i].Status, results[i].Message)
				require.NotNil(t, results[i].PingLatencyMs)
				require.Equal(t, model, repo.rows[i].Model)
				require.Equal(t, results[i].Status, repo.rows[i].Status)
			}
		})
	}
}

func TestChannelMonitorInvalidConfigurationNeverProbes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *ChannelMonitorCreateParams)
		want   error
	}{
		{"provider", func(p *ChannelMonitorCreateParams) { p.Provider = "retired" }, ErrChannelMonitorInvalidProvider},
		{"quota", func(p *ChannelMonitorCreateParams) { p.CheckMode = "quota" }, ErrChannelMonitorInvalidCheckMode},
		{"quota_probe", func(p *ChannelMonitorCreateParams) { p.CheckMode = "quota_probe" }, ErrChannelMonitorInvalidCheckMode},
		{"api mode", func(p *ChannelMonitorCreateParams) { p.APIMode = "unknown" }, ErrChannelMonitorInvalidAPIMode},
		{"endpoint", func(p *ChannelMonitorCreateParams) { p.Endpoint = "  " }, ErrChannelMonitorInvalidEndpoint},
		{"key", func(p *ChannelMonitorCreateParams) { p.APIKey = "  " }, ErrChannelMonitorMissingAPIKey},
		{"model", func(p *ChannelMonitorCreateParams) { p.PrimaryModel = "  " }, ErrChannelMonitorMissingPrimaryModel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int64
			svc, repo, params := newProbeMonitor(t, func(req *http.Request) (*http.Response, error) {
				requests.Add(1)
				return nil, fmt.Errorf("unexpected request")
			})
			ctx := context.Background()
			tc.change(&params)
			_, err := svc.Create(ctx, params)
			require.ErrorIs(t, err, tc.want)
			require.Zero(t, repo.stored.ID)
			// Existing, corrupt or pre-upgrade rows must also be rejected before the ping.
			repo.stored = ChannelMonitor{ID: 7, Provider: params.Provider, CheckMode: params.CheckMode, APIMode: params.APIMode, Endpoint: params.Endpoint, APIKey: "OLD:" + params.APIKey, PrimaryModel: params.PrimaryModel}
			_, err = svc.RunCheck(ctx, 7)
			require.ErrorIs(t, err, tc.want)
			require.Zero(t, requests.Load())
			require.Empty(t, repo.rows)
			require.Zero(t, repo.checked)
		})
	}
}

func TestChannelMonitorKeyRecovery(t *testing.T) {
	svc, repo, params := newProbeMonitor(t, nil)
	ctx := context.Background()
	created, err := svc.Create(ctx, params)
	require.NoError(t, err)
	repo.stored.APIKey = "corrupt"
	_, err = svc.Update(ctx, created.ID, ChannelMonitorUpdateParams{})
	require.ErrorIs(t, err, ErrChannelMonitorAPIKeyDecryptFailed)
	_, err = svc.RunCheck(ctx, created.ID)
	require.ErrorIs(t, err, ErrChannelMonitorAPIKeyDecryptFailed)
	repo.stored.APIKey = ""
	_, err = svc.RunCheck(ctx, created.ID)
	require.ErrorIs(t, err, ErrChannelMonitorMissingAPIKey)
	key := "replacement"
	_, err = svc.Update(ctx, created.ID, ChannelMonitorUpdateParams{APIKey: &key})
	require.NoError(t, err)
	require.Equal(t, "NEW:replacement", repo.stored.APIKey)
}
