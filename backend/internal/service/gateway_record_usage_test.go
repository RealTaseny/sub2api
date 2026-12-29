//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type openAIRecordUsageBestEffortLogRepoStub struct {
	UsageLogRepository

	bestEffortErr   error
	createErr       error
	bestEffortCalls int
	createCalls     int
	lastLog         *UsageLog
	lastCtxErr      error
}

func (s *openAIRecordUsageBestEffortLogRepoStub) CreateBestEffort(ctx context.Context, log *UsageLog) error {
	s.bestEffortCalls++
	s.lastLog = log
	s.lastCtxErr = ctx.Err()
	return s.bestEffortErr
}

func (s *openAIRecordUsageBestEffortLogRepoStub) Create(ctx context.Context, log *UsageLog) (bool, error) {
	s.createCalls++
	s.lastLog = log
	s.lastCtxErr = ctx.Err()
	return false, s.createErr
}

func TestSIWCUsageLogSurvivesDisconnectAndBusyWriter(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	log := &UsageLog{RequestID: "partial", APIKeyID: 2, ActualCost: 0.01}
	for _, busy := range []bool{true, false} {
		repo := &openAIRecordUsageBestEffortLogRepoStub{}
		if busy {
			repo.bestEffortErr = errors.New("writer queue full")
		}
		writeUsageLogBestEffort(ctx, repo, log, "test")
		require.Equal(t, 1, repo.bestEffortCalls)
		require.NoError(t, repo.lastCtxErr)
		require.Same(t, log, repo.lastLog)
		if busy {
			require.Equal(t, 1, repo.createCalls)
		} else {
			require.Zero(t, repo.createCalls)
		}
	}
}
