package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type fingerprintUpstream struct {
	HTTPUpstream
	request func(*http.Request) (*http.Response, error)
}

func (u *fingerprintUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.request(req)
}

const probeEvents = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"307, \"}\n\n" +
	"data: {\"type\":\"response.output_text.delta\",\"delta\":\"15\"}\n\n" +
	"data: {\"type\":\"response.output_text.done\",\"text\":\"307, 15\"}\n\n" +
	"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"output_tokens\":4}}}\n\n"

func TestFingerprintUsesReadOnlyCleanContext(t *testing.T) {
	for _, status := range []int{200, 401, 429} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			f := newSIWCTest(t)
			resetAt := time.Now().Add(time.Hour)
			f.repo.account.RateLimitResetAt = &resetAt
			f.repo.account.Schedulable = false
			f.repo.account.Extra["admin_paused"] = true
			before := f.account()
			seen := map[string]bool{}
			var prompt string
			upstream := &fingerprintUpstream{request: func(req *http.Request) (*http.Response, error) {
				require.Equal(t, openai.SIWCAPIBaseURL+"/responses", req.URL.String())
				require.Equal(t, "Bearer old-at", req.Header.Get("Authorization"))
				var payload map[string]any
				require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
				require.Len(t, payload, 5)
				require.Equal(t, false, payload["store"])
				require.Equal(t, true, payload["stream"])
				require.Equal(t, "model", payload["model"])
				require.Equal(t, []any{map[string]any{"role": "user", "content": prompt}}, payload["input"])
				cacheKey, ok := payload["prompt_cache_key"].(string)
				require.True(t, ok)
				for _, id := range []string{req.Header.Get("session-id"), cacheKey} {
					require.NoError(t, uuid.Validate(id))
					require.False(t, seen[id])
					seen[id] = true
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(probeEvents))}, nil
			}}
			svc := NewAccountTestService(f.repo, nil, f.provider, upstream)
			for _, n := range []int{292, 301, 332} {
				prompt = fmt.Sprintf("choose %d", n)
				out, err := svc.Fingerprint(context.Background(), 1, "alias", prompt)
				if status == 200 {
					require.NoError(t, err)
					require.Equal(t, "307, 15", out.Text)
					require.Equal(t, "model", out.MappedModel)
					require.Equal(t, 4, out.OutputTokens)
					require.GreaterOrEqual(t, out.TTFT, 0.0)
				} else {
					require.ErrorContains(t, err, fmt.Sprintf("HTTP %d", status))
					require.Nil(t, out)
				}
			}
			require.Len(t, seen, 6)
			require.Equal(t, before, f.account())
			require.Empty(t, f.repo.writes)
			require.Zero(t, f.client.rotations.Load())
			require.Zero(t, f.cache.sets+f.cache.deletes+f.cache.locks)
		})
	}
}

func TestFingerprintRejectsExpiredOrIncompleteProbe(t *testing.T) {
	f := newSIWCTest(t)
	f.repo.account.Credentials["expires_at"] = time.Now().Add(-time.Minute).Unix()
	svc := NewAccountTestService(f.repo, nil, f.provider, nil)
	_, err := svc.Fingerprint(context.Background(), 1, "alias", "choose 300")
	require.Error(t, err)
	require.Empty(t, f.repo.writes)
	require.Zero(t, f.client.rotations.Load())
	for _, stream := range []string{"", "data: [DONE]\n", "data: broken\n", `data: {"type":"response.failed"}`, `data: {"type":"response.output_text.delta","delta":"1"}`, `data: {"type":"response.completed"}`} {
		out, err := readProbeResponse(strings.NewReader(stream), time.Now(), new(siwcQuotaObservation))
		require.Error(t, err)
		require.Nil(t, out)
	}
}

func TestFingerprintMeasuresOnlyObservedStreamingInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		start := time.Now()
		go func() {
			defer func() { _ = writer.Close() }()
			lines := strings.Split(strings.TrimSpace(probeEvents), "\n\n")
			for i, line := range lines {
				time.Sleep([]time.Duration{100 * time.Millisecond, 300 * time.Millisecond, time.Second, time.Second}[i])
				if _, err := io.WriteString(writer, line+"\n\n"); err != nil {
					t.Error(err)
					return
				}
			}
		}()
		out, err := readProbeResponse(reader, start, new(siwcQuotaObservation))
		require.NoError(t, err)
		require.Equal(t, 100.0, out.TTFT)
		require.InDelta(t, 10.0, out.TPS, 0.001)
		require.EqualValues(t, 2400, out.Duration)
		buffered, err := readProbeResponse(strings.NewReader(probeEvents), time.Now(), new(siwcQuotaObservation))
		require.NoError(t, err)
		require.Zero(t, buffered.TPS)
	})
}
